package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"nexus/internal/browser/cdp"
)

// A person watches a browser as a picture: Chrome sends a JPEG each time
// the page paints, and Nexus passes it on. Nobody watching, no picture:
// Chrome encodes nothing then.

// Viewer is someone watching a browser. It gets the newest picture and the
// newest state: one that is slow skips pictures, and never holds the others.
type Viewer struct {
	Wake chan struct{} // there is something new

	mu     sync.Mutex
	frame  []byte
	state  []byte
	closed bool
}

// Next returns the picture and the state that came since the last call;
// nil for none. Ended tells that the browser closed.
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

// Watch starts sending the browser's picture to a new viewer.
func (b *Browser) Watch(ctx context.Context) *Viewer {
	v := &Viewer{Wake: make(chan struct{}, 1)}
	b.mu.Lock()
	b.viewers[v] = true
	t := b.current
	b.mu.Unlock()
	if t != nil {
		b.cast(ctx, t)
	}
	state, _ := json.Marshal(b.State())
	v.put(nil, state)
	b.changed()
	return v
}

// Unwatch ends a viewer's watching.
func (b *Browser) Unwatch(v *Viewer) {
	b.mu.Lock()
	delete(b.viewers, v)
	t := b.casting
	if len(b.viewers) > 0 {
		t = nil
	} else {
		b.casting = nil
		b.unwatched = time.Now()
	}
	b.mu.Unlock()
	if t != nil {
		b.call(context.Background(), t.session, "Page.stopScreencast", nil, nil)
	}
	b.changed()
}

// cast makes a tab the one whose picture is sent.
func (b *Browser) cast(ctx context.Context, t *Tab) {
	b.mu.Lock()
	old := b.casting
	b.casting = t
	b.mu.Unlock()
	if old != nil && old != t {
		b.call(ctx, old.session, "Page.stopScreencast", nil, nil)
	}
	if old == t {
		// A new viewer of the same tab: Chrome sends a picture only when the
		// page paints, so ask for one now.
		b.call(ctx, t.session, "Page.stopScreencast", nil, nil)
	}
	b.call(ctx, t.session, "Page.startScreencast", map[string]any{"format": "jpeg", "quality": 60, "maxWidth": t.width, "maxHeight": t.height, "everyNthFrame": 1}, nil)
}

// frame passes a picture on to the viewers, and tells Chrome it may send
// the next one.
func (b *Browser) frame(e cdp.Event) {
	var p struct {
		Data      string `json:"data"`
		SessionID int    `json:"sessionId"`
	}
	if json.Unmarshal(e.Params, &p) != nil {
		return
	}
	go b.call(context.Background(), e.Session, "Page.screencastFrameAck", map[string]int{"sessionId": p.SessionID}, nil)
	jpeg, err := base64.StdEncoding.DecodeString(p.Data)
	if err != nil {
		return
	}
	b.mu.Lock()
	current := b.casting != nil && b.casting.session == e.Session
	if current {
		b.casting.shot = jpeg
	}
	viewers := make([]*Viewer, 0, len(b.viewers))
	for v := range b.viewers {
		viewers = append(viewers, v)
	}
	b.mu.Unlock()
	if !current || len(viewers) == 0 {
		return
	}
	for _, v := range viewers {
		v.put(jpeg, nil)
	}
}

// changed tells the viewers how the browser is now.
func (b *Browser) changed() {
	state, _ := json.Marshal(b.State())
	b.mu.Lock()
	viewers := make([]*Viewer, 0, len(b.viewers))
	for v := range b.viewers {
		viewers = append(viewers, v)
	}
	b.mu.Unlock()
	for _, v := range viewers {
		v.put(nil, state)
	}
}

// Input is what a person does on the picture of a browser.
type Input struct {
	T       string  `json:"t"`    // mouse, key, text, nav, tab, closetab, dialog, size
	Type    string  `json:"type"` // of a mouse event: mousePressed, mouseReleased, mouseMoved, mouseWheel; of a key: keyDown, keyUp
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Button  string  `json:"button"`
	Buttons int     `json:"buttons"`
	Clicks  int     `json:"clicks"`
	Mods    int     `json:"mods"`
	DX      float64 `json:"dx"`
	DY      float64 `json:"dy"`
	Key     string  `json:"key"`
	Code    string  `json:"code"`
	VK      int     `json:"vk"`
	Text    string  `json:"text"`
	URL     string  `json:"url"`
	N       int     `json:"n"`
	Accept  bool    `json:"accept"`
	W       int     `json:"w"` // of a size: the page's width and height, and whether as on a phone
	H       int     `json:"h"`
	Mobile  bool    `json:"mobile"`
}

