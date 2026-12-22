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

// A person watches a phone as video (film.go), or as pictures if their
// browser or the phone can't: its server then takes one after the other, and
// Nexus passes on the ones that changed. Nobody watching, there is neither.

// Viewer is someone watching a phone. It gets its frames, or the newest
// picture, and the newest state: one that is slow skips some, and never holds
// the others.
type Viewer struct {
	Wake  chan struct{} // there is something new
	Video bool          // it plays video; the phone's mu guards it

	mu     sync.Mutex
	frames [][]byte
	lost   bool // what comes means nothing to it until a whole frame does
	state  []byte
	closed bool
}

// Next returns the frames and the state that came since the last call; nil
// for none. A frame is a PNG, or of the video, with a byte in front: 1 for a
// whole one, 0 for one that says only what changed. Ended tells that the
// phone stopped.
func (v *Viewer) Next() (frames [][]byte, state []byte, ended bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	frames, state, v.frames, v.state = v.frames, v.state, nil, nil
	return frames, state, v.closed
}

// film gives it a frame of the video, and tells if it needs a whole one: it
// is new, or so far behind that it skips what it has to see.
func (v *Viewer) film(frame []byte, key bool) (behind bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if key {
		v.frames, v.lost = nil, false // the ones before it show nothing more
	} else if v.lost || len(v.frames) >= maxQueued {
		v.frames, v.lost = nil, true
		return true
	}
	v.frames = append(v.frames, frame)
	select {
	case v.Wake <- struct{}{}:
	default:
	}
	return false
}

func (v *Viewer) put(frame, state []byte) {
	v.mu.Lock()
	if frame != nil {
		v.frames = [][]byte{frame}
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

// Watch starts sending a phone's screen to a new viewer, as video if it plays
// it. The phone must be running.
func (m *Manager) Watch(ctx context.Context, slug string, video bool) (*Viewer, error) {
	row, c, err := m.where(ctx, slug)
	if err != nil {
		return nil, err
	}
	p := m.get(slug)
	v := &Viewer{Wake: make(chan struct{}, 1), Video: video, lost: true}
	p.mu.Lock()
	if !p.running || p.booting {
		p.mu.Unlock()
		return nil, Mistake("the phone is stopped")
	}
	p.viewers[v] = true
	if video && p.film != nil {
		p.film.refresh()
	}
	p.tend(row, c)
	p.mu.Unlock()
	m.stated(p)
	return v, nil
}

// tend starts and stops the video and the pictures, by what who watches
// takes. The caller holds p.mu.
func (p *Phone) tend(row db.Phone, c db.Connection) {
	video, pictures := false, false
	for v := range p.viewers {
		video, pictures = video || v.Video, pictures || !v.Video
	}
	if video && p.film == nil {
		ctx, stop := context.WithCancel(context.Background())
		p.film = &film{cancel: stop}
		go p.shoot(ctx, p.film, row, c)
	} else if !video && p.film != nil {
		p.film.cancel()
		p.film = nil
	}
	if pictures && p.stopLive == nil {
		ctx, stop := context.WithCancel(context.Background())
		p.stopLive = stop
		go p.live(ctx, adb(row), c)
	} else if !pictures && p.stopLive != nil {
		p.stopLive()
		p.stopLive = nil
	}
}

// Unwatch ends a viewer's watching.
func (m *Manager) Unwatch(slug string, v *Viewer) {
	p := m.get(slug)
	p.mu.Lock()
	delete(p.viewers, v)
	if len(p.viewers) == 0 {
		p.used = time.Now()
	}
	p.tend(db.Phone{}, db.Connection{}) // fewer watch: it only stops
	p.mu.Unlock()
	m.stated(p)
}

// endLive ends the screen and the viewers, as when the phone stops.
func (p *Phone) endLive() {
	p.mu.Lock()
	for v := range p.viewers {
		v.end()
		delete(p.viewers, v)
	}
	p.tend(db.Phone{}, db.Connection{})
	sh := p.shell
	p.shell = nil
	p.mu.Unlock()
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
				if !v.Video {
					viewers = append(viewers, v)
				}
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
	T    string `json:"t"` // tap, long, swipe, key, text; of a finger on the video: down, move, up, cancel
	W    int    `json:"w"` // of the finger: the size of the picture it is on
	H    int    `json:"h"`
	X    int    `json:"x"`
	Y    int    `json:"y"`
	X2   int    `json:"x2"`
	Y2   int    `json:"y2"`
	Ms   int    `json:"ms"`
	Key  string `json:"key"`
	Text string `json:"text"`
}

// Input does what a person did on the picture, through its video or a shell
// of the phone kept open for it, and the phone is theirs for a while.
func (m *Manager) Input(ctx context.Context, slug string, in Input) error {
	p := m.get(slug)
	p.mu.Lock()
	f := p.film
	p.mu.Unlock()
	if done, err := f.direct(in); err != nil {
		return err
	} else if done {
		m.taken(p)
		return nil
	}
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
	m.taken(p)
	p.mu.Lock()
	sh := p.shell
	if sh == nil || sh.dead() {
		sh = openShell(adb(row)+"shell", c)
		p.shell = sh
	}
	p.mu.Unlock()
	return sh.send(command)
}

// taken makes a phone the person's, who just touched it.
func (m *Manager) taken(p *Phone) {
	p.mu.Lock()
	taken := p.driver != User || time.Since(p.drove) >= driveTime
	p.driver, p.drove, p.used = User, time.Now(), time.Now()
	p.mu.Unlock()
	if taken {
		m.stated(p)
	}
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
