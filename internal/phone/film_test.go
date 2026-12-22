package phone

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"nexus/internal/db"
)

// The server that goes into phones is the one its README names.
func TestServer(t *testing.T) {
	readme, err := os.ReadFile("scrcpy/README.md")
	sum := sha256.Sum256(server)
	if err != nil || !strings.Contains(string(readme), hex.EncodeToString(sum[:])) || !strings.Contains(string(readme), "scrcpy-server-v"+serverVersion) {
		t.Fatalf("it isn't the one in scrcpy/README.md: %x %v", sum, err)
	}
}

func packet(flags uint64, body string) []byte {
	b := binary.BigEndian.AppendUint64(nil, flags)
	return append(binary.BigEndian.AppendUint32(b, uint32(len(body))), body...)
}

// Each frame comes whole, and one that says everything has in front what a
// decoder starts with.
func TestReel(t *testing.T) {
	size := binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32([]byte{0x80, 0, 0, 0}, 720), 1440)
	film := bytes.Join([][]byte{[]byte("h264"), size, packet(packetConfig, "SPS1"), packet(packetKey|1, "whole"), packet(2, "more"),
		size, packet(packetConfig, "SPS2"), packet(packetKey|3, "turned"), packet(4, "cut")}, nil)
	var got []string
	err := reel(io.MultiReader(bytes.NewReader(film[:7]), bytes.NewReader(film[7:len(film)-1])), func(frame []byte, key bool) {
		got = append(got, fmt.Sprintf("%v %d %s", key, frame[0], frame[1:]))
	})
	if want := "[true 1 SPS1whole false 0 more true 1 SPS2turned]"; fmt.Sprint(got) != want || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("got %q, %v", got, err)
	}
	if err := reel(strings.NewReader("av01"), nil); err == nil {
		t.Fatal("another codec was taken")
	}
}

// One who starts to watch, or falls behind, gets nothing until a whole frame.
func TestBehind(t *testing.T) {
	v := &Viewer{Wake: make(chan struct{}, 1), Video: true, lost: true}
	next := func() string { frames, _, _ := v.Next(); return string(bytes.Join(frames, []byte(" "))) }
	if !v.film([]byte("a"), false) || next() != "" {
		t.Fatal("it got what it can't show")
	}
	if v.film([]byte("K"), true) || v.film([]byte("b"), false) || next() != "K b" {
		t.Fatal("it didn't get the frames in order")
	}
	behind := 0
	for range maxQueued + 5 {
		if v.film([]byte("c"), false) {
			behind++
		}
	}
	if behind != 5 || next() != "" {
		t.Fatalf("far behind, it was told so %d times", behind)
	}
	v.film([]byte("d"), false)
	v.film([]byte("K"), true)
	if got := next(); got != "K" {
		t.Fatalf("after a whole frame: %q", got)
	}
}

func TestControl(t *testing.T) {
	for _, c := range []struct {
		got  []byte
		want string
	}{
		{touch(0, 360, 1000, 720, 1440), "0200fffffffffffffffe00000168000003e802d005a0ffff0000000000000000"},
		{touch(1, 1, 2, 720, 1440), "0201fffffffffffffffe000000010000000202d005a000000000000000000000"},
		{press(4), "0000000000040000000000000000" + "0001000000040000000000000000"},
		{write("oi"), "01000000026f69"},
		{write("é"), "0900000000000000000100000002c3a9"},
	} {
		if got := hex.EncodeToString(c.got); got != c.want {
			t.Errorf("got  %s\nwant %s", got, c.want)
		}
	}
	var none *film
	if done, err := none.direct(Input{T: "key", Key: "back"}); done || err != nil {
		t.Errorf("with no video: %v %v", done, err)
	}
	var said bytes.Buffer
	f := &film{in: &said}
	for in, want := range map[Input]bool{{T: "down", X: 1, Y: 1, W: 720, H: 1440}: true, {T: "key", Key: "back"}: true,
		{T: "key", Key: "KEYCODE_CAMERA"}: false, {T: "text", Text: "olá"}: true, {T: "swipe"}: false} {
		if done, err := f.direct(in); done != want || err != nil {
			t.Errorf("%+v: %v %v", in, done, err)
		}
	}
	if _, err := f.direct(Input{T: "down", X: 1, Y: 1}); err == nil {
		t.Error("a finger on a picture of no size was taken")
	}
}

