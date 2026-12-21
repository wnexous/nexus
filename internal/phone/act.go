package phone

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"nexus/internal/connection/ssh"
	"nexus/internal/db"
)

// Action is something done in a phone: by an agent's tool, or by a call to
// the API. Each answers with the screen as text, as it is then.
type Action struct {
	Kind      string `json:"action"`    // read, tap, type, swipe, key, open, install, apps
	Ref       int    `json:"ref"`       // an element of the last screen read, by number
	X         int    `json:"x"`         // a point of the screen, in its pixels, for what has no number
	Y         int    `json:"y"`         //
	Long      bool   `json:"long"`      // of a tap: held, as to open a menu
	Double    bool   `json:"double"`    // of a tap: twice
	Text      string `json:"text"`      // to type
	Enter     bool   `json:"enter"`     // press Enter after typing
	Direction string `json:"direction"` // of a swipe: up, down, left or right, as the finger moves to see more
	X2        int    `json:"x2"`        // of a swipe from x, y: where it ends
	Y2        int    `json:"y2"`        //
	Ms        int    `json:"ms"`        // of a swipe: how long it takes; 300 if 0
	Key       string `json:"key"`       // back, home, recents, enter, delete, tab, escape, space, up, down, left, right, power, volume_up, volume_down, menu, search, or a KEYCODE_ name
	Times     int    `json:"times"`     // of a key: how many times, up to 20
	App       string `json:"app"`       // to open: a package, like com.android.settings
	URL       string `json:"url"`       // to open with the app that opens it; of an install: the APK to download
	File      string `json:"file"`      // of an install: an APK of the files
	Content   []byte `json:"-"`         // the file's content
}

// Kinds are the actions there are.
var Kinds = []string{"read", "tap", "type", "swipe", "key", "open", "install", "apps"}

// settle is how long a screen takes to change after an action.
const settle = 700 * time.Millisecond

// Act does an action in a phone, starting it if it is stopped, and answers
// with the screen as text.
func (m *Manager) Act(ctx context.Context, who, slug string, a Action) (string, error) {
	if !slices.Contains(Kinds, a.Kind) {
		return "", Mistake("action is " + strings.Join(Kinds, ", "))
	}
	p, row, c, err := m.ready(ctx, slug, who)
	if err != nil {
		return "", err
	}
	p.acting.Lock()
	defer p.acting.Unlock()
	prefix := ""
	switch a.Kind {
	case "read":
	case "apps":
		return apps(ctx, row, c)
	case "tap":
		x, y, err := p.point(a.Ref, a.X, a.Y)
		if err != nil {
			return "", err
		}
		command := fmt.Sprintf("input tap %d %d", x, y)
		switch {
		case a.Long:
			command = fmt.Sprintf("input swipe %d %d %d %d 900", x, y, x, y)
		case a.Double:
			command += "; " + command
		}
		if _, err := run(ctx, c, device(row, command), callTime); err != nil {
			return "", err
		}
	case "type":
		if err := ascii(a.Text); err != nil {
			return "", err
		}
		var command []string
		if a.Ref != 0 {
			x, y, err := p.point(a.Ref, 0, 0)
			if err != nil {
				return "", err
			}
			// The field gets the focus, and loses what it had.
			command = append(command, fmt.Sprintf("input tap %d %d", x, y), "sleep 0.3", "input keycombination KEYCODE_CTRL_LEFT KEYCODE_A", "input keyevent KEYCODE_DEL")
		}
		command = append(command, typed(a.Text)...)
		if a.Enter {
			command = append(command, "input keyevent KEYCODE_ENTER")
		}
		if _, err := run(ctx, c, device(row, strings.Join(command, "; ")), callTime); err != nil {
			return "", err
		}
	case "swipe":
		command, err := swipe(row, a)
		if err != nil {
			return "", err
		}
		if _, err := run(ctx, c, device(row, command), callTime); err != nil {
			return "", err
		}
	case "key":
		code, err := keycode(a.Key)
		if err != nil {
			return "", err
		}
		times := min(max(a.Times, 1), 20)
		if _, err := run(ctx, c, device(row, "input keyevent "+strings.Repeat(code+" ", times)), callTime); err != nil {
			return "", err
		}
	case "open":
		command, err := opening(a)
		if err != nil {
			return "", err
		}
		if out, err := run(ctx, c, device(row, command), callTime); err != nil {
			return "", err
		} else if strings.Contains(string(out), "No activities found") || strings.Contains(string(out), "Error:") {
			list, _ := apps(ctx, row, c)
			return "", Mistake("it didn't open: " + strings.TrimSpace(string(out)) + "\n" + list)
		}
		time.Sleep(time.Second)
	case "install":
		said, err := install(ctx, row, c, a)
		if err != nil {
			return "", err
		}
		prefix = said + "\n"
	default:
		return "", Mistake("action is read, tap, type, swipe, key, open, install or apps")
	}
	if a.Kind != "read" {
		time.Sleep(settle)
	}
	screen, err := p.read(ctx, row, c)
	return prefix + screen, err
}

