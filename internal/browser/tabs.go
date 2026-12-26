package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"nexus/internal/browser/cdp"
	"nexus/internal/caller"
	"nexus/internal/db"

	"nexus/internal/video"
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

	opening sync.Mutex // one new tab at a time, or two would go over the limit
	keeping sync.Mutex // one look at a time at whether its watchers' pages are open

	mu        sync.Mutex // guards what follows, and the tabs
	tabs      []*Tab
	current   *Tab            // the last one used: where who comes begins
	at        map[string]*Tab // the tab each agent, and the person, works in
	last      int             // the number of the newest tab
	used      time.Time       // anyone's last action
	viewers   map[*Viewer]bool
	films     map[*Tab]*video.Maker // of the tabs that someone watches as video
	attaching map[string]bool       // the tabs that are being followed right now

	downloads  []*Download     // the last files its pages downloaded, the oldest first
	downloaded int             // the number of the newest
	progress   time.Time       // when its viewers were last told how a download goes
	framed     map[string]*Tab // the frames inside the pages, for what they download

	watchers []db.BrowserWatcher    // the scripts that watch its pages, the ones that are on
	told     map[string][]time.Time // when each of them last became events, to hold a runaway one
	closing  bool                   // it is being closed on purpose

	notifications bool        // its sites' notifications become events
	notifiedAt    float64     // Chrome's time of the last service worker's one that did
	noticed       []time.Time // when they last did, to hold a flood
}

// did counts what a person did in a tab: what they typed is never kept.
type did struct {
	clicks, keys int
	went         []string
}

// Tab is a tab of an open browser. Who drives, drives a tab: agents and
// people use a browser at once, each in a tab of theirs, with the same logins.
type Tab struct {
	acting  sync.Mutex // one thing is done to it at a time, whoever does it
	sizing  sync.Mutex // held while its page changes size and while its picture is taken
	tending sync.Mutex // held while Chrome is told whether to draw it

	driver    string    // who may act now: "", a person or agent:<slug>
	drove     time.Time // the driver's last action
	agent     string    // the last agent that worked in it, whose tab it is
	unwatched time.Time // when the person who drives it stopped watching it
	waiting   string    // the agent to tell when the person gives the tab back
	asked     string    // the request an agent made to a person here, that waits
	did       did       // what the person did since taking it
	cursor    *Cursor   // where an agent last clicked, to draw its pointer
	taps      int       // the clicks of people that ended
	field     bool      // the last one left the page waiting for text
	opener    *Tab      // the tab whose page opened this one
	awake     bool      // Chrome draws it even if it isn't the one in front
	casting   bool      // Chrome sends its picture, which keeps it drawn
	watching  bool      // someone gets that picture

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
	chooser chan int64 // told the file field the page opens, while a file is being put in it
	shot    []byte     // the last picture of its page, JPEG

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

// tab returns the tab with a number, or the last one used for 0.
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
	case "Page.frameAttached":
		var p struct {
			FrameID string `json:"frameId"`
		}
		json.Unmarshal(e.Params, &p)
		b.mu.Lock()
		if t := b.bySession(e.Session); t != nil {
			if b.framed == nil {
				b.framed = map[string]*Tab{}
			}
			b.framed[p.FrameID] = t
		}
		b.mu.Unlock()
	case "Page.frameDetached":
		var p struct {
			FrameID string `json:"frameId"`
			Reason  string `json:"reason"`
		}
		json.Unmarshal(e.Params, &p)
		if p.Reason != "swap" { // it goes on, in another process
			b.mu.Lock()
			delete(b.framed, p.FrameID)
			b.mu.Unlock()
		}
	case "Browser.downloadWillBegin":
		b.begun(e)
	case "Browser.downloadProgress":
		b.arrived(e)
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
	case "Page.fileChooserOpened":
		var p struct {
			Field int64 `json:"backendNodeId"`
		}
		json.Unmarshal(e.Params, &p)
		b.mu.Lock()
		if t := b.bySession(e.Session); t != nil && t.chooser != nil && p.Field != 0 {
			select {
			case t.chooser <- p.Field:
			default:
			}
		}
		b.mu.Unlock()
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
		width: Width, height: Height, opener: b.byTarget(info.OpenerID)}
	b.tabs = append(b.tabs, t)
	for _, d := range b.downloads { // from before Nexus came back
		if d.tab == nil && d.frame == t.target {
			d.tab = t
		}
	}
	// A tab that a page opened is where who was on that page goes on.
	if t.opener != nil && info.OpenerID != "" {
		b.hand(t.opener, t)
	}
	if b.current == nil {
		b.current = t
	}
	opener := t.opener
	b.mu.Unlock()
	if opener != nil {
		b.tend(ctx, opener, false)
		b.tend(ctx, t, false)
		b.remember(ctx)
		b.changed()
	}
	b.listen(ctx, t)
	b.keepApps(ctx, t)
	b.hearNotices(ctx, t)
	b.startWatchers(ctx, t, "")
}

