package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"nexus/internal/browser/cdp"
	"nexus/internal/db"
)

// Browser is a browser that is open.
type Browser struct {
	m    *Manager
	slug string
	name string
	idle time.Duration // without use, it closes by itself
	keep bool          // it stays open: it never closes by itself
	conn *cdp.Conn
	ua   string // what its Chrome says it is, to say the same as a phone

	acting  sync.Mutex // one thing is done to it at a time, whoever does it
	sizing  sync.Mutex // held while a page changes size and while its picture is taken
	keeping sync.Mutex // one look at a time at whether its watchers' pages are open

	mu        sync.Mutex // guards what follows
	tabs      []*Tab
	current   *Tab
	last      int       // the number of the newest tab
	driver    string    // who may act now: "", User or agent:<slug>
	drove     time.Time // the driver's last action
	unwatched time.Time // when the last person stopped watching it
	waiting   string    // the agent to tell when the person gives the browser back
	did       did       // what the person did since taking it
	used      time.Time // anyone's last action
	viewers   map[*Viewer]bool
	cursor    *Cursor         // where an agent last clicked, to draw its pointer
	casting   *Tab            // the tab whose picture is being sent
	attaching map[string]bool // the tabs that are being followed right now

	watchers []db.BrowserWatcher    // the scripts that watch its pages, the ones that are on
	told     map[string][]time.Time // when each of them last became events, to hold a runaway one
	closing  bool                   // it is being closed on purpose

	notifications bool        // its sites' notifications become events
	notifiedAt    float64     // Chrome's time of the last service worker's one that did
	noticed       []time.Time // when they last did, to hold a flood
}

// did counts what a person did in a browser: what they typed is never kept.
type did struct {
	clicks, keys int
	went         []string
}

// Tab is a tab of an open browser.
type Tab struct {
	n       int // what agents and people call it
	target  string
	session string
	width   int // of its page, in pixels
	height  int
	mobile  bool   // it is shown as on a phone
	doc     string // the document its watchers were started in
	url     string
	title   string
	loading bool      // a page is coming
	quiet   bool      // its network is at rest
	stopped time.Time // when the last page finished coming
	crashed bool
	dialog  *Dialog
	shot    []byte // the last picture of its page, JPEG: Chrome draws only the tab that is seen

	// The numbers of the page's elements: one stays with its element while
	// the page lives.
	numbers  map[int64]int
	next     int
	elements map[int]element // of the last page told
	told     map[int64]bool  // the elements of the last page told, to mark the new ones; nil before the first
}

// Dialog is an alert, a confirm or a prompt that a page opened: the page
// stands still until it is answered.
type Dialog struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

// Cursor is where an agent last clicked.
type Cursor struct {
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	Label string  `json:"label"`
}

// call asks the browser, or a tab, for something, without waiting forever:
// a page with a dialog open answers nothing.
func (b *Browser) call(ctx context.Context, session, method string, params, result any) error {
	ctx, cancel := context.WithTimeout(ctx, callTime)
	defer cancel()
	err := b.conn.Call(ctx, session, method, params, result)
	if err != nil && ctx.Err() == context.DeadlineExceeded {
		return Mistake(fmt.Sprintf("the page didn't answer in %s", callTime))
	}
	return err
}

// tab returns the tab with a number, or the current one for 0.
func (b *Browser) tab(n int) *Tab {
	b.mu.Lock()
	defer b.mu.Unlock()
	if n == 0 {
		return b.current
	}
	for _, t := range b.tabs {
		if t.n == n {
			return t
		}
	}
	return nil
}

func (b *Browser) byTarget(target string) *Tab {
	for _, t := range b.tabs {
		if t.target == target {
			return t
		}
	}
	return nil
}

func (b *Browser) bySession(session string) *Tab {
	for _, t := range b.tabs {
		if t.session == session {
			return t
		}
	}
	return nil
}

type targetInfo struct {
	TargetID string `json:"targetId"`
	Type     string `json:"type"`
	Title    string `json:"title"`
	URL      string `json:"url"`
	OpenerID string `json:"openerId"`
}