// point is where to touch: an element's middle, or a point given.
func (p *Phone) point(ref, x, y int) (int, int, error) {
	if ref == 0 {
		if x <= 0 || y <= 0 {
			return 0, 0, Mistake("give ref, the number of an element, or x and y, a point of the screen")
		}
		return x, y, nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if ref < 1 || ref > len(p.elements) {
		return 0, 0, Mistake(fmt.Sprintf("there is no element %d on the last screen read: read it again with phone_read", ref))
	}
	e := p.elements[ref-1]
	return e.X, e.Y, nil
}

// ascii refuses what input text can't type.
func ascii(text string) error {
	for _, r := range text {
		if r > 126 || (r < 32 && r != '\n') {
			return Mistake("only letters without accents, digits and the signs of an English keyboard can be typed on the phone: write it without accents or emoji")
		}
	}
	return nil
}

// typed is the commands that type text: input text takes no spaces and no
// new lines, so %s is a space, and Enter goes between the lines.
func typed(text string) []string {
	var out []string
	for i, line := range strings.Split(text, "\n") {
		if i > 0 {
			out = append(out, "input keyevent KEYCODE_ENTER")
		}
		if line != "" {
			out = append(out, "input text "+quote(strings.ReplaceAll(line, " ", "%s")))
		}
	}
	return out
}

// swipe is the command of a swipe: by a direction, over the middle of the
// screen, or between two points.
func swipe(row db.Phone, a Action) (string, error) {
	ms := a.Ms
	if ms <= 0 {
		ms = 300
	}
	ms = min(ms, 5000)
	w, h := int(row.Width), int(row.Height)
	x1, y1, x2, y2 := a.X, a.Y, a.X2, a.Y2
	switch a.Direction {
	case "up": // to see what is below
		x1, y1, x2, y2 = w/2, h*7/10, w/2, h*3/10
	case "down":
		x1, y1, x2, y2 = w/2, h*3/10, w/2, h*7/10
	case "left":
		x1, y1, x2, y2 = w*8/10, h/2, w*2/10, h/2
	case "right":
		x1, y1, x2, y2 = w*2/10, h/2, w*8/10, h/2
	case "":
		if x1 <= 0 || y1 <= 0 || x2 <= 0 || y2 <= 0 {
			return "", Mistake("give direction, or x, y, x2 and y2")
		}
	default:
		return "", Mistake("direction is up, down, left or right")
	}
	return fmt.Sprintf("input swipe %d %d %d %d %d", x1, y1, x2, y2, ms), nil
}

var keys = map[string]string{
	"back": "KEYCODE_BACK", "home": "KEYCODE_HOME", "recents": "KEYCODE_APP_SWITCH", "enter": "KEYCODE_ENTER",
	"delete": "KEYCODE_DEL", "backspace": "KEYCODE_DEL", "tab": "KEYCODE_TAB", "escape": "KEYCODE_ESCAPE", "space": "KEYCODE_SPACE",
	"up": "KEYCODE_DPAD_UP", "down": "KEYCODE_DPAD_DOWN", "left": "KEYCODE_DPAD_LEFT", "right": "KEYCODE_DPAD_RIGHT",
	"power": "KEYCODE_POWER", "volume_up": "KEYCODE_VOLUME_UP", "volume_down": "KEYCODE_VOLUME_DOWN",
	"menu": "KEYCODE_MENU", "search": "KEYCODE_SEARCH",
}

var keyName = regexp.MustCompile(`^KEYCODE_[A-Z0-9_]+$`)

func keycode(key string) (string, error) {
	if code, ok := keys[strings.ToLower(strings.TrimSpace(key))]; ok {
		return code, nil
	}
	if keyName.MatchString(key) {
		return key, nil
	}
	return "", Mistake("key is back, home, recents, enter, delete, tab, escape, space, up, down, left, right, power, volume_up, volume_down, menu, search, or a name like KEYCODE_CAMERA")
}

var packageName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$`)

// opening is the command that opens an app or an address.
func opening(a Action) (string, error) {
	switch {
	case a.App != "":
		if !packageName.MatchString(a.App) {
			return "", Mistake("app is a package, like com.android.settings: phone_open with no app lists the ones there are")
		}
		// monkey would be shorter, but it refuses to run on a phone with no
		// keys, as these are.
		return "c=$(cmd package resolve-activity --brief -a android.intent.action.MAIN -c android.intent.category.LAUNCHER " + a.App +
			" | tail -n 1); case \"$c\" in */*) am start -W -n \"$c\" 2>&1 | grep -E 'Error|Status';; *) echo 'Error: there is no app " + a.App + "';; esac", nil
	case a.URL != "":
		if strings.ContainsAny(a.URL, " \n") || !strings.Contains(a.URL, ":") {
			return "", Mistake("url is an address, like https://example.com")
		}
		return "am start -W -a android.intent.action.VIEW -d " + quote(a.URL) + " 2>&1 | grep -E 'Error|Status'", nil
	}
	return "", Mistake("give app or url")
}

// apps lists the apps that open from the launcher.
func apps(ctx context.Context, row db.Phone, c db.Connection) (string, error) {
	out, err := run(ctx, c, device(row, "cmd package query-activities --brief -a android.intent.action.MAIN -c android.intent.category.LAUNCHER"), callTime)
	if err != nil {
		return "", err
	}
	var list []string
	for line := range strings.Lines(string(out)) {
		line = strings.TrimSpace(line)
		if pkg, _, ok := strings.Cut(line, "/"); ok && packageName.MatchString(pkg) {
			list = append(list, pkg)
		}
	}
	slices.Sort(list)
	list = slices.Compact(list)
	return "the apps: " + strings.Join(list, ", "), nil
}

// install installs an APK, of the files or downloaded from an address, on
// the phone's server first.
func install(ctx context.Context, row db.Phone, c db.Connection, a Action) (string, error) {
	random := make([]byte, 6)
	rand.Read(random)
	path := "/tmp/" + Container(row.Slug) + "-" + hex.EncodeToString(random) + ".apk"
	var get string
	switch {
	case len(a.Content) > 0:
		result, err := ssh.Upload(ctx, c, path, a.Content)
		if err != nil {
			return "", err
		}
		if result.ExitCode != 0 {
			return "", failed(result.Stderr, result.Stdout)
		}
	case strings.HasPrefix(a.URL, "https://") || strings.HasPrefix(a.URL, "http://"):
		get = "curl -fsSL --max-time 600 --max-filesize 2000000000 -o " + path + " " + quote(a.URL) + " || { echo \"it didn't download\" >&2; exit 1; }\n"
	default:
		return "", Mistake("give file, an APK of the files, or url, the address of one")
	}
	out, err := run(ctx, c, get+adb(row)+"install -r -g "+path+" 2>&1; status=$?; rm -f "+path+"; exit $status", 15*time.Minute)
	if err != nil {
		return "", err
	}
	said := strings.TrimSpace(string(out))
	if i := strings.LastIndex(said, "\n"); i >= 0 {
		said = said[i+1:]
	}
	return "install: " + said, nil
}

// Port is a free port for a new phone on a server, from 15600.
func Port(taken []int32) int32 {
	for port := int32(15600); ; port++ {
		if !slices.Contains(taken, port) {
			return port
		}
	}
}