// hand passes who is in a tab, and what goes on there, to another: the one a
// page opened, or back to it when that one closes. The caller holds b.mu.
func (b *Browser) hand(from, to *Tab) {
	if to.driver != "" || to.asked != "" {
		return // someone else's by now
	}
	for who, t := range b.at {
		if t == from {
			b.at[who] = to
		}
	}
	if from.agent != "" {
		to.agent = from.agent
	}
	to.driver, to.drove, to.waiting, to.asked, to.did, to.unwatched = from.driver, from.drove, from.waiting, from.asked, from.did, from.unwatched
	from.driver, from.waiting, from.asked, from.did, from.cursor = "", "", "", did{}, nil
	for v := range b.viewers {
		if v.tab == from {
			b.turn(v, to)
		}
	}
	if b.current == from {
		b.current = to
	}
}

// drop forgets a tab that is gone. The caller holds b.mu.
func (b *Browser) drop(t *Tab) {
	b.tabs = slices.DeleteFunc(b.tabs, func(other *Tab) bool { return other == t })
	if t.opener != nil && slices.Contains(b.tabs, t.opener) {
		b.hand(t, t.opener) // a sign-in's window closed: things go on where it came from
	}
	maps.DeleteFunc(b.at, func(_ string, at *Tab) bool { return at == t })
	maps.DeleteFunc(b.framed, func(_ string, at *Tab) bool { return at == t })
	for _, d := range b.downloads { // a tab opened only to download goes away by itself
		if d.tab == t {
			d.tab = t.opener
		}
	}
	if b.current == t {
		b.current = nil
		for _, other := range b.tabs { // the last one used, or else the newest
			if b.current == nil || !other.drove.Before(b.current.drove) {
				b.current = other
			}
		}
	}
	for v := range b.viewers {
		if v.tab == t {
			b.turn(v, b.current)
		}
	}
	for _, other := range b.tabs {
		go b.tend(context.Background(), other, false)
	}
}

// watched tells whether someone watches a tab. The caller holds b.mu.
func (b *Browser) watched(t *Tab) bool {
	for v := range b.viewers {
		if v.tab == t {
			return true
		}
	}
	return false
}

// attended tells whether the person who drives a tab watches it: another may
// go on watching when they leave. The caller holds b.mu.
func (b *Browser) attended(t *Tab) bool {
	for v := range b.viewers {
		if v.tab == t && v.who == t.driver {
			return true
		}
	}
	return false
}

// driven tells who drives a tab now, "" if nobody does: an agent that does
// nothing for a while doesn't any more. The caller holds b.mu.
func (t *Tab) driven() string {
	if !caller.IsPerson(t.driver) && time.Since(t.drove) >= driveTime {
		return ""
	}
	return t.driver
}

// cast is how the picture of a tab is asked for. The caller holds b.mu.
func (t *Tab) cast() map[string]any {
	return map[string]any{"format": "jpeg", "quality": 60, "maxWidth": t.width, "maxHeight": t.height, "everyNthFrame": 1}
}

