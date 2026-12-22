package phone

import (
	"bufio"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"sync"
	"time"

	"nexus/internal/connection/ssh"
	"nexus/internal/db"
)

// A phone's screen comes as video: scrcpy's server runs in the phone, which
// encodes the screen when it changes, and takes what a person does on it. A
// still screen costs almost nothing. Who watches with a browser that plays no
// such video, or a phone where the server doesn't start, gets pictures.

//go:embed scrcpy/server.jar
var server []byte

const (
	serverVersion = "5.1"
	frameRate     = 30 // what a phone draws and what its video has, at most, in a second
	bitRate       = 4_000_000

	maxQueued  = 2 * frameRate          // frames a viewer may be behind by, before it skips to the newest
	refreshGap = 500 * time.Millisecond // between two whole frames asked for
	filmTries  = 2                      // starts without one frame, before a phone's viewers get pictures
	maxFrame   = 16 << 20
)

// errNoServer says that scrcpy's server isn't on the environment yet.
var errNoServer = errors.New("scrcpy's server isn't there")

// film is the video of a phone while someone watches it.
type film struct {
	cancel context.CancelFunc

	mu     sync.Mutex
	in     io.Writer // what the phone is told; nil until it films
	asked  time.Time // when a whole frame was last asked for
	asking bool
}

// tell sends a control message to the phone, and says whether it films.
func (f *film) tell(message []byte) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.in == nil {
		return false
	}
	_, err := f.in.Write(message)
	return err == nil
}

// refresh asks for a whole frame, which one who starts to watch needs: the
// others only say what changed. Many who ask at once get the same one.
func (f *film) refresh() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.asking {
		return
	}
	f.asking = true
	time.AfterFunc(max(0, refreshGap-time.Since(f.asked)), func() {
		f.mu.Lock()
		f.asked, f.asking = time.Now(), false
		f.mu.Unlock()
		f.tell([]byte{resetVideo})
	})
}

// filming is the command that films a phone, on its environment: it puts
// scrcpy's server in the phone, starts it, and joins its two sockets, the
// video to what the command writes and the control to what it reads. It ends
// when either side does, and leaves nothing running.
func filming(row db.Phone, id uint32) string {
	script := fmt.Sprintf(`S=127.0.0.1:%[1]d J="$HOME/%[2]s" D=/data/local/tmp/nexus-scrcpy-%[3]s.jar
[ "$(stat -c %%s "$J" 2>/dev/null)" = %[4]d ] || exit 9
adb connect $S >/dev/null 2>&1
[ "$(adb -s $S shell stat -c %%s $D 2>/dev/null </dev/null | tr -d '\r')" = %[4]d ] || adb -s $S push "$J" $D >/dev/null || exit 1
P=$(adb -s $S forward tcp:0 localabstract:scrcpy_%08[5]x) || exit 1
end() { trap - EXIT TERM INT HUP PIPE; adb -s $S forward --remove tcp:$P 2>/dev/null; kill $(jobs -p) 2>/dev/null; exit; }
trap end EXIT TERM INT HUP PIPE
adb -s $S shell "CLASSPATH=$D app_process / com.genymobile.scrcpy.Server %[3]s scid=%08[5]x log_level=warn audio=false tunnel_forward=true cleanup=false send_device_meta=false power_on=false clipboard_autosync=false video_codec=h264 video_bit_rate=%[6]d max_fps=%[7]d" >&2 </dev/null &
for i in $(seq 100); do
	exec 3<>/dev/tcp/127.0.0.1/$P && [ -n "$(head -c1 <&3 | od -An -tx1)" ] && ready=1 && break
	exec 3>&-
	sleep 0.1
done 2>/dev/null
[ "$ready" ] || { echo "its video didn't start" >&2; exit 1; }
exec 4<>/dev/tcp/127.0.0.1/$P || exit 1
{ cat <&3; kill -TERM $$; } &
cat >&4`, row.Port, serverPath, serverVersion, len(server), id, bitRate, frameRate)
	return "exec bash -c " + quote(script)
}

const serverPath = ".nexus/scrcpy-server-" + serverVersion + ".jar"

