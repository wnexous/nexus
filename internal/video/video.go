// Package video turns the pictures of a live screen into video, which weighs a
// fraction of them. A program apart does it (deploy/film/film.c), one process
// for each screen that someone watches; where it isn't installed, who watches
// gets the pictures.
package video

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	program = "nexus-film" // or what NEXUS_FILM says

	maxQueued = 60                     // frames one may be behind by, before it skips to the newest
	wholeGap  = 500 * time.Millisecond // between two whole frames, at least
	stillFor  = 200 * time.Millisecond // a screen that didn't change for this long is sent once more, finer
	maxFrame  = 16 << 20
)

var path = sync.OnceValue(func() string {
	name := os.Getenv("NEXUS_FILM")
	if name == "" {
		name = program
	}
	found, _ := exec.LookPath(name)
	return found
})

// Installed tells whether there is what makes the video.
func Installed() bool { return path() != "" }

// Many screens may move at once: their frames share half of the processors,
// and what there is no time for is skipped, never kept for later.
var turns = make(chan struct{}, max(1, runtime.NumCPU()/2))

// Maker makes the video of one screen.
type Maker struct {
	cancel context.CancelFunc
	wake   chan struct{}

	mu    sync.Mutex
	next  []byte // the newest picture, not in the video yet
	last  []byte // the one before it
	whole bool   // someone needs a whole frame
}

// Make starts a video. Each frame goes to each, with a byte in front: 1 for a
// whole one, which starts with what a decoder needs, and 0 for one that says
// only what changed. If it can't go on, failed is told, once. Neither is
// called by Show, Whole or Close themselves.
func Make(each func(frame []byte), failed func(error)) *Maker {
	ctx, cancel := context.WithCancel(context.Background())
	m := &Maker{cancel: cancel, wake: make(chan struct{}, 1)}
	go func() {
		defer cancel()
		if err := m.run(ctx, each); ctx.Err() == nil {
			failed(err)
		}
	}()
	return m
}

// Show gives it a picture, JPEG. Only the newest counts.
func (m *Maker) Show(jpeg []byte) {
	m.mu.Lock()
	m.next = jpeg
	m.mu.Unlock()
	m.stir()
}

// Whole asks for a whole frame, which one who starts to watch needs, of the
// newest picture there is.
func (m *Maker) Whole() {
	m.mu.Lock()
	m.whole = true
	m.mu.Unlock()
	m.stir()
}

// Close ends the video.
func (m *Maker) Close() { m.cancel() }

func (m *Maker) stir() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func (m *Maker) run(ctx context.Context, each func([]byte)) error {
	cmd := exec.CommandContext(ctx, path())
	cmd.Env = []string{}
	var said bytes.Buffer
	cmd.Stderr = &said
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	err = m.film(ctx, in, bufio.NewReaderSize(out, 1<<16), each)
	cmd.Process.Kill()
	cmd.Wait()
	if why := strings.TrimSpace(said.String()); why != "" {
		err = errors.New(why)
	}
	return err
}

// What the program is told in the place of a picture's size.
const (
	wholeNext = 0 // the next frame is a whole one
	finer     = 1 // the last picture once more, finer
)

func (m *Maker) film(ctx context.Context, in io.Writer, out io.Reader, each func([]byte)) error {
	var made time.Time // the last whole frame
	fine := true       // the last picture was sent finer already, or there is none
	later := time.NewTimer(time.Hour)
	defer later.Stop()
	for {
		still := false
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-m.wake:
		case <-later.C:
			still = true
		}
		m.mu.Lock()
		picture := m.next
		whole := m.whole && time.Since(made) >= wholeGap && (picture != nil || m.last != nil)
		if whole {
			m.whole = false
			if picture == nil {
				picture = m.last
			}
		}
		if picture != nil {
			m.next, m.last = nil, picture
		}
		waits := m.whole
		m.mu.Unlock()

		var ask []byte
		switch {
		case picture != nil:
			if whole {
				made = time.Now()
				ask = binary.BigEndian.AppendUint32(ask, wholeNext)
			}
			ask = append(binary.BigEndian.AppendUint32(ask, uint32(len(picture))), picture...)
			fine = false
		case still && !fine:
			ask = binary.BigEndian.AppendUint32(ask, finer)
			fine = true
		}
		if ask != nil {
			frame, err := one(ctx, in, out, ask)
			if err != nil {
				return err
			}
			if len(frame) > 0 {
				each(frame)
			}
		}
		switch {
		case waits:
			later.Reset(max(0, wholeGap-time.Since(made)))
		case !fine:
			later.Reset(stillFor)
		}
	}
}

// one asks the program for a frame and reads it, in its turn.
func one(ctx context.Context, in io.Writer, out io.Reader, ask []byte) ([]byte, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case turns <- struct{}{}:
	}
	defer func() { <-turns }()
	if _, err := in.Write(ask); err != nil {
		return nil, err
	}
	var size [4]byte
	if _, err := io.ReadFull(out, size[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(size[:])
	if n > maxFrame {
		return nil, fmt.Errorf("a frame of %d bytes", n)
	}
	frame := make([]byte, n)
	_, err := io.ReadFull(out, frame)
	return frame, err
}

// Queue is the frames of a video that wait for one who watches it. Who uses
// it guards it.
type Queue struct {
	frames [][]byte
	lost   bool // what comes means nothing to it until a whole frame does
}

// Restart forgets what waits: only a whole frame counts now.
func (q *Queue) Restart() { q.frames, q.lost = nil, true }

// Add puts a frame in, and tells if it needs a whole one: it is new, or so far
// behind that it skips what it has to see.
func (q *Queue) Add(frame []byte) (behind bool) {
	if frame[0] == 1 {
		q.frames, q.lost = nil, false // the ones before it show nothing more
	} else if q.lost || len(q.frames) >= maxQueued {
		q.Restart()
		return true
	}
	q.frames = append(q.frames, frame)
	return false
}

// Only puts a picture in the place of all that waits.
func (q *Queue) Only(picture []byte) { q.frames = [][]byte{picture} }

// Take gives what waits, nil for nothing.
func (q *Queue) Take() [][]byte {
	frames := q.frames
	q.frames = nil
	return frames
}