// tend tells Chrome what a tab is for now. Chrome draws only the tab in front
// and lets the others rest. One that is told it has the focus, and whose
// picture is asked for, it draws and lets run as well: so are those someone
// drives or watches, any number at once. Without the picture, one that isn't
// in front stops after a while. When nobody watches, the pictures aren't
// acknowledged (frame), and Chrome makes two and no more. With again, the
// picture is sent anew: Chrome sends one only when the page paints, and who
// comes needs one now.
func (b *Browser) tend(ctx context.Context, t *Tab, again bool) {
	t.tending.Lock()
	defer t.tending.Unlock()
	b.mu.Lock()
	watched := b.watched(t)
	use := watched || t.driven() != ""
	again = again || watched && !t.watching
	t.watching = watched
	casting, awake, stuck := t.casting, t.awake, t.dialog != nil || t.crashed
	params := t.cast()
	b.mu.Unlock()
	if use != awake && !stuck && b.call(ctx, t.session, "Emulation.setFocusEmulationEnabled", map[string]bool{"enabled": use}, nil) == nil {
		awake = use
	}
	if casting && (again || !use) {
		b.call(ctx, t.session, "Page.stopScreencast", nil, nil)
	}
	if use && (again || !casting) {
		b.call(ctx, t.session, "Page.startScreencast", params, nil)
	}
	b.mu.Lock()
	t.awake, t.casting = awake, use
	b.mu.Unlock()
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

// front makes a tab the one in front in Chrome, which is how Nexus finds the
// last one used after it restarts.
func (b *Browser) front(ctx context.Context, t *Tab) {
	b.call(ctx, "", "Target.activateTarget", map[string]string{"targetId": t.target}, nil)
}

// another opens a tab with no page, if there may be one more.
func (b *Browser) another(ctx context.Context) (*Tab, error) {
	b.opening.Lock()
	defer b.opening.Unlock()
	b.mu.Lock()
	n := len(b.tabs)
	b.mu.Unlock()
	if n >= MaxTabs {
		return nil, Mistake(fmt.Sprintf("this browser has %d tabs, the most it may have. Close one that isn't needed with browser_close and its tab. They are: %s", MaxTabs, b.list(nil, "")))
	}
	if err := b.m.room(ctx); err != nil {
		return nil, err
	}
	return b.newTab(ctx, "about:blank")
}

// list is the tabs in a line, each with its number, its title and who is in
// it, for who reads it. The one of at has a mark.
func (b *Browser) list(at *Tab, reader string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var tabs []string
	for _, t := range b.tabs {
		mark := ""
		if t == at {
			mark = "*"
		}
		s := fmt.Sprintf("%d%s %s", t.n, mark, short(oneLine(t.title), 40))
		if t.title == "" {
			s += "(no page)"
		}
		if in := t.inside(reader); in != "" && t != at {
			s += " (" + in + ")"
		}
		tabs = append(tabs, s)
	}
	return strings.Join(tabs, " | ")
}

// inside says who is in a tab, for who reads it. The caller holds b.mu.
func (t *Tab) inside(reader string) string {
	switch who := t.driven(); {
	case caller.IsPerson(who):
		return caller.Named(who) + " is using it"
	case who != "" && who != reader:
		return "agent " + strings.TrimPrefix(who, "agent:") + " is using it"
	case t.asked != "" && "agent:"+t.waiting != reader:
		return "agent " + t.waiting + " waits for the owner in it"
	case "agent:"+t.agent == reader:
		return "yours"
	case t.agent != "":
		return "agent " + t.agent + " used it last"
	}
	return ""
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
		b.front(ctx, first)
	}
}

// mine is the tab who works in. An agent that has none yet gets the last one
// used, if it is nobody's; else, to open a page, one with no page, or a new
// one. So agents don't take each other's pages.
func (b *Browser) mine(ctx context.Context, who string, opening bool) (*Tab, error) {
	b.mu.Lock()
	slug, isAgent := strings.CutPrefix(who, "agent:")
	t := b.at[who]
	if t == nil && !isAgent {
		t = b.current
	}
	free := func(t *Tab) bool { return t.driven() == "" && t.asked == "" && (t.agent == "" || t.agent == slug) }
	if t == nil { // the last of its own
		for _, other := range b.tabs {
			if other.agent == slug && free(other) && (t == nil || other.drove.After(t.drove)) {
				t = other
			}
		}
	}
	if t == nil && b.current != nil && free(b.current) {
		t = b.current
	}
	if t == nil && opening {
		for _, other := range b.tabs {
			if (other.url == "about:blank" || strings.HasPrefix(other.url, "chrome://newtab")) && free(other) {
				t = other
			}
		}
	}
	none := len(b.tabs) == 0
	b.mu.Unlock()
	if t != nil {
		return t, nil
	}
	if !opening && !none {
		return nil, Mistake("you have no tab in this browser. Open a page with browser_open, which gives you one, or go to one with browser_read and its tab, if nobody is using it. They are: " + b.list(nil, who))
	}
	return b.another(ctx)
}