// Input does what a person did on the picture. Doing something takes the
// browser from an agent, at once; moving the mouse over it doesn't.
func (b *Browser) Input(ctx context.Context, in Input) error {
	if in.T == "mouse" && in.Type == "mouseMoved" {
		b.mu.Lock()
		driving := b.driver == User
		b.mu.Unlock()
		if !driving {
			return nil
		}
	}
	b.drive(User)
	t := b.tab(0)
	if t == nil {
		return nil
	}
	b.acting.Lock()
	defer b.acting.Unlock()
	switch in.T {
	case "mouse":
		switch in.Type {
		case "mousePressed", "mouseReleased", "mouseMoved", "mouseWheel":
		default:
			return nil
		}
		button := in.Button
		if button != "left" && button != "right" && button != "middle" {
			button = "none"
		}
		if in.Type == "mousePressed" {
			b.mu.Lock()
			b.did.clicks++
			b.mu.Unlock()
		}
		return b.call(ctx, t.session, "Input.dispatchMouseEvent", map[string]any{"type": in.Type, "x": in.X, "y": in.Y, "button": button,
			"buttons": in.Buttons, "clickCount": in.Clicks, "modifiers": in.Mods, "deltaX": in.DX, "deltaY": in.DY}, nil)
	case "key":
		kind := "rawKeyDown"
		if in.Type == "keyUp" {
			kind = "keyUp"
		} else {
			b.mu.Lock()
			b.did.keys++
			b.mu.Unlock()
		}
		event := map[string]any{"type": kind, "key": in.Key, "code": in.Code, "windowsVirtualKeyCode": in.VK, "modifiers": in.Mods}
		if in.Key == "Enter" && kind != "keyUp" {
			event["type"], event["text"] = "keyDown", "\r"
		}
		return b.call(ctx, t.session, "Input.dispatchKeyEvent", event, nil)
	case "text":
		// What the person's own browser composed: accents, a paste. It is
		// passed on and never kept.
		b.mu.Lock()
		b.did.keys++
		b.mu.Unlock()
		return b.call(ctx, t.session, "Input.insertText", map[string]string{"text": in.Text}, nil)
	case "dialog":
		b.acting.Unlock()
		err := b.Answer(ctx, in.Accept, in.Text)
		b.acting.Lock()
		return err
	case "size":
		b.acting.Unlock()
		err := b.resize(ctx, User, t, in.W, in.H, in.Mobile)
		b.acting.Lock()
		return err
	case "tab":
		if other := b.tab(in.N); other != nil {
			b.show(other)
		}
	case "closetab":
		if other := b.tab(in.N); other != nil {
			return b.call(ctx, "", "Target.closeTarget", map[string]string{"targetId": other.target}, nil)
		}
	}
	return nil
}

// blank is a person opening a new tab with no page yet, as Chrome's + does.
func (m *Manager) blank(ctx context.Context, slug string) error {
	b, err := m.Open(ctx, slug, User)
	if err != nil {
		return err
	}
	b.drive(User)
	b.acting.Lock()
	defer b.acting.Unlock()
	b.mu.Lock()
	n := len(b.tabs)
	b.mu.Unlock()
	if n >= MaxTabs {
		return Mistake(fmt.Sprintf("this browser has %d tabs, the most it may have: close one first", MaxTabs))
	}
	t, err := b.newTab(ctx, "about:blank")
	if err != nil {
		return err
	}
	b.show(t)
	b.m.record(b.slug, User, "open", "", "a new tab")
	return nil
}

// Go is a person opening an address, or going back, forward or again; "new"
// opens a new tab with no page.
func (m *Manager) Go(ctx context.Context, slug, to string, newTab bool) error {
	to = strings.TrimSpace(to)
	if to == "new" {
		return m.blank(ctx, slug)
	}
	if to != "back" && to != "forward" && to != "reload" && !strings.Contains(to, "://") && !strings.HasPrefix(to, "data:") {
		to = "https://" + to
	}
	b, err := m.Open(ctx, slug, User)
	if err != nil {
		return err
	}
	b.drive(User)
	t := b.tab(0)
	if t == nil {
		if t, err = b.newTab(ctx, "about:blank"); err != nil {
			return err
		}
	}
	_, failed, err := b.open(ctx, User, t, Action{URL: to, NewTab: newTab})
	if err == nil && failed != "" {
		err = Mistake(strings.TrimSuffix(strings.TrimPrefix(failed, "error: "), ". What the browser shows:\n"))
	}
	return err
}