// on takes what Chrome tells. It is called for one event at a time.
func (b *Browser) on(e cdp.Event) {
	switch e.Method {
	case "Target.targetCreated", "Target.targetInfoChanged":
		var p struct {
			TargetInfo targetInfo `json:"targetInfo"`
		}
		if json.Unmarshal(e.Params, &p) != nil || p.TargetInfo.Type != "page" {
			return
		}
		b.mu.Lock()
		t := b.byTarget(p.TargetInfo.TargetID)
		if t != nil {
			t.url, t.title = p.TargetInfo.URL, p.TargetInfo.Title
		}
		b.mu.Unlock()
		if t == nil && e.Method == "Target.targetCreated" {
			b.attach(p.TargetInfo)
		}
		b.changed()
	case "Target.targetDestroyed", "Target.targetCrashed":
		var p struct {
			TargetID string `json:"targetId"`
		}
		json.Unmarshal(e.Params, &p)
		b.mu.Lock()
		t := b.byTarget(p.TargetID)
		if t != nil && e.Method == "Target.targetCrashed" {
			t.crashed = true
		} else if t != nil {
			b.drop(t)
		}
		b.mu.Unlock()
		b.changed()
	case "Page.frameStartedLoading", "Page.frameStoppedLoading", "Page.lifecycleEvent":
		var p struct {
			FrameID  string `json:"frameId"`
			LoaderID string `json:"loaderId"`
			Name     string `json:"name"`
		}
		json.Unmarshal(e.Params, &p)
		b.mu.Lock()
		t := b.bySession(e.Session)
		if t == nil || p.FrameID != t.target { // only the page's own frame counts
			b.mu.Unlock()
			return
		}
		if p.Name == "DOMContentLoaded" {
			// A new page is there: its watchers start in it.
			go b.startWatchers(context.Background(), t, p.LoaderID)
		}
		was := t.loading
		switch {
		case e.Method == "Page.frameStartedLoading":
			t.loading, t.quiet = true, false
		case e.Method == "Page.frameStoppedLoading":
			t.loading, t.stopped = false, time.Now()
		case p.Name == "networkAlmostIdle":
			t.quiet = true
		}
		is := t.loading
		b.mu.Unlock()
		if was != is {
			b.changed()
		}
	case "Page.frameNavigated":
		var p struct {
			Frame struct {
				ID       string `json:"id"`
				ParentID string `json:"parentId"`
				URL      string `json:"url"`
			} `json:"frame"`
		}
		json.Unmarshal(e.Params, &p)
		if p.Frame.ParentID != "" {
			return
		}
		b.mu.Lock()
		if t := b.bySession(e.Session); t != nil {
			// Another page: its elements are others, and so are their numbers.
			t.url, t.crashed = p.Frame.URL, false
			t.numbers, t.next, t.elements, t.told = map[int64]int{}, 0, nil, nil
		}
		b.mu.Unlock()
		b.changed()
	case "Page.javascriptDialogOpening":
		var p Dialog
		json.Unmarshal(e.Params, &p)
		if p.Type == "beforeunload" {
			// "Leave this page?": nobody is there to be asked.
			go b.call(context.Background(), e.Session, "Page.handleJavaScriptDialog", map[string]bool{"accept": true}, nil)
			return
		}
		b.mu.Lock()
		if t := b.bySession(e.Session); t != nil {
			t.dialog = &p
		}
		b.mu.Unlock()
		b.changed()
	case "Page.javascriptDialogClosed":
		b.mu.Lock()
		if t := b.bySession(e.Session); t != nil {
			t.dialog = nil
		}
		b.mu.Unlock()
		b.changed()
	case "Page.screencastFrame":
		b.frame(e)
	case "Runtime.bindingCalled":
		b.heard(e)
	case "BackgroundService.backgroundServiceEventReceived":
		b.pushed(e)
	}
}

