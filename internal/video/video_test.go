package video

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"math/rand/v2"
	"testing"
	"time"
)

// One who starts to watch, or falls behind, gets nothing until a whole frame.
func TestQueue(t *testing.T) {
	var q Queue
	q.Restart()
	take := func() string { return string(bytes.Join(q.Take(), []byte(" "))) }
	if !q.Add([]byte("a")) || take() != "" {
		t.Fatal("it got what it can't show")
	}
	if q.Add([]byte("\x01")) || q.Add([]byte("b")) || take() != "\x01 b" {
		t.Fatal("it didn't get the frames in order")
	}
	behind := 0
	for range maxQueued + 5 {
		if q.Add([]byte("c")) {
			behind++
		}
	}
	if behind != 5 || take() != "" {
		t.Fatalf("far behind, it was told so %d times", behind)
	}
	q.Add([]byte("d"))
	q.Add([]byte("\x01"))
	if got := take(); got != "\x01" {
		t.Fatalf("after a whole frame: %q", got)
	}
}

func picture(w, h, seed int) []byte {
	r := rand.New(rand.NewPCG(uint64(seed), 1))
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(x + seed*8), uint8(y), uint8(r.IntN(40)), 255})
		}
	}
	var b bytes.Buffer
	jpeg.Encode(&b, img, nil)
	return b.Bytes()
}

// TestMake needs the program: NEXUS_FILM says where it is.
func TestMake(t *testing.T) {
	if !Installed() {
		t.Skip("nexus-film isn't installed")
	}
	frames, failed := make(chan []byte, 10), make(chan error, 1)
	m := Make(func(frame []byte) { frames <- frame }, func(err error) { failed <- err })
	defer m.Close()
	next := func(what string, whole byte) []byte {
		t.Helper()
		select {
		case f := <-frames:
			if f[0] != whole || !bytes.HasPrefix(f[1:], []byte{0, 0, 0, 1}) {
				t.Fatalf("%s: it starts with % x", what, f[:8])
			}
			return f
		case err := <-failed:
			t.Fatalf("%s: it ended: %v", what, err)
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: no frame", what)
		}
		return nil
	}
	none := func(what string) {
		t.Helper()
		select {
		case f := <-frames:
			t.Fatalf("%s: a frame of %d bytes", what, len(f))
		case <-time.After(3 * stillFor):
		}
	}
	m.Whole() // of nothing yet
	none("before a picture")
	m.Show(picture(640, 401, 1))
	first := next("the first picture", 1)
	start := time.Now()
	next("the same, finer", 0)
	if waited := time.Since(start); waited < stillFor/2 {
		t.Fatalf("it was made finer after %v", waited)
	}
	none("a still screen")
	m.Show(picture(640, 401, 2))
	if f := next("another picture", 0); len(f) >= len(first)*2 {
		t.Fatalf("what changed takes %d bytes, and a whole one %d", len(f), len(first))
	}
	m.Whole()
	next("for one who comes", 1)
	m.Show([]byte("no picture"))
	next("the size of another screen, after a bad picture", 0) // finer: what was shown before stays
	m.Show(picture(320, 200, 3))
	next("another size", 1)
	m.Close()
	select {
	case err := <-failed:
		t.Fatalf("closed, it said it failed: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
}
