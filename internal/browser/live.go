package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"log"
	"strings"
	"sync"
	"time"

	"nexus/internal/browser/cdp"
	"nexus/internal/video"
)

// A person watches a browser as a picture: Chrome sends a JPEG each time
// the page paints, and Nexus makes video of them, or passes them on to who
// plays none. Nobody watching, there is neither: Chrome encodes nothing then,
// or the first two of a tab an agent uses.

// Viewer is someone watching a tab of a browser, whichever they choose. It
// gets the frames of its video, or the newest picture, and the newest state:
// one that is slow skips some, and never holds the others.
type Viewer struct {
	Wake  chan struct{} // there is something new
	who   string        // the person
	tab   *Tab          // the one that is watched; the browser's mu guards it
	video bool          // it plays video; the browser's mu guards it

	mu     sync.Mutex
	frames video.Queue
	state  []byte
	closed bool
}

// Next returns the frames and the state that came since the last call; nil
// for none. A frame is a JPEG, or of the video, with a byte in front: 1 for a
// whole one, 0 for one that says only what changed. Ended tells that the
// browser closed.
func (v *Viewer) Next() (frames [][]byte, state []byte, ended bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	frames, state, v.state = v.frames.Take(), v.state, nil
	return frames, state, v.closed
}

// film gives it a frame of the video, and tells if it needs a whole one.
func (v *Viewer) film(frame []byte) (behind bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.frames.Add(frame) {
		return true
	}
	select {
	case v.Wake <- struct{}{}:
	default:
	}
	return false
}