// attach starts following a tab that Chrome has, unless it is followed
// already: Chrome tells of a tab, and is asked for the ones it has.
func (b *Browser) attach(info targetInfo) {
	ctx := context.Background()
	b.mu.Lock()
	known := b.byTarget(info.TargetID) != nil || b.attaching[info.TargetID]
	if !known {
		if b.attaching == nil {
			b.attaching = map[string]bool{}
		}
		b.attaching[info.TargetID] = true
	}
	b.mu.Unlock()
	if known {
		return
	}
	defer func() {
		b.mu.Lock()
		delete(b.attaching, info.TargetID)
		b.mu.Unlock()
	}()
	var attached struct {
		SessionID string `json:"sessionId"`
	}
	if err := b.call(ctx, "", "Target.attachToTarget", map[string]any{"targetId": info.TargetID, "flatten": true}, &attached); err != nil {
		return
	}
	s := attached.SessionID
	b.call(ctx, s, "Page.enable", nil, nil)
	b.call(ctx, s, "Page.setLifecycleEventsEnabled", map[string]bool{"enabled": true}, nil)
	// The same size always: the picture, the screenshots and where a click
	// lands don't depend on a window nobody sees.
	b.call(ctx, s, "Emulation.setDeviceMetricsOverride", map[string]any{"width": Width, "height": Height, "deviceScaleFactor": 1, "mobile": false}, nil)
	// A browser here has no fingerprint, phone or key to sign in with. Asked
	// for a passkey, Chrome alone waits for one until the site gives up, and
	// a login hangs on it. A virtual authenticator whose user check always
	// fails answers every passkey request at once with NotAllowedError, as
	// if the person had said no: sites go on to the password, and no passkey
	// is ever made in it. Without an authenticator at all, Chrome waits.
	b.call(ctx, s, "WebAuthn.enable", map[string]any{"enableUI": false}, nil)
	b.call(ctx, s, "WebAuthn.addVirtualAuthenticator", map[string]any{"options": map[string]any{
		"protocol": "ctap2", "ctap2Version": "ctap2_1", "transport": "internal", "hasResidentKey": true,
		"hasUserVerification": true, "isUserVerified": false, "automaticPresenceSimulation": true,
	}}, nil)
	b.mu.Lock()
	b.last++
	t := &Tab{n: b.last, target: info.TargetID, session: s, url: info.URL, title: info.Title, quiet: true, numbers: map[int64]int{},
		width: Width, height: Height}
	b.tabs = append(b.tabs, t)
	// A tab that the current one opened is where things go on.
	opened := b.current != nil && info.OpenerID == b.current.target
	if b.current == nil || opened {
		b.current = t
	}
	b.mu.Unlock()
	if opened {
		b.show(t)
	}
	b.listen(ctx, t)
	b.hearNotices(ctx, t)
	b.startWatchers(ctx, t, "")
}

// drop forgets a tab that is gone. The caller holds b.mu.
func (b *Browser) drop(t *Tab) {
	for i, other := range b.tabs {
		if other == t {
			b.tabs = append(b.tabs[:i], b.tabs[i+1:]...)
			break
		}
	}
	if b.current == t {
		b.current = nil
		if len(b.tabs) > 0 {
			b.current = b.tabs[len(b.tabs)-1]
			go b.show(b.current)
		}
	}
	if b.casting == t {
		b.casting = nil
	}
}

