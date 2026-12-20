package browser

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// A page is given to a model as text, made from the tree Chrome builds for
// screen readers: what a person can act on gets a number, like
// [7] button "Entrar", and the rest is there to read. A model without vision
// drives with that, and one with vision reads less.

// axNode is a node of Chrome's accessibility tree.
type axNode struct {
	NodeID     string   `json:"nodeId"`
	Ignored    bool     `json:"ignored"`
	Role       axValue  `json:"role"`
	Name       axValue  `json:"name"`
	Value      axValue  `json:"value"`
	Properties []axProp `json:"properties"`
	ChildIDs   []string `json:"childIds"`
	ParentID   string   `json:"parentId"`
	Backend    int64    `json:"backendDOMNodeId"`
}

type axProp struct {
	Name  string  `json:"name"`
	Value axValue `json:"value"`
}

type axValue struct {
	Value json.RawMessage `json:"value"`
}

// String is the value as text, whatever its kind.
func (v axValue) String() string {
	if len(v.Value) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(v.Value, &s) == nil {
		return s
	}
	return string(v.Value) // true, false, a number
}

func (n *axNode) prop(name string) string {
	for _, p := range n.Properties {
		if p.Name == name {
			return p.Value.String()
		}
	}
	return ""
}

// acted are the roles a person acts on: they get a number.
var acted = map[string]bool{
	"button": true, "link": true, "textbox": true, "searchbox": true, "combobox": true, "listbox": true,
	"checkbox": true, "radio": true, "switch": true, "slider": true, "spinbutton": true, "tab": true,
	"menuitem": true, "menuitemcheckbox": true, "menuitemradio": true, "option": true, "treeitem": true,
	"DisclosureTriangle": true, "ColorWell": true, "Date": true, "DateTime": true, "InputTime": true,
}

// shown are the names of roles that have another one in Chrome.
var shown = map[string]string{
	"DisclosureTriangle": "button", "ColorWell": "color field", "Date": "date field", "DateTime": "date and time field",
	"InputTime": "time field", "Iframe": "frame", "IframePresentational": "frame",
}

const (
	maxName    = 120 // characters of an element's name
	maxLink    = 80  // characters of where a link goes
	maxChoices = 30  // choices of a list that are told
	maxLine    = 500 // characters of text joined in one line
)

// element is what a number of a page stands for.
type element struct {
	backend  int64
	role     string
	name     string
	native   bool // a <select>: its choice is set, not clicked
	disabled bool
}

// label is the element's role as the page's text names it.
func (e element) label() string {
	if s, ok := shown[e.role]; ok {
		return s
	}
	return e.role
}

// page is a page as text.
type page struct {
	lines    []string
	elements map[int]element // by number
}

// renderer turns a tree into a page. number gives the number of a node,
// which stays the same while the node lives, and tells whether it is new
// since the last page the agent got.
type renderer struct {
	nodes  map[string]*axNode
	base   *url.URL
	secret map[int64]bool // fields whose value is never told: passwords, codes, cards
	number func(backend int64) (n int, fresh bool)
	out    page
	item   bool // the next text starts an item of a list
	joins  bool // the last line is text that more text may join
}

func render(nodes []axNode, pageURL string, secret map[int64]bool, number func(int64) (int, bool)) page {
	r := &renderer{nodes: make(map[string]*axNode, len(nodes)), secret: secret, number: number, out: page{elements: map[int]element{}}}
	r.base, _ = url.Parse(pageURL)
	var root *axNode
	for i := range nodes {
		n := &nodes[i]
		r.nodes[n.NodeID] = n
		if n.ParentID == "" && root == nil {
			root = n
		}
	}
	if root != nil {
		r.children(root, false)
	}
	return r.out
}

func (r *renderer) children(n *axNode, quiet bool) {
	for _, id := range n.ChildIDs {
		if c := r.nodes[id]; c != nil {
			r.walk(c, quiet)
		}
	}
}

// walk writes a node and what is under it. Quiet, under an element that
// already told its name, it writes only what can be acted on.
func (r *renderer) walk(n *axNode, quiet bool) {
	role := n.Role.String()
	name := oneLine(n.Name.String())
	switch {
	case n.Ignored:
		r.children(n, quiet)
	case acted[role]:
		r.element(n, role, name)
	case role == "StaticText":
		if !quiet {
			r.text(name)
		}
	case role == "heading":
		if name != "" && !quiet {
			r.line(fmt.Sprintf("heading %q", short(name, maxName)))
			quiet = true
		}
		r.children(n, quiet)
	case role == "image" || role == "img":
		if name != "" && !quiet {
			r.line(fmt.Sprintf("image %q", short(name, maxName)))
		}
	case role == "Iframe" || role == "IframePresentational":
		what := "its content isn't in this text"
		if strings.Contains(strings.ToLower(name), "captcha") {
			what = "a captcha: you can't solve it, so ask the owner with browser_ask"
		}
		r.line(fmt.Sprintf("frame %q (%s)", short(name, maxName), what))
		r.children(n, quiet)
	case role == "dialog" || role == "alertdialog":
		if !quiet {
			r.line(fmt.Sprintf("dialog %q:", short(name, maxName)))
		}
		r.children(n, quiet)
	case role == "LabelText":
		// Its text is the name of the field it labels.
		r.children(n, true)
	case role == "listitem":
		r.item = !quiet
		r.children(n, quiet)
		r.item, r.joins = false, false
	case role == "paragraph" || role == "blockquote" || role == "cell" || role == "gridcell" || role == "columnheader" || role == "rowheader":
		r.joins = false
		r.children(n, quiet)
		r.joins = false
	case role == "row":
		if !quiet && !r.acts(n) {
			var cells []string
			for _, id := range n.ChildIDs {
				if c := r.nodes[id]; c != nil && !c.Ignored {
					cells = append(cells, short(oneLine(c.Name.String()), maxName))
				}
			}
			if len(cells) > 0 {
				r.line("row: " + strings.Join(cells, " | "))
			}
			return
		}
		r.children(n, quiet)
	case role == "ListMarker" || role == "InlineTextBox" || role == "LineBreak":
	default:
		r.children(n, quiet)
	}
}