// shoot films a phone until ctx ends, for its viewers that play video. If it
// can't, they get pictures from then on.
func (p *Phone) shoot(ctx context.Context, f *film, row db.Phone, c db.Connection) {
	stream := func(ctx context.Context, command string, in io.Reader, out io.Writer) error {
		r, err := ssh.Stream(ctx, c, command, in, out)
		switch {
		case err != nil:
			return err
		case r.ExitCode == 9:
			return errNoServer
		case r.ExitCode != 0:
			return failed(r.Stderr, "")
		}
		return nil
	}
	for failures := 0; ctx.Err() == nil; {
		n, err := p.take(ctx, f, filming(row, newID()), stream)
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, errNoServer) {
			var r ssh.Result
			if r, err = ssh.Upload(ctx, c, serverPath, server); err == nil && r.ExitCode == 0 {
				continue
			}
		}
		if n > 0 {
			failures = 0
		} else if failures++; failures >= filmTries {
			log.Printf("phone %s: it can't be filmed, so it is shown in pictures: %v", p.slug, err)
			p.unfilmed(f, row, c)
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

func newID() uint32 {
	var b [4]byte
	rand.Read(b[:])
	return binary.BigEndian.Uint32(b[:]) >> 1
}

// take films until it ends, and returns how many frames came.
func (p *Phone) take(ctx context.Context, f *film, command string, stream func(context.Context, string, io.Reader, io.Writer) error) (n int, err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	video, videoIn := io.Pipe()
	control, controlIn := io.Pipe()
	ended := make(chan error, 1)
	go func() {
		err := stream(ctx, command, control, videoIn)
		control.CloseWithError(io.ErrClosedPipe) // nobody reads it now: a write must not wait
		videoIn.CloseWithError(io.EOF)
		ended <- err
	}()
	err = reel(video, func(frame []byte, key bool) {
		if n == 0 {
			f.mu.Lock()
			f.in = controlIn
			f.mu.Unlock()
		}
		n++
		p.show(f, frame, key)
	})
	f.mu.Lock()
	f.in = nil
	f.mu.Unlock()
	cancel()
	video.CloseWithError(io.ErrClosedPipe)
	controlIn.Close()
	if said := <-ended; said != nil && !errors.Is(said, context.Canceled) {
		err = said
	}
	return n, err
}

// Of each packet of the video, which starts with 8 bytes of flags and time
// and 4 of size, or, when the screen's size changes, says only the new one.
const (
	packetSize   = 1 << 63
	packetConfig = 1 << 62
	packetKey    = 1 << 61
)

// reel reads the video of scrcpy's server and gives each frame to each: in
// H.264, with start codes, and one that says everything (key) starts with
// what a decoder needs to begin.
func reel(r io.Reader, each func(frame []byte, key bool)) error {
	in := bufio.NewReaderSize(r, 1<<16)
	var head [12]byte
	if _, err := io.ReadFull(in, head[:4]); err != nil {
		return err
	}
	if codec := string(head[:4]); codec != "h264" {
		return fmt.Errorf("its video came as %q, not h264", codec)
	}
	var config []byte
	for {
		if _, err := io.ReadFull(in, head[:]); err != nil {
			return err
		}
		flags, size := binary.BigEndian.Uint64(head[:]), binary.BigEndian.Uint32(head[8:])
		if flags&packetSize != 0 {
			continue // a decoder reads the size in the config that follows
		}
		if size > maxFrame {
			return fmt.Errorf("a frame of %d bytes", size)
		}
		key := flags&packetKey != 0
		// What goes to a browser: a byte that says if it is a whole frame, and the frame.
		frame := make([]byte, 1, 1+len(config)+int(size))
		if key {
			frame[0] = 1
			frame = append(frame, config...)
		}
		at := len(frame)
		frame = frame[:at+int(size)]
		if _, err := io.ReadFull(in, frame[at:]); err != nil {
			return err
		}
		if flags&packetConfig != 0 {
			config = frame[at:]
			continue
		}
		each(frame, key)
	}
}

// show gives a frame to who watches the video.
func (p *Phone) show(f *film, frame []byte, key bool) {
	p.mu.Lock()
	viewers := make([]*Viewer, 0, len(p.viewers))
	for v := range p.viewers {
		if v.Video {
			viewers = append(viewers, v)
		}
	}
	p.mu.Unlock()
	behind := false
	for _, v := range viewers {
		behind = v.film(frame, key) || behind
	}
	if behind {
		f.refresh()
	}
}

// unfilmed gives pictures to who watched the video of a phone that can't be
// filmed.
func (p *Phone) unfilmed(f *film, row db.Phone, c db.Connection) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.film != f {
		return
	}
	for v := range p.viewers {
		v.Video = false
	}
	p.tend(row, c)
}

// What a phone is told while it is filmed: scrcpy's control messages.
const (
	injectKey    = 0
	injectText   = 1
	injectTouch  = 2
	setClipboard = 9
	resetVideo   = 17

	oneFinger = -2 // a finger that is no real one of the phone
	maxTyped  = 300
)

// touch is a finger that goes down (0), up (1), moves (2) or is lost (3) on a
// screen of w by h.
func touch(action byte, x, y, w, h int) []byte {
	finger := int64(oneFinger)
	b := binary.BigEndian.AppendUint64([]byte{injectTouch, action}, uint64(finger))
	b = binary.BigEndian.AppendUint32(b, uint32(int32(x)))
	b = binary.BigEndian.AppendUint32(b, uint32(int32(y)))
	b = binary.BigEndian.AppendUint16(b, uint16(w))
	b = binary.BigEndian.AppendUint16(b, uint16(h))
	pressure := uint16(0xffff)
	if action == 1 || action == 3 {
		pressure = 0
	}
	b = binary.BigEndian.AppendUint16(b, pressure)
	return append(b, 0, 0, 0, 0, 0, 0, 0, 0) // no buttons: it isn't a mouse
}

// press is a key pressed and let go, by its number.
func press(code uint32) []byte {
	var b []byte
	for _, action := range []byte{0, 1} {
		b = binary.BigEndian.AppendUint32(append(b, injectKey, action), code)
		b = append(b, 0, 0, 0, 0, 0, 0, 0, 0) // not repeated, and no Shift or the like
	}
	return b
}

// write types a text where the cursor is. What an English keyboard can't
// type, like accents and emoji, is pasted, which leaves it in the phone's
// clipboard.
func write(text string) []byte {
	if ascii(text) == nil && len(text) <= maxTyped {
		return append(binary.BigEndian.AppendUint32([]byte{injectText}, uint32(len(text))), text...)
	}
	b := append([]byte{setClipboard}, 0, 0, 0, 0, 0, 0, 0, 0) // no answer wanted
	b = binary.BigEndian.AppendUint32(append(b, 1), uint32(len(text)))
	return append(b, text...)
}

var keyNumbers = map[string]uint32{
	"KEYCODE_HOME": 3, "KEYCODE_BACK": 4, "KEYCODE_DPAD_UP": 19, "KEYCODE_DPAD_DOWN": 20, "KEYCODE_DPAD_LEFT": 21,
	"KEYCODE_DPAD_RIGHT": 22, "KEYCODE_VOLUME_UP": 24, "KEYCODE_VOLUME_DOWN": 25, "KEYCODE_POWER": 26, "KEYCODE_TAB": 61,
	"KEYCODE_SPACE": 62, "KEYCODE_ENTER": 66, "KEYCODE_DEL": 67, "KEYCODE_MENU": 82, "KEYCODE_SEARCH": 84,
	"KEYCODE_ESCAPE": 111, "KEYCODE_APP_SWITCH": 187,
}

// direct does what a person did through the film, which is at once and may
// follow a finger; false if it can't, and a shell does it.
func (f *film) direct(in Input) (bool, error) {
	if f == nil {
		return false, nil
	}
	fingers := map[string]byte{"down": 0, "up": 1, "move": 2, "cancel": 3}
	if action, ok := fingers[in.T]; ok {
		if in.W < 1 || in.H < 1 || in.W > 1<<14 || in.H > 1<<14 {
			return true, Mistake("w and h are the size of the picture touched")
		}
		return f.tell(touch(action, in.X, in.Y, in.W, in.H)), nil
	}
	switch in.T {
	case "key":
		name, err := keycode(in.Key)
		if err != nil {
			return true, err
		}
		if number, ok := keyNumbers[name]; ok {
			return f.tell(press(number)), nil
		}
	case "text":
		if in.Text != "" {
			return f.tell(write(in.Text)), nil
		}
	}
	return false, nil
}