// TestFilm films a real phone, whose port on this machine is
// NEXUS_TEST_PHONE_PORT, and touches it.
func TestFilm(t *testing.T) {
	port, _ := strconv.Atoi(os.Getenv("NEXUS_TEST_PHONE_PORT"))
	if port == 0 {
		t.Skip("NEXUS_TEST_PHONE_PORT is not set")
	}
	row := db.Phone{Slug: "teste", Port: int32(port), Width: 720, Height: 1440}
	home := t.TempDir()
	stream := func(ctx context.Context, command string, in io.Reader, out io.Writer) error {
		cmd := exec.Command("sh", "-c", command)
		cmd.Env = append(os.Environ(), "HOME="+home)
		// As by SSH: hung up on, it only finds its input ended and its output shut.
		stdin, _ := cmd.StdinPipe()
		stdout, _ := cmd.StdoutPipe()
		var said bytes.Buffer
		cmd.Stderr = &said
		if err := cmd.Start(); err != nil {
			return err
		}
		go func() { io.Copy(stdin, in); stdin.Close() }()
		go func() { <-ctx.Done(); stdin.Close(); stdout.Close() }()
		io.Copy(out, stdout)
		if cmd.Wait(); cmd.ProcessState.ExitCode() == 9 {
			return errNoServer
		} else if s := said.String(); s != "" && ctx.Err() == nil {
			return errors.New(s)
		}
		return ctx.Err()
	}
	device := func(command string) string {
		out, _ := exec.Command("adb", "-s", "127.0.0.1:"+strconv.Itoa(port), "shell", command).CombinedOutput()
		return strings.TrimSpace(string(out))
	}
	p := &Phone{slug: "teste", viewers: map[*Viewer]bool{}}
	f := &film{}
	if n, err := p.take(t.Context(), f, filming(row, newID()), stream); n != 0 || !errors.Is(err, errNoServer) {
		t.Fatalf("with no server on the environment: %d %v", n, err)
	}
	os.MkdirAll(filepath.Join(home, ".nexus"), 0o700)
	if err := os.WriteFile(filepath.Join(home, serverPath), server, 0o600); err != nil {
		t.Fatal(err)
	}
	v := &Viewer{Wake: make(chan struct{}, 1), Video: true, lost: true}
	p.viewers[v] = true
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	ended := make(chan error, 1)
	var filmed int
	go func() {
		n, err := p.take(ctx, f, filming(row, newID()), stream)
		filmed = n
		ended <- err
	}()
	// count is how many frames v gets while do runs, and for a while after.
	count := func(while time.Duration, do func()) (n int, whole bool) {
		end := time.After(while)
		if do != nil {
			go do()
		}
		for {
			select {
			case <-v.Wake:
				frames, _, _ := v.Next()
				for _, frame := range frames {
					whole = whole || frame[0] == 1
					n++
				}
			case <-end:
				return n, whole
			}
		}
	}
	device("am force-stop com.android.settings; am start -W -a android.settings.SETTINGS")
	if n, whole := count(4*time.Second, nil); n == 0 || !whole {
		t.Fatalf("it doesn't show: %d frames, whole %v", n, whole)
	}
	do := func(in Input) {
		in.W, in.H = 720, 1440
		if done, err := f.direct(in); !done || err != nil {
			t.Errorf("%+v: %v %v", in, done, err)
		}
	}
	drag := func() {
		for round := range 4 {
			do(Input{T: "down", X: 360, Y: 1000})
			for i := range 40 {
				step := i * 15
				if round%2 == 1 {
					step = -i * 9
				}
				do(Input{T: "move", X: 360, Y: 1000 - step})
				time.Sleep(12 * time.Millisecond)
			}
			do(Input{T: "up", X: 360, Y: 1000})
		}
	}
	n, _ := count(2*time.Second, drag)
	t.Logf("following a finger: %d frames a second", n/2)
	if n < 16 {
		t.Errorf("only %d frames while a finger moved the screen for 2 s", n)
	}
	// Someone else starts to watch, and the screen is still.
	time.Sleep(time.Second)
	v = &Viewer{Wake: make(chan struct{}, 1), Video: true, lost: true}
	p.mu.Lock()
	p.viewers = map[*Viewer]bool{v: true}
	p.mu.Unlock()
	f.refresh()
	if n, whole := count(1500*time.Millisecond, nil); n == 0 || !whole {
		t.Errorf("one more who watches got %d frames, whole %v", n, whole)
	}
	// Text with accents, in the search of the settings.
	device("am start -W -a android.settings.APP_SEARCH_SETTINGS")
	time.Sleep(2 * time.Second)
	do(Input{T: "text", Text: "Conexão é ação ✓"})
	time.Sleep(time.Second)
	device("uiautomator dump /sdcard/t.xml")
	if screen := device("cat /sdcard/t.xml"); !strings.Contains(screen, "Conexão é ação ✓") {
		t.Errorf("the text isn't on the screen: %.600s", screen)
	}
	do(Input{T: "key", Key: "home"})
	time.Sleep(time.Second)
	if top := device("dumpsys activity activities | grep -m1 ResumedActivity"); strings.Contains(top, "settings") {
		t.Errorf("home left it in %s", top)
	}

	stop()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("it goes on after it was told to end")
	}
	time.Sleep(1500 * time.Millisecond)
	if left := device("pgrep -f com.genymobile.scrcpy.Server"); left != "" {
		t.Errorf("left running in the phone: %s", left)
	}
	if left, _ := exec.Command("adb", "forward", "--list").Output(); strings.Contains(string(left), "scrcpy_") {
		t.Errorf("left on the environment: %s", left)
	}
	t.Logf("%d frames in all", filmed)
}