// acts tells whether something under a node can be acted on.
func (r *renderer) acts(n *axNode) bool {
	for _, id := range n.ChildIDs {
		if c := r.nodes[id]; c != nil && ((!c.Ignored && acted[c.Role.String()]) || r.acts(c)) {
			return true
		}
	}
	return false
}

// element writes something a person acts on, with its number and state.
func (r *renderer) element(n *axNode, role, name string) {
	if n.Backend == 0 {
		r.children(n, true)
		return
	}
	number, fresh := r.number(n.Backend)
	e := element{backend: n.Backend, role: role, name: short(name, maxName), native: role == "combobox" && n.prop("hasPopup") == "menu" && r.popup(n) != nil,
		disabled: n.prop("disabled") == "true"}
	r.out.elements[number] = e
	label := e.label()
	var sb strings.Builder
	if fresh {
		sb.WriteString("*")
	}
	fmt.Fprintf(&sb, "[%d] %s %q", number, label, e.name)
	switch {
	case r.secret[n.Backend]:
		sb.WriteString(" (its value is never told: a password or a code. If the owner must type it, use browser_ask)")
	case role == "textbox" || role == "searchbox" || role == "combobox" || role == "slider" || role == "spinbutton" || strings.HasSuffix(label, "field"):
		if v := oneLine(n.Value.String()); v != "" {
			fmt.Fprintf(&sb, " = %q", short(v, maxName))
		}
	}
	if role == "link" {
		if to := r.link(n.prop("url")); to != "" {
			sb.WriteString(" -> " + to)
		}
	}
	for _, state := range []struct{ prop, is, says string }{
		{"checked", "true", "checked"}, {"checked", "mixed", "partly checked"}, {"selected", "true", "selected"},
		{"pressed", "true", "pressed"}, {"expanded", "true", "expanded"}, {"disabled", "true", "disabled"},
		{"required", "true", "required"}, {"readonly", "true", "read only"}, {"invalid", "true", "invalid"},
	} {
		if n.prop(state.prop) == state.is {
			sb.WriteString(" (" + state.says + ")")
		}
	}
	if role == "combobox" || role == "listbox" {
		// Its choices are told with it, and not each with a number: a list of
		// countries would fill the page.
		if list := r.choices(n); len(list) > 0 && (e.native || role == "combobox") {
			more := ""
			if len(list) > maxChoices {
				more = fmt.Sprintf(", and %d more", len(list)-maxChoices)
				list = list[:maxChoices]
			}
			sb.WriteString(" (choices: " + strings.Join(list, ", ") + more + ")")
			r.line(sb.String())
			if e.native {
				return
			}
			r.children(n, true)
			return
		}
	}
	r.line(sb.String())
	if role == "Date" || role == "DateTime" || role == "InputTime" {
		return // its day, month and year are typed through it, at once
	}
	r.children(n, true)
}

// popup is the list of a <select>, which Chrome keeps under it.
func (r *renderer) popup(n *axNode) *axNode {
	for _, id := range n.ChildIDs {
		if c := r.nodes[id]; c != nil && c.Role.String() == "MenuListPopup" {
			return c
		}
	}
	return nil
}

// choices are the names of the options under a list.
func (r *renderer) choices(n *axNode) []string {
	var out []string
	var find func(*axNode)
	find = func(n *axNode) {
		for _, id := range n.ChildIDs {
			c := r.nodes[id]
			if c == nil {
				continue
			}
			if !c.Ignored && c.Role.String() == "option" {
				if name := oneLine(c.Name.String()); name != "" {
					out = append(out, strconv.Quote(short(name, 60)))
				}
				continue
			}
			find(c)
		}
	}
	find(n)
	return out
}

// link tells where a link goes: its path on the same site, the whole
// address on another.
func (r *renderer) link(to string) string {
	if to == "" || strings.HasPrefix(to, "javascript:") || strings.HasPrefix(to, "data:") {
		return ""
	}
	if u, err := url.Parse(to); err == nil && r.base != nil && u.Host == r.base.Host && u.Scheme == r.base.Scheme {
		to = u.RequestURI()
		if u.Fragment != "" {
			to += "#" + u.Fragment
		}
	}
	return short(to, maxLink)
}

// text writes what the page says, joining what is said in a row.
func (r *renderer) text(s string) {
	if s == "" {
		return
	}
	switch last := len(r.out.lines) - 1; {
	case r.item:
		r.item = false
		r.line("- " + s)
	case r.joins && len(r.out.lines[last])+len(s) < maxLine:
		r.out.lines[last] += " " + s
	default:
		r.line("text: " + s)
	}
	r.joins = true
}

func (r *renderer) line(s string) {
	r.out.lines = append(r.out.lines, s)
	r.joins = false
}

// oneLine keeps a text on its line, with single spaces.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// short cuts a text to n characters.
func short(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