func (v *Viewer) put(frame, state []byte) {
	v.mu.Lock()
	if frame != nil {
		v.frames.Only(frame)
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

// Watch starts sending the picture of a tab to a new viewer, who is a person;
// n 0 is the last one used. It comes as video if they play it and there is what makes it.
func (b *Browser) Watch(ctx context.Context, who string, n int, plays bool) *Viewer {
	t := b.tab(n)
	if t == nil {
		t = b.tab(0)
	}
	v := &Viewer{Wake: make(chan struct{}, 1), who: who, video: plays && video.Installed()}
	b.mu.Lock()
	b.viewers[v] = true
	b.mu.Unlock()
	b.look(ctx, v, t)
	return v
}

// turn makes a tab the one that a viewer watches, with its last picture. The
// caller holds the browser's mu, and tends the tab afterwards.
func (b *Browser) turn(v *Viewer, t *Tab) {
	v.tab = t
	if v.video {
		v.mu.Lock()
		v.frames.Restart()
		v.mu.Unlock()
	}
	b.film()
	switch {
	case t == nil:
	case v.video:
		b.films[t].Whole()
	case t.shot != nil:
		v.put(t.shot, nil)
	}
}

// film starts the video of each tab that someone who plays it watches, and
// ends the others'. The caller holds the browser's mu.
func (b *Browser) film() {
	wanted := map[*Tab]bool{}
	for v := range b.viewers {
		if v.video && v.tab != nil {
			wanted[v.tab] = true
		}
	}
	for t, maker := range b.films {
		if !wanted[t] {
			maker.Close()
			delete(b.films, t)
		}
	}
	for t := range wanted {
		if b.films[t] != nil {
			continue
		}
		var maker *video.Maker // what it calls waits for b.mu, and finds it here
		maker = video.Make(func(frame []byte) {
			b.mu.Lock()
			defer b.mu.Unlock()
			if b.films[t] == maker {
				b.filmed(t, frame)
			}
		}, func(err error) {
			b.mu.Lock()
			defer b.mu.Unlock()
			if b.films[t] == maker {
				b.unfilmed(t, err)
			}
		})
		if t.shot != nil {
			maker.Show(t.shot)
		}
		b.films[t] = maker
	}
}

// filmed gives a frame of a tab's video to who watches it. The caller holds
// b.mu.
func (b *Browser) filmed(t *Tab, frame []byte) {
	behind := false
	for v := range b.viewers {
		if v.video && v.tab == t {
			behind = v.film(frame) || behind
		}
	}
	if behind {
		b.films[t].Whole()
	}
}

// unfilmed gives pictures, from here on, to who watched a video that ended by
// itself. The caller holds b.mu.
func (b *Browser) unfilmed(t *Tab, err error) {
	log.Printf("browser %s: a tab can't be filmed, so it is shown in pictures: %v", b.slug, err)
	for v := range b.viewers {
		if v.video && v.tab == t {
			v.video = false
			if t.shot != nil {
				v.put(t.shot, nil)
			}
		}
	}
	b.film()
}

// look makes a tab the one that a viewer watches. It takes it from nobody.
func (b *Browser) look(ctx context.Context, v *Viewer, t *Tab) {
	b.mu.Lock()
	if !b.viewers[v] {
		b.mu.Unlock()
		return
	}
	old := v.tab
	b.turn(v, t)
	if old != nil && old != t && !b.attended(old) {
		old.unwatched = time.Now()
	}
	b.mu.Unlock()
	if old != nil && old != t {
		b.tend(ctx, old, false)
	}
	if t != nil {
		b.tend(ctx, t, true)
	}
	b.changed()
}

// Unwatch ends a viewer's watching.
func (b *Browser) Unwatch(v *Viewer) {
	b.mu.Lock()
	delete(b.viewers, v)
	b.film()
	t := v.tab
	if t != nil && !b.attended(t) {
		t.unwatched = time.Now()
	}
	b.mu.Unlock()
	if t != nil {
		b.tend(context.Background(), t, false)
	}
	b.changed()
}

// frame passes a picture on to who watches its tab, and tells Chrome it may
// send the next one. Nobody watching, it doesn't, and Chrome makes no more.
func (b *Browser) frame(e cdp.Event) {
	var p struct {
		Data      string `json:"data"`
		SessionID int    `json:"sessionId"`
	}
	if json.Unmarshal(e.Params, &p) != nil {
		return
	}
	b.mu.Lock()
	t := b.bySession(e.Session)
	watched := t != nil && t.watching
	b.mu.Unlock()
	if !watched {
		return
	}
	go b.call(context.Background(), e.Session, "Page.screencastFrameAck", map[string]int{"sessionId": p.SessionID}, nil)
	jpeg, err := base64.StdEncoding.DecodeString(p.Data)
	if err != nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	t.shot = jpeg
	if maker := b.films[t]; maker != nil {
		maker.Show(jpeg)
	}
	for v := range b.viewers {
		if v.tab == t && !v.video {
			v.put(jpeg, nil)
		}
	}
}

// changed tells the viewers how the browser is now.
func (b *Browser) changed() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for v := range b.viewers {
		state, _ := json.Marshal(b.state(v.tab))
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

// Input does what a person did on the picture, or on the tabs, of what they
// watch. Doing something in a page takes its tab from an agent, at once;
// moving the mouse over it, or watching another tab, takes nothing.
func (b *Browser) Input(ctx context.Context, v *Viewer, in Input) error {
	switch in.T {
	case "tab":
		if other := b.tab(in.N); other != nil && in.N != 0 {
			b.look(ctx, v, other)
		}
		return nil
	case "closetab":
		if other := b.tab(in.N); other != nil && in.N != 0 {
			return b.call(ctx, "", "Target.closeTarget", map[string]string{"targetId": other.target}, nil)
		}
		return nil
	}
	b.mu.Lock()
	t := v.tab
	driving := t != nil && t.driver == v.who
	b.mu.Unlock()
	if t == nil || in.T == "mouse" && in.Type == "mouseMoved" && !driving {
		return nil
	}
	b.drive(ctx, t, v.who)
	switch in.T {
	case "dialog":
		return b.answer(ctx, t, in.Accept, in.Text)
	case "size":
		return b.resize(ctx, v.who, t, in.W, in.H, in.Mobile)
	}
	t.acting.Lock()
	defer t.acting.Unlock()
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
		if in.Type == "mouseMoved" && button == "none" {
			// A drag: Chrome tells the page which button is down only if it
			// is named in each move too, and many sliders ask that.
			switch {
			case in.Buttons&1 != 0:
				button = "left"
			case in.Buttons&2 != 0:
				button = "right"
			case in.Buttons&4 != 0:
				button = "middle"
			}
		}
		do := func() error {
			return b.call(ctx, t.session, "Input.dispatchMouseEvent", map[string]any{"type": in.Type, "x": in.X, "y": in.Y, "button": button,
				"buttons": in.Buttons, "clickCount": in.Clicks, "modifiers": in.Mods, "deltaX": in.DX, "deltaY": in.DY}, nil)
		}
		if in.Type == "mousePressed" {
			b.mu.Lock()
			t.did.clicks++
			b.mu.Unlock()
			return b.reaching(ctx, t, do)
		}
		err := do()
		if in.Type == "mouseReleased" {
			b.tapped(ctx, t)
		}
		return err
	case "key":
		kind := "rawKeyDown"
		if in.Type == "keyUp" {
			kind = "keyUp"
		} else {
			b.mu.Lock()
			t.did.keys++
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
		t.did.keys++
		b.mu.Unlock()
		return b.call(ctx, t.session, "Input.insertText", map[string]string{"text": in.Text}, nil)
	}
	return nil
}

// Go is who, a person, opening an address, or going back, forward or again, in the
// tab they watch, or in the last one they used when they watch none (v nil);
// "new" opens a new tab with no page. A new tab is the one they watch then.
func (m *Manager) Go(ctx context.Context, who, slug, to string, newTab bool, v *Viewer) error {
	b, err := m.Open(ctx, slug, who)
	if err != nil {
		return err
	}
	to = strings.TrimSpace(to)
	history := to == "back" || to == "forward" || to == "reload"
	if to != "new" && !history {
		if !strings.Contains(to, "://") && !strings.HasPrefix(to, "data:") {
			to = "https://" + to
		}
		if err := m.address(ctx, to); err != nil {
			return err
		}
	}
	var t *Tab
	switch {
	case to == "new" || newTab && !history:
		if t, err = b.another(ctx); err != nil {
			return err
		}
		defer b.changed()
	case v != nil:
		b.mu.Lock()
		t = v.tab
		b.mu.Unlock()
	}
	if t == nil {
		if t, err = b.mine(ctx, who, true); err != nil {
			return err
		}
	}
	b.drive(ctx, t, who)
	if v != nil {
		b.mu.Lock()
		watching := v.tab == t
		b.mu.Unlock()
		if !watching {
			b.look(ctx, v, t)
		}
	}
	if to == "new" {
		b.m.record(b.slug, who, "open", "", "a new tab")
		return nil
	}
	failed, err := b.open(ctx, who, t, to)
	if err == nil && failed != "" {
		err = Mistake(strings.TrimSuffix(strings.TrimPrefix(failed, "error: "), ". What the browser shows:\n"))
	}
	return err
}