// drive makes who the driver of a tab, if it may be: a person always may, at
// once, and an agent may when nobody else is driving it. The tab is then
// where who works.
func (b *Browser) drive(ctx context.Context, t *Tab, who string) error {
	b.mu.Lock()
	now := time.Now()
	was := t.driver
	slug, isAgent := strings.CutPrefix(who, "agent:")
	var err error
	switch is := t.driven(); {
	case !isAgent:
		if agent, ok := strings.CutPrefix(t.driver, "agent:"); ok {
			t.waiting = agent
		}
		if !caller.IsPerson(t.driver) { // what two people did one after the other is told together
			t.did = did{}
		}
	case caller.IsPerson(is) && (b.attended(t) || now.Sub(t.drove) < driveTime):
		if t.asked == "" {
			t.waiting = slug
		}
		err = Mistake(fmt.Sprintf("%s is using tab %d now. Don't try again: you get an event browser.%s.returned when they give it back. End your turn, or go on with something else in another tab, with browser_open and new_tab.", caller.Named(is), t.n, b.slug))
	case is != "" && !caller.IsPerson(is) && is != who:
		err = Mistake(fmt.Sprintf("agent %q is using tab %d since %s. Work in a tab of your own: browser_open with new_tab opens one.", strings.TrimPrefix(is, "agent:"), t.n, t.drove.Format("15:04")))
	case t.asked != "" && t.waiting != slug:
		err = Mistake(fmt.Sprintf("agent %q asked the owner for something in tab %d, and it waits for them. Work in a tab of your own: browser_open with new_tab opens one.", t.waiting, t.n))
	}
	if err != nil {
		b.mu.Unlock()
		return err
	}
	old := b.at[who]
	t.driver, t.drove, b.used = who, now, now
	moved := isAgent && old != t
	if isAgent {
		t.agent = slug
		for other, at := range b.at {
			if at == t && other != who && !caller.IsPerson(other) {
				delete(b.at, other)
			}
		}
		// It drives one tab at a time, and who watches it work goes along.
		if moved && old != nil && !caller.IsPerson(old.driver) {
			if old.driver == who {
				old.driver = ""
			}
			for v := range b.viewers {
				if v.tab == old {
					b.turn(v, t)
				}
			}
		}
	}
	b.at[who], b.current = t, t
	awake := t.awake
	b.mu.Unlock()
	if !awake || moved {
		b.tend(ctx, t, false)
	}
	if moved && old != nil {
		b.tend(ctx, old, false)
	}
	if moved {
		b.remember(ctx)
	}
	if was != who || moved {
		b.front(ctx, t)
		if !isAgent && was != who {
			b.m.record(b.slug, who, "take", "", "")
		}
		b.changed()
		b.m.changed(b.slug)
	}
	return nil
}

// owner is whose a tab is, as it is kept.
type owner struct {
	Target string `json:"target"`
	Agent  string `json:"agent"`
}

// remember keeps whose each tab is, the last one used last, for after a
// restart of Nexus.
func (b *Browser) remember(ctx context.Context) {
	b.mu.Lock()
	tabs := slices.Clone(b.tabs)
	slices.SortStableFunc(tabs, func(x, y *Tab) int { return x.drove.Compare(y.drove) })
	owners := []owner{}
	for _, t := range tabs {
		if t.agent != "" {
			owners = append(owners, owner{t.target, t.agent})
		}
	}
	b.mu.Unlock()
	raw, _ := json.Marshal(owners)
	if err := b.m.q.SetBrowserOwners(ctx, db.SetBrowserOwnersParams{Slug: b.slug, Owners: raw}); err != nil && ctx.Err() == nil {
		log.Printf("browser %s: keeping whose its tabs are: %v", b.slug, err)
	}
}

