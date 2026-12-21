package phone

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"sync"
	"time"

	"nexus/internal/connection/ssh"
	"nexus/internal/db"
)

// A person watches a phone as pictures: while someone watches, its server
// takes one after the other and Nexus passes on the ones that changed.
// Nobody watching, no pictures.

// Viewer is someone watching a phone. It gets the newest picture and the
// newest state: one that is slow skips pictures, and never holds the others.
type Viewer struct {
	Wake chan struct{} // there is something new

	mu     sync.Mutex
	frame  []byte
	state  []byte
	closed bool
}

// Next returns the picture, a PNG, and the state that came since the last
// call; nil for none. Ended tells that the phone stopped.
func (v *Viewer) Next() (frame, state []byte, ended bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	frame, state, v.frame, v.state = v.frame, v.state, nil, nil
	return frame, state, v.closed
}

func (v *Viewer) put(frame, state []byte) {
	v.mu.Lock()
	if frame != nil {
		v.frame = frame
	}
	if state != nil {
		v.state = state
	}
	v.mu.Unlock()
	select {
	case v.Wake <- struct{}{}:
	default:
	}
}

func (v *Viewer) end() {
	v.mu.Lock()
	v.closed = true
	v.mu.Unlock()
	select {
	case v.Wake <- struct{}{}:
	default:
	}
}

// Watch starts sending a phone's pictures to a new viewer. The phone must be
// running.
func (m *Manager) Watch(ctx context.Context, slug string) (*Viewer, error) {
	row, c, err := m.where(ctx, slug)
	if err != nil {
		return nil, err
	}
	p := m.get(slug)
	v := &Viewer{Wake: make(chan struct{}, 1)}
	p.mu.Lock()
	if !p.running || p.booting {
		p.mu.Unlock()
		return nil, Mistake("the phone is stopped")
	}
	p.viewers[v] = true
	if p.stopLive == nil {
		live, stop := context.WithCancel(context.Background())
		p.stopLive = stop
		go p.live(live, adb(row), c)
	}
	p.mu.Unlock()
	m.stated(p)
	return v, nil
}

// Unwatch ends a viewer's watching.
func (m *Manager) Unwatch(slug string, v *Viewer) {
	p := m.get(slug)
	p.mu.Lock()
	delete(p.viewers, v)
	stop := p.stopLive
	if len(p.viewers) > 0 {
		stop = nil
	} else {
		p.stopLive = nil
		p.used = time.Now()
	}
	p.mu.Unlock()
	if stop != nil {
		stop()
	}
	m.stated(p)
}

// endLive ends the pictures and the viewers, as when the phone stops.
func (p *Phone) endLive() {
	p.mu.Lock()
	stop := p.stopLive
	p.stopLive = nil
	for v := range p.viewers {
		v.end()
		delete(p.viewers, v)
	}
	sh := p.shell
	p.shell = nil
	p.mu.Unlock()
	if stop != nil {
		stop()
	}
	if sh != nil {
		sh.close()
	}
}

// stated tells the viewers how the phone is now.
func (m *Manager) stated(p *Phone) {
	state, _ := json.Marshal(m.State(p.slug))
	p.mu.Lock()
	viewers := make([]*Viewer, 0, len(p.viewers))
	for v := range p.viewers {
		viewers = append(viewers, v)
	}
	p.mu.Unlock()
	for _, v := range viewers {
		v.put(nil, state)
	}
	m.Changed(p.slug)
}

