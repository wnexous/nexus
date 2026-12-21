package phone

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"nexus/internal/db"
)

// A screen is read as text: what can be touched gets a number, like
// [3] button "OK", and the rest of what it says comes as it is.

// Element is what can be touched on a screen read, by its number.
type Element struct {
	N     int    `json:"n"`
	Kind  string `json:"kind"`
	Label string `json:"label"`
	X     int    `json:"x"` // its middle
	Y     int    `json:"y"`
}

// node is a node of what uiautomator dumps.
type node struct {
	Text          string `xml:"text,attr"`
	Desc          string `xml:"content-desc,attr"`
	ID            string `xml:"resource-id,attr"`
	Class         string `xml:"class,attr"`
	Clickable     bool   `xml:"clickable,attr"`
	LongClickable bool   `xml:"long-clickable,attr"`
	Scrollable    bool   `xml:"scrollable,attr"`
	Checkable     bool   `xml:"checkable,attr"`
	Checked       bool   `xml:"checked,attr"`
	Focused       bool   `xml:"focused,attr"`
	Password      bool   `xml:"password,attr"`
	Enabled       bool   `xml:"enabled,attr"`
	Selected      bool   `xml:"selected,attr"`
	Bounds        string `xml:"bounds,attr"`
	Nodes         []node `xml:"node"`
}

const (
	dumpPath  = "/data/local/tmp/nexus-ui.xml"
	focusMark = "NEXUS-FOCUS"
	readChars = 12000
)

// read reads the screen, keeps its elements for the next actions and
// answers with it as text.
func (p *Phone) read(ctx context.Context, row db.Phone, c db.Connection) (string, error) {
	// uiautomator fails while the screen moves: once more, then.
	command := device(row, "rm -f "+dumpPath+"; for i in 1 2 3; do uiautomator dump "+dumpPath+" >/dev/null 2>&1 && break; sleep 0.5; done; cat "+dumpPath+
		"; echo; echo "+focusMark+"; dumpsys window | grep -m1 mCurrentFocus")
	out, err := run(ctx, c, command, 45*time.Second)
	if err != nil {
		return "", err
	}
	dump, focus, _ := bytes.Cut(out, []byte(focusMark))
	text, elements := screen(dump, int(row.Width), int(row.Height))
	p.mu.Lock()
	p.elements = elements
	p.mu.Unlock()
	head := fmt.Sprintf("phone %s, %dx%d", row.Slug, row.Width, row.Height)
	if app := app(string(focus)); app != "" {
		head += ", app " + app
	}
	return head + "\n" + text, nil
}

var focused = regexp.MustCompile(`\{[0-9a-f]+ u\d+ ([^ }]+)\}`)

// app is the app on the screen, from what dumpsys tells of the focus.
func app(focus string) string {
	if match := focused.FindStringSubmatch(focus); match != nil {
		return match[1]
	}
	return ""
}