// remembered gives each tab back to whose it was. The caller holds b.mu.
func (b *Browser) remembered(raw json.RawMessage) {
	var owners []owner
	json.Unmarshal(raw, &owners)
	for i, o := range owners {
		if t := b.byTarget(o.Target); t != nil {
			t.agent, t.drove = o.Agent, time.Unix(int64(i+1), 0) // long ago, in their order
			b.at["agent:"+o.Agent] = t
		}
	}
}

// Take makes who, a person, the driver of a tab; 0 is the last one used.
func (b *Browser) Take(ctx context.Context, who string, n int) error {
	t := b.tab(n)
	if t == nil {
		return Mistake(fmt.Sprintf("there is no tab %d", n))
	}
	return b.drive(ctx, t, who)
}

// Give ends the driving of a tab by who, a person, and tells the agent that asked
// for it, or that was driving it, how it is. 0 is every tab they drive.
func (b *Browser) Give(ctx context.Context, who string, n int, note string) {
	b.mu.Lock()
	var tabs []*Tab
	for _, t := range b.tabs {
		if t.driver == who && (n == 0 || t.n == n) {
			tabs = append(tabs, t)
		}
	}
	b.mu.Unlock()
	for _, t := range tabs {
		b.give(ctx, t, note)
	}
}

func (b *Browser) give(ctx context.Context, t *Tab, note string) {
	b.mu.Lock()
	who := t.driver
	if !caller.IsPerson(who) {
		b.mu.Unlock()
		return
	}
	if asked := t.asked; asked != "" {
		b.mu.Unlock()
		if _, err := b.m.Answer(ctx, who, asked, true, note); err == nil { // what was asked is done
			return
		}
		b.mu.Lock() // it was closed already
	}
	agent, what := t.waiting, t.did
	t.driver, t.waiting, t.asked, t.did = "", "", "", did{}
	b.mu.Unlock()
	b.m.record(b.slug, who, "give", "", note)
	if agent != "" {
		b.m.tell(agent, b.slug, "returned", nil, handover(b.slug, t.n, who, note, what))
	}
	b.tend(ctx, t, false)
	b.changed()
	b.m.changed(b.slug)
}

// handover is what an agent is told when who, a person, is done in a tab:
// what they did, in kinds and counts. An event is kept and people see it, so
// the page isn't in it: it may show what they typed, in a field or after it.
func handover(slug string, tab int, who, note string, what did) map[string]any {
	out := map[string]any{"browser": slug, "tab": tab,
		"what": caller.Named(who) + " is done in the tab. That doesn't prove that what you needed happened: read the page with browser_read before going on."}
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
	return out
}

// doing says in a few words how a browser is, for a list.
func (b *Browser) doing() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var in []string
	for _, t := range b.tabs {
		if who := t.driven(); who != "" {
			in = append(in, caller.Named(who))
		}
	}
	if in != nil {
		return "used now by " + strings.Join(in, ", ")
	}
	return fmt.Sprintf("idle for %d minutes", int(time.Since(b.used).Minutes()))
}

// busy tells who else is in a browser, so that who doesn't close it under
// them; "" if nobody is.
func (b *Browser) busy(who string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, t := range b.tabs {
		if t.driven() != who || t.asked != "" {
			if in := t.inside(who); in != "" && (t.driven() != "" || t.asked != "") {
				return fmt.Sprintf("tab %d: %s", t.n, in)
			}
		}
	}
	return ""
}