// live takes pictures while ctx lasts: its server sends them, one a line in
// base64, and a dropped connection is made again.
func (p *Phone) live(ctx context.Context, adb string, c db.Connection) {
	command := "while :; do f=$(" + adb + "exec-out screencap -p | base64 -w0); [ -n \"$f\" ] || exit 1; echo \"$f\" || exit; sleep 0.05; done"
	for ctx.Err() == nil {
		reader, writer := io.Pipe()
		go func() {
			_, err := ssh.Stream(ctx, c, command, bytes.NewReader(nil), writer)
			writer.CloseWithError(fmt.Errorf("the pictures ended: %v", err))
		}()
		lines := bufio.NewReaderSize(reader, 1<<20)
		var last []byte
		for {
			line, err := lines.ReadBytes('\n')
			if err != nil {
				reader.Close()
				break
			}
			line = bytes.TrimSpace(line)
			if len(line) == 0 || bytes.Equal(line, last) {
				continue
			}
			last = line
			frame, err := base64.StdEncoding.DecodeString(string(line))
			if err != nil {
				continue
			}
			p.mu.Lock()
			viewers := make([]*Viewer, 0, len(p.viewers))
			for v := range p.viewers {
				viewers = append(viewers, v)
			}
			p.mu.Unlock()
			for _, v := range viewers {
				v.put(frame, nil)
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
}

// Input is what a person does on the picture of a phone, in its pixels.
type Input struct {
	T    string `json:"t"` // tap, long, swipe, key, text
	X    int    `json:"x"`
	Y    int    `json:"y"`
	X2   int    `json:"x2"`
	Y2   int    `json:"y2"`
	Ms   int    `json:"ms"`
	Key  string `json:"key"`
	Text string `json:"text"`
}

// Input does what a person did on the picture, through a shell of the phone
// kept open for it, and the phone is theirs for a while.
func (m *Manager) Input(ctx context.Context, slug string, in Input) error {
	row, c, err := m.where(ctx, slug)
	if err != nil {
		return err
	}
	var command string
	switch in.T {
	case "tap":
		command = fmt.Sprintf("input tap %d %d", in.X, in.Y)
	case "long":
		command = fmt.Sprintf("input swipe %d %d %d %d 900", in.X, in.Y, in.X, in.Y)
	case "swipe":
		ms := min(max(in.Ms, 50), 3000)
		command = fmt.Sprintf("input swipe %d %d %d %d %d", in.X, in.Y, in.X2, in.Y2, ms)
	case "key":
		code, err := keycode(in.Key)
		if err != nil {
			return err
		}
		command = "input keyevent " + code
	case "text":
		if err := ascii(in.Text); err != nil {
			return err
		}
		for i, part := range typed(in.Text) {
			if i > 0 {
				command += "; "
			}
			command += part
		}
	default:
		return nil
	}
	if command == "" {
		return nil
	}
	p := m.get(slug)
	p.mu.Lock()
	taken := p.driver != User || time.Since(p.drove) >= driveTime
	p.driver, p.drove, p.used = User, time.Now(), time.Now()
	sh := p.shell
	if sh == nil || sh.dead() {
		sh = openShell(adb(row)+"shell", c)
		p.shell = sh
	}
	p.mu.Unlock()
	if taken {
		m.stated(p)
	}
	return sh.send(command)
}

// shell is a shell of a phone, kept open for what a person does: a command
// in it is quicker than a new connection.
type shell struct {
	in     *io.PipeWriter
	cancel context.CancelFunc
	mu     sync.Mutex
	ended  bool
}

func openShell(command string, c db.Connection) *shell {
	ctx, cancel := context.WithCancel(context.Background())
	reader, writer := io.Pipe()
	s := &shell{in: writer, cancel: cancel}
	go func() {
		_, err := ssh.Stream(ctx, c, command, reader, io.Discard)
		if err != nil && ctx.Err() == nil {
			log.Printf("phone shell: %v", err)
		}
		s.mu.Lock()
		s.ended = true
		s.mu.Unlock()
		reader.Close()
		cancel()
	}()
	return s
}

func (s *shell) dead() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ended
}

func (s *shell) send(command string) error {
	_, err := io.WriteString(s.in, command+"\n")
	if err != nil {
		return Mistake("the phone didn't take it: try again")
	}
	return nil
}

func (s *shell) close() {
	s.in.Close()
	s.cancel()
}