// newTab opens a tab and waits for Chrome to tell of it.
func (b *Browser) newTab(ctx context.Context, url string) (*Tab, error) {
	var created struct {
		TargetID string `json:"targetId"`
	}
	if err := b.call(ctx, "", "Target.createTarget", map[string]string{"url": url}, &created); err != nil {
		return nil, err
	}
	for range 100 {
		b.mu.Lock()
		t := b.byTarget(created.TargetID)
		b.mu.Unlock()
		if t != nil {
			return t, nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return nil, Mistake("the new tab didn't open")
}

// show makes a tab the one that is seen: by people, and by Chrome, which
// draws only that one.
func (b *Browser) show(t *Tab) {
	ctx := context.Background()
	b.mu.Lock()
	b.current = t
	watched := len(b.viewers) > 0
	b.mu.Unlock()
	b.call(ctx, "", "Target.activateTarget", map[string]string{"targetId": t.target}, nil)
	if watched {
		b.cast(ctx, t)
	}
	b.changed()
}

// restore opens again the tabs a browser had when it closed, unless Chrome
// did it by itself.
func (b *Browser) restore(ctx context.Context, saved json.RawMessage) {
	var urls []string
	if json.Unmarshal(saved, &urls) != nil || len(urls) == 0 {
		return
	}
	b.mu.Lock()
	blank := true
	for _, t := range b.tabs {
		blank = blank && !strings.HasPrefix(t.url, "http")
	}
	first := b.current
	b.mu.Unlock()
	if !blank {
		return
	}
	for i, u := range urls {
		if i >= MaxTabs {
			break
		}
		if i == 0 && first != nil {
			b.call(ctx, first.session, "Page.navigate", map[string]string{"url": u}, nil)
			continue
		}
		b.newTab(ctx, u)
	}
	if first != nil {
		b.show(first)
	}
}

// drive makes who the driver, if it may be: a person always may, at once,
// and an agent may when nobody else is driving.
func (b *Browser) drive(who string) error {
	b.mu.Lock()
	now := time.Now()
	was := b.driver
	var err error
	switch {
	case who == User:
		if agent, ok := strings.CutPrefix(b.driver, "agent:"); ok {
			b.waiting = agent
		}
		if b.driver != User {
			b.did = did{}
		}
		b.driver = User
	case b.driver == who || b.driver == "":
		b.driver = who
	case b.driver == User:
		if len(b.viewers) > 0 || now.Sub(b.drove) < driveTime {
			b.waiting = strings.TrimPrefix(who, "agent:")
			err = Mistake(fmt.Sprintf("the owner is driving this browser now. Don't try again: you get an event browser.%s.returned when they give it back. End your turn, or work on something else.", b.slug))
		} else {
			b.driver = who
		}
	case now.Sub(b.drove) < driveTime:
		err = Mistake(fmt.Sprintf("agent %q is using this browser since %s. Use another one, or ask it with emit.", strings.TrimPrefix(b.driver, "agent:"), b.drove.Format("15:04")))
	default:
		b.driver = who
	}
	if err == nil {
		b.drove, b.used = now, now
	}
	is := b.driver
	b.mu.Unlock()
	if is != was {
		if is == User {
			b.m.record(b.slug, User, "take", "", "")
		}
		b.changed()
		b.m.changed(b.slug)
	}
	return err
}

// Take makes the person the driver.
func (b *Browser) Take() { b.drive(User) }

// Give ends the person's driving, and tells the agent that asked for the
// browser, or that was driving it, how the browser is.
func (b *Browser) Give(ctx context.Context, note string) {
	if r, err := b.m.q.OpenBrowserRequest(ctx, b.slug); err == nil {
		b.m.Answer(ctx, r.ID, true, note) // what was asked is done
		return
	}
	b.mu.Lock()
	if b.driver != User {
		b.mu.Unlock()
		return
	}
	agent, what := b.waiting, b.did
	b.driver, b.waiting, b.did = "", "", did{}
	b.mu.Unlock()
	b.m.record(b.slug, User, "give", "", note)
	if agent != "" {
		b.m.tell(agent, b.slug, "returned", nil, b.handover(ctx, note, what))
	}
	b.changed()
	b.m.changed(b.slug)
}

// handover is what an agent is told when a person is done in a browser:
// what they did, in kinds and counts, and the page as it is. What they typed
// is never told, since it is never kept.
func (b *Browser) handover(ctx context.Context, note string, what did) map[string]any {
	out := map[string]any{"browser": b.slug,
		"what": "The owner is done in the browser. That doesn't prove that what you needed happened: check the page before going on."}
	if note != "" {
		out["note"] = note
	}
	var owner []string
	for _, u := range what.went {
		owner = append(owner, "went to "+u)
	}
	if what.clicks > 0 {
		owner = append(owner, fmt.Sprintf("clicked %d times", what.clicks))
	}
	if what.keys > 0 {
		owner = append(owner, "typed (what they typed is never recorded)")
	}
	if owner != nil {
		out["the_owner"] = owner
	}
	if t := b.tab(0); t != nil {
		text, err := b.text(ctx, t, "", 0, 3000)
		if err == nil {
			out["page"] = text
		}
	}
	return out
}

// doing says in a few words how a browser is, for a list.
func (b *Browser) doing() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case b.driver == User:
		return "the owner is driving"
	case b.driver != "" && time.Since(b.drove) < driveTime:
		return strings.TrimPrefix(b.driver, "agent:") + " is driving"
	}
	return fmt.Sprintf("idle for %d minutes", int(time.Since(b.used).Minutes()))
}