// tick is the browser's turn of the clock: a person who left a tab without
// giving it back gives it back, and so does one who watches but does nothing,
// unless an agent asked them for help; an agent that stopped lets its tab
// rest; and a browser nobody uses closes.
func (b *Browser) tick(ctx context.Context) {
	b.mu.Lock()
	now := time.Now()
	var left, rest []*Tab
	asked := false
	for _, t := range b.tabs {
		asked = asked || t.asked != ""
		if caller.IsPerson(t.driver) {
			// Asked for help, the person may be finding a code.
			if l, idle := gone(b.attended(t), now, t.unwatched, t.drove); l && !(idle && t.asked != "") {
				left = append(left, t)
			}
		} else if t.driver != "" && t.driven() == "" {
			t.driver = ""
			rest = append(rest, t)
		}
	}
	idle := !b.keep && unused(len(b.viewers) > 0, now.Sub(b.used), b.idle)
	b.mu.Unlock()
	for _, t := range left {
		b.give(ctx, t, "")
	}
	for _, t := range rest {
		b.tend(ctx, t, false)
	}
	if rest != nil {
		b.changed()
		b.m.changed(b.slug)
	}
	b.keepWatched(ctx)
	if !idle || asked { // someone was asked to come: it waits for them
		return
	}
	if waits, err := b.m.q.OpenBrowserRequests(ctx, b.slug); err != nil || len(waits) > 0 {
		return
	}
	b.m.Close(ctx, b.slug, "nexus")
}

// gone says whether a person who drives a tab let it go: they stopped
// watching it a while ago (left), or watch it and did nothing in it for
// driveTime (idle).
func gone(watched bool, now, unwatched, drove time.Time) (left, idle bool) {
	if !watched {
		return now.Sub(unwatched) > leaveTime && now.Sub(drove) > leaveTime, false
	}
	idle = now.Sub(drove) > driveTime
	return idle, idle
}

// unused says whether a browser nobody used for that long closes: after its
// own idle time, and while someone watches it, not before watchTime.
func unused(watched bool, since, idle time.Duration) bool {
	if watched {
		idle = max(idle, watchTime)
	}
	return since > idle
}

// State is how a browser is now, for the web app.
type State struct {
	Open    bool       `json:"open"`
	Tabs    []TabState `json:"tabs"`
	Viewers int        `json:"viewers"`
	// The last files its pages downloaded, the newest first.
	Downloads []Download `json:"downloads"`
}

// TabState is a tab, for the web app.
type TabState struct {
	N       int     `json:"n"`
	URL     string  `json:"url"`
	Title   string  `json:"title"`
	Current bool    `json:"current"` // the one that is watched, or the last one used
	Loading bool    `json:"loading"`
	Width   int     `json:"width"` // of its page, in pixels
	Height  int     `json:"height"`
	Mobile  bool    `json:"mobile"` // it is shown as on a phone
	Driver  string  `json:"driver"` // who uses it now: "", user:<handle> or agent:<slug>
	Agent   string  `json:"agent"`  // whose tab it is: the last agent that worked in it
	Waiting string  `json:"waiting,omitempty"`
	Request string  `json:"request,omitempty"` // the id of what an agent asked a person to do in it
	Dialog  *Dialog `json:"dialog,omitempty"`
	Cursor  *Cursor `json:"cursor,omitempty"`
	Taps    int     `json:"taps"`  // the clicks of people that ended in it
	Field   bool    `json:"field"` // the last one left the page waiting for text, as in a field
}

// State tells how the browser is.
func (b *Browser) State() State {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.state(b.current)
}

// state is how the browser is for who watches a tab. The caller holds b.mu.
func (b *Browser) state(at *Tab) State {
	s := State{Open: true, Tabs: []TabState{}, Viewers: len(b.viewers), Downloads: []Download{}}
	for _, d := range slices.Backward(b.downloads) {
		one := *d
		if slices.Contains(b.tabs, d.tab) {
			one.Tab = d.tab.n
		}
		s.Downloads = append(s.Downloads, one)
	}
	for _, t := range b.tabs {
		s.Tabs = append(s.Tabs, TabState{N: t.n, URL: t.url, Title: t.title, Current: t == at, Loading: t.loading,
			Width: t.width, Height: t.height, Mobile: t.mobile, Driver: t.driven(), Agent: t.agent, Waiting: t.waiting,
			Request: t.asked, Dialog: t.dialog, Cursor: t.cursor, Taps: t.taps, Field: t.field})
	}
	return s
}