// screen turns a dump into text and the elements that have a number.
func screen(dump []byte, width, height int) (string, []Element) {
	start := bytes.Index(dump, []byte("<hierarchy"))
	if start < 0 {
		return "(the screen couldn't be read now: try phone_read again, or phone_see to look at it)\n", nil
	}
	var root struct {
		Nodes []node `xml:"node"`
	}
	if err := xml.Unmarshal(dump[start:], &root); err != nil {
		return "(the screen couldn't be read now: try phone_read again, or phone_see to look at it)\n", nil
	}
	var sb strings.Builder
	var elements []Element
	var walk func(n node, inside bool)
	walk = func(n node, inside bool) {
		label := label(n)
		acts := n.Clickable || n.LongClickable || n.Checkable || n.Scrollable || editable(n.Class)
		x1, y1, x2, y2, ok := bounds(n.Bounds)
		seen := ok && x2 > x1 && y2 > y1 && x2 > 0 && y2 > 0 && x1 < width && y1 < height
		if acts && seen && n.Enabled {
			if label == "" && !n.Scrollable {
				label = strings.Join(texts(n.Nodes, nil), " · ")
			}
			if label == "" {
				label = idName(n.ID)
			}
			e := Element{N: len(elements) + 1, Kind: kind(n), Label: short(label, 100), X: (max(x1, 0) + min(x2, width)) / 2, Y: (max(y1, 0) + min(y2, height)) / 2}
			elements = append(elements, e)
			fmt.Fprintf(&sb, "[%d] %s", e.N, e.Kind)
			if e.Label != "" {
				fmt.Fprintf(&sb, " %q", e.Label)
			}
			switch {
			case n.Checkable && n.Checked:
				sb.WriteString(" (on)")
			case n.Checkable:
				sb.WriteString(" (off)")
			}
			if n.Focused {
				sb.WriteString(" (focused)")
			}
			if n.Selected {
				sb.WriteString(" (selected)")
			}
			if n.Password {
				sb.WriteString(" (password)")
			}
			if n.Scrollable {
				sb.WriteString(" (scrolls)")
			}
			sb.WriteString("\n")
			// What it says is in its label, unless it scrolls: then it is a
			// list, and its items go on their own.
			inside = !n.Scrollable
		} else if label != "" && seen && !inside {
			sb.WriteString(short(label, 300) + "\n")
		}
		for _, child := range n.Nodes {
			walk(child, inside)
		}
	}
	for _, n := range root.Nodes {
		walk(n, false)
	}
	text := sb.String()
	if text == "" {
		text = "(nothing to read on the screen: phone_see shows it as a picture)\n"
	}
	if len(text) > readChars {
		text = text[:readChars] + "\n[the rest of the screen was cut]\n"
	}
	return text, elements
}

// label is what a node says of itself.
func label(n node) string {
	text := strings.Join(strings.Fields(n.Text), " ")
	desc := strings.Join(strings.Fields(n.Desc), " ")
	switch {
	case text != "" && desc != "" && desc != text:
		return text + " (" + desc + ")"
	case text != "":
		return text
	}
	return desc
}

// texts are what the nodes say, in order.
func texts(nodes []node, out []string) []string {
	for _, n := range nodes {
		if l := label(n); l != "" {
			out = append(out, l)
		}
		out = texts(n.Nodes, out)
	}
	return out
}

// kind is a short name of what a node is.
func kind(n node) string {
	class := n.Class[strings.LastIndex(n.Class, ".")+1:]
	switch {
	case editable(n.Class):
		return "field"
	case strings.Contains(class, "Switch"):
		return "switch"
	case strings.Contains(class, "CheckBox"):
		return "checkbox"
	case strings.Contains(class, "RadioButton"):
		return "radio"
	case strings.Contains(class, "Button"):
		return "button"
	case strings.Contains(class, "Image"):
		return "image"
	case n.Scrollable:
		return "list"
	case strings.Contains(class, "TextView"):
		return "text"
	}
	return "item"
}

// editable tells whether a class is a field to type in.
func editable(class string) bool {
	return strings.HasSuffix(class, "EditText") || strings.HasSuffix(class, "AutoCompleteTextView")
}

// idName is the name in a resource id, like search_button in
// com.app:id/search_button.
func idName(id string) string {
	if _, name, ok := strings.Cut(id, ":id/"); ok {
		return strings.ReplaceAll(name, "_", " ")
	}
	return ""
}

var corners = regexp.MustCompile(`^\[(-?\d+),(-?\d+)\]\[(-?\d+),(-?\d+)\]$`)

func bounds(s string) (x1, y1, x2, y2 int, ok bool) {
	match := corners.FindStringSubmatch(s)
	if match == nil {
		return 0, 0, 0, 0, false
	}
	n := make([]int, 4)
	for i := range n {
		n[i], _ = strconv.Atoi(match[i+1])
	}
	return n[0], n[1], n[2], n[3], true
}

func short(s string, n int) string {
	if len([]rune(s)) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}