// A phone's container is made when there is none, even with its volume there,
// made again if it is of before phones drew at this rate, with the Android it
// had, and only started if not.
func TestStarting(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "docker"), []byte(`#!/bin/sh
echo "$*" | cut -d' ' -f1-2 >> "$LOG"
[ "$1 $2" = "container inspect" ] && { [ -n "$CMD" ] || exit 1; case "$4" in *Cmd*) echo "$CMD";; *Image*) echo old/android;; esac; exit 0; }
[ "$1" = inspect ] && { echo '[]'; exit 0; } # it finds the volume
[ "$1" = run ] && echo "$*" | grep -o '[^ ]*/[^ ]* androidboot.redroid_width.*' >> "$LOG"
exit 0
`), 0o755)
	row := db.Phone{Slug: "zap", Port: 15600, Width: 720, Height: 1440, Dpi: 320}
	args := " androidboot.redroid_width=720 androidboot.redroid_height=1440 androidboot.redroid_dpi=320 androidboot.redroid_fps=30 androidboot.redroid_gpu_mode=guest"
	for has, want := range map[string]string{
		"":                                "run -d\n" + Image + args,
		`["androidboot.redroid_dpi=320"]`: "rm nexus-phone-zap\nrun -d\nold/android" + args,
		`["androidboot.redroid_fps=30","androidboot.redroid_gpu_mode"]`: "start nexus-phone-zap",
	} {
		log := filepath.Join(t.TempDir(), "log")
		cmd := exec.Command("sh", "-c", starting(row))
		cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "LOG="+log, "CMD="+has)
		said, err := cmd.CombinedOutput()
		done, _ := os.ReadFile(log)
		var acted []string
		for line := range strings.Lines(string(done)) {
			if !strings.HasPrefix(line, "container inspect") {
				acted = append(acted, line)
			}
		}
		if got := strings.TrimSpace(strings.Join(acted, "")); err != nil || got != want {
			t.Errorf("with %q: %v %s\ngot  %s\nwant %s", has, err, said, got, want)
		}
	}
}