// tick is the browser's turn of the clock: a person who left without giving
// it back gives it back, and so does one who watches but does nothing, unless
// an agent asked them for help; and a browser nobody uses closes.
func (b *Browser) tick(ctx context.Context) {
	b.mu.Lock()
	now := time.Now()
	watched := len(b.viewers) > 0
	left, idle := gone(watched, now, b.unwatched, b.drove)
	if b.driver != User {
		left, idle = false, false
	}
	unused := !watched && !b.keep && now.Sub(b.used) > b.idle
	b.mu.Unlock()
	if idle {
		if _, err := b.m.q.OpenBrowserRequest(ctx, b.slug); err == nil {
			left = false // asked for help: the person may be finding a code
		}
	}
	if left {
		b.Give(ctx, "")
	}
	b.keepWatched(ctx)
	if !unused {
		return
	}
	if _, err := b.m.q.OpenBrowserRequest(ctx, b.slug); err == nil {
		return // someone was asked to come: it waits for them
	}
	if err := b.m.Close(ctx, b.slug, "nexus"); err != nil {
		return
	}
}

// gone says whether a person who drives a browser let it go: they stopped
// watching it a while ago (left), or watch it and did nothing in it for
// driveTime (idle).
func gone(watched bool, now, unwatched, drove time.Time) (left, idle bool) {
	if !watched {
		return now.Sub(unwatched) > leaveTime && now.Sub(drove) > leaveTime, false
	}
	idle = now.Sub(drove) > driveTime
	return idle, idle
}

// State is how a browser is now, for the web app.
type State struct {
	Open    bool       `json:"open"`
	Driver  string     `json:"driver"` // "", user or agent:<slug>
	Waiting string     `json:"waiting,omitempty"`
	Tabs    []TabState `json:"tabs"`
	Dialog  *Dialog    `json:"dialog,omitempty"`
	Cursor  *Cursor    `json:"cursor,omitempty"`
	Viewers int        `json:"viewers"`
}

// TabState is a tab, for the web app.
type TabState struct {
	N       int    `json:"n"`
	URL     string `json:"url"`
	Title   string `json:"title"`
	Current bool   `json:"current"`
	Loading bool   `json:"loading"`
	Width   int    `json:"width"` // of its page, in pixels
	Height  int    `json:"height"`
	Mobile  bool   `json:"mobile"` // it is shown as on a phone
}

// State tells how the browser is.
func (b *Browser) State() State {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := State{Open: true, Driver: b.driver, Waiting: b.waiting, Tabs: []TabState{}, Cursor: b.cursor, Viewers: len(b.viewers)}
	if strings.HasPrefix(b.driver, "agent:") && time.Since(b.drove) >= driveTime {
		s.Driver = ""
	}
	for _, t := range b.tabs {
		s.Tabs = append(s.Tabs, TabState{N: t.n, URL: t.url, Title: t.title, Current: t == b.current, Loading: t.loading,
			Width: t.width, Height: t.height, Mobile: t.mobile})
	}
	if b.current != nil {
		s.Dialog = b.current.dialog
	}
	return s
}
