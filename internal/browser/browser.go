// Package browser is how agents and people use the browsers: real Chromes
// that the browsers' host keeps, each with its saved logins. An agent drives
// one with tools that work on the page as text; a person watches it live and
// takes the mouse and the keyboard at any moment, to log in or to solve what
// an agent can't. Both come through the same Act.
package browser

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nexus/internal/browser/cdp"
	"nexus/internal/caller"
	"nexus/internal/db"
	"nexus/internal/video"
)

// The limits, which the Navegadores page states.
const (
	MaxTabs = 8 // tabs in a browser
	Width   = 1280
	Height  = 800

	pageChars  = 6000  // of a page, after an action
	readChars  = 20000 // of a page, when it is read
	loadTime   = 30 * time.Second
	settleTime = 10 * time.Second
	callTime   = 20 * time.Second
	// driveTime is how long a driver that does nothing still drives.
	driveTime = 2 * time.Minute
	// leaveTime is how long after a person stops watching a tab they
	// drive it is theirs still, as for a page loaded again.
	leaveTime = 15 * time.Second
	// watchTime is how long, at least, a browser that is watched stays open
	// with nobody using it: a window left open isn't use.
	watchTime = time.Hour
	// User is a person at the web page, as a driver and as an actor, when it
	// isn't known which: user:<handle> is one that is.
	User = caller.User
)

// Mistake is what went wrong for whoever asked, said so that a model knows
// what to do next.
type Mistake string

func (m Mistake) Error() string { return string(m) }

// ErrDown is the browsers' host not answering.
var ErrDown = Mistake("the browsers aren't running now. Tell the owner; don't try again in this turn")

// Manager knows the browsers that are open and talks to their host.
type Manager struct {
	url    string
	token  string
	pool   *pgxpool.Pool
	q      *db.Queries
	client *http.Client
	local  bool // tests: pages of the local network open too
	// Notify tells a person something about an agent, as the runner does:
	// the sentence comes in English and in Portuguese, and is told in Nexus's
	// language.
	Notify func(ctx context.Context, agent, kind, en, pt string)

	starting sync.Mutex // one browser starts at a time
	mu       sync.Mutex
	open     map[string]*Browser

	glancing sync.Mutex // guards glance
	glance   glance
}

// New returns the manager of the browsers of the host at url, or nil if
// there is none: browsers are optional.
func New(pool *pgxpool.Pool, url, token string) *Manager {
	if url == "" {
		return nil
	}
	return &Manager{url: strings.TrimRight(url, "/"), token: token, pool: pool, q: db.New(pool),
		client: &http.Client{}, open: map[string]*Browser{}}
}

// AllowLocal is for tests: pages that are in the address itself (data:) and
// pages of the local network open too.
func (m *Manager) AllowLocal() { m.local = true }

// host calls the browsers' host.
func (m *Manager) host(ctx context.Context, method, path string, into any) error {
	return m.send(ctx, method, path, nil, 0, into)
}

// send calls the browsers' host with a body of size bytes. It has 30 seconds
// to answer, and one more for each megabyte it is sent.
func (m *Manager) send(ctx context.Context, method, path string, body io.Reader, size int64, into any) error {
	within, cancel := context.WithTimeout(ctx, 30*time.Second+time.Duration(size>>20)*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(within, method, m.url+path, body)
	if err != nil {
		return err
	}
	req.ContentLength = size
	req.Header.Set("Authorization", "Bearer "+m.token)
	resp, err := m.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		log.Printf("browsers: %v", err)
		return ErrDown
	}
	defer resp.Body.Close()
	answer, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		var e struct{ Error string }
		json.Unmarshal(answer, &e)
		if resp.StatusCode == http.StatusInsufficientStorage {
			return Mistake(e.Error)
		}
		return fmt.Errorf("the browsers' host answered %d: %s", resp.StatusCode, e.Error)
	}
	if into != nil {
		return json.Unmarshal(answer, into)
	}
	return nil
}

// Health is how the browsers' host is.
type Health struct {
	Chrome      string `json:"chrome"`
	Sandbox     bool   `json:"sandbox"`
	Memory      int64  `json:"memory"`
	MemoryLimit int64  `json:"memory_limit"`
	DiskFree    int64  `json:"disk_free"`
}

// Health asks the host how it is.
func (m *Manager) Health(ctx context.Context) (Health, error) {
	var h Health
	return h, m.host(ctx, http.MethodGet, "/v1/health", &h)
}

// Stored is what the host has of a browser.
type Stored struct {
	Slug    string `json:"slug"`
	Running bool   `json:"running"`
	Memory  int64  `json:"memory"`
	Disk    int64  `json:"disk"`
}

// Stored lists what the host has, by browser.
func (m *Manager) Stored(ctx context.Context) (map[string]Stored, error) {
	var list []Stored
	if err := m.host(ctx, http.MethodGet, "/v1/browsers", &list); err != nil {
		return nil, err
	}
	out := make(map[string]Stored, len(list))
	for _, s := range list {
		out[s.Slug] = s
	}
	return out, nil
}

// glance is what Glance last saw.
type glance struct {
	at     time.Time
	health Health
	stored map[string]Stored
	err    error
}

// glanceTime is how old what Glance tells may be.
const glanceTime = 5 * time.Second

// Glance is how the host is and what it has of each browser, as it was a few
// seconds ago at most. The host measures the disk of every browser for it,
// which takes long, and each window that is open asks for it.
func (m *Manager) Glance(ctx context.Context) (Health, map[string]Stored, error) {
	m.glancing.Lock()
	defer m.glancing.Unlock()
	if time.Since(m.glance.at) >= glanceTime {
		// Not for this caller only: it goes on if they leave.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		var g glance
		if g.health, g.err = m.Health(ctx); g.err == nil {
			g.stored, _ = m.Stored(ctx)
		}
		g.at = time.Now()
		m.glance = g
	}
	return m.glance.health, m.glance.stored, m.glance.err
}

// Get returns a browser that is open, or nil.
func (m *Manager) Get(slug string) *Browser {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.open[slug]
}

// Open returns a browser, starting it if it is closed.
func (m *Manager) Open(ctx context.Context, slug, who string) (*Browser, error) {
	if b := m.Get(slug); b != nil {
		return b, nil
	}
	m.starting.Lock()
	defer m.starting.Unlock()
	if b := m.Get(slug); b != nil {
		return b, nil
	}
	row, err := m.q.GetBrowser(ctx, slug)
	if err != nil {
		return nil, err
	}
	if err := m.room(ctx); err != nil {
		return nil, err
	}
	start := "/v1/browsers/" + slug + "/start"
	if row.Notifications {
		start += "?notifications=1"
	}
	if err := m.host(ctx, http.MethodPost, start, nil); err != nil {
		return nil, err
	}
	b, err := m.connect(ctx, row)
	if err != nil {
		return nil, err
	}
	b.restore(ctx, row.Tabs)
	m.record(slug, who, "start", "", "")
	m.changed(slug)
	return b, nil
}

// fullAt is the part of the host's memory in use from which no other browser
// opens: at the end of it, all that are open would fall together.
const fullAt = 0.9

// room tells why no other browser may open now, if so. How many are open
// doesn't matter, only the memory they take.
func (m *Manager) room(ctx context.Context) error {
	h, err := m.Health(ctx)
	if err != nil {
		return err
	}
	if h.MemoryLimit <= 0 || float64(h.Memory) < fullAt*float64(h.MemoryLimit) {
		return nil
	}
	stored, err := m.Stored(ctx)
	if err != nil {
		return err
	}
	m.mu.Lock()
	open := slices.Collect(maps.Values(m.open))
	m.mu.Unlock()
	slices.SortFunc(open, func(a, b *Browser) int { return cmp.Compare(stored[b.slug].Memory, stored[a.slug].Memory) })
	var takes []string
	for _, b := range open {
		takes = append(takes, fmt.Sprintf("%s (%d MB, %s)", b.slug, stored[b.slug].Memory>>20, b.doing()))
	}
	return Mistake(fmt.Sprintf("the browsers' memory is full: %d of %d MB. Another would bring them all down. Close one that isn't needed with browser_close: %s",
		h.Memory>>20, h.MemoryLimit>>20, strings.Join(takes, ", ")))
}

// connect starts the conversation with a browser that is running, and
// learns its tabs.
func (m *Manager) connect(ctx context.Context, row db.Browser) (*Browser, error) {
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(m.url, "http")+"/v1/browsers/"+row.Slug+"/cdp",
		&websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + m.token}}})
	if err != nil {
		log.Printf("browser %s: %v", row.Slug, err)
		return nil, ErrDown
	}
	b := &Browser{m: m, slug: row.Slug, name: row.Name, idle: time.Duration(row.IdleMinutes) * time.Minute, keep: row.KeepOpen,
		used: time.Now(), viewers: map[*Viewer]bool{}, films: map[*Tab]*video.Maker{}, at: map[string]*Tab{}, notifications: row.Notifications, notifiedAt: row.NotifiedAt}
	if err := b.loadWatchers(ctx); err != nil {
		ws.CloseNow()
		return nil, err
	}
	b.conn = cdp.New(cdp.NewSocket(ws), 1, b.on)
	var version struct {
		UserAgent string `json:"userAgent"`
	}
	if b.call(ctx, "", "Browser.getVersion", nil, &version) == nil {
		b.ua = version.UserAgent
	}
	if err := b.call(ctx, "", "Target.setDiscoverTargets", map[string]bool{"discover": true}, nil); err != nil {
		b.conn.Close()
		return nil, err
	}
	// Chrome tells of its tabs as they come, but of the ones it already has
	// only the first time it is asked, and after a restart of Nexus this
	// isn't the first: ask for them.
	var have struct {
		TargetInfos []targetInfo `json:"targetInfos"`
	}
	if err := b.call(ctx, "", "Target.getTargets", nil, &have); err != nil {
		b.conn.Close()
		return nil, err
	}
	for _, info := range slices.Backward(have.TargetInfos) { // the newest comes first
		if info.Type == "page" {
			b.attach(info)
		}
	}
	// The tab in front is where things go on.
	b.mu.Lock()
	tabs := slices.Clone(b.tabs)
	b.mu.Unlock()
	for _, t := range tabs {
		var seen struct {
			Result struct {
				Value string `json:"value"`
			} `json:"result"`
		}
		if b.call(ctx, t.session, "Runtime.evaluate", map[string]any{"expression": "document.visibilityState", "returnByValue": true}, &seen) == nil && seen.Result.Value == "visible" {
			b.mu.Lock()
			b.current = t
			b.mu.Unlock()
			break
		}
	}
	// A browser always has a tab.
	for range 40 {
		if b.tab(0) != nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if b.tab(0) == nil {
		if _, err := b.newTab(ctx, "about:blank"); err != nil {
			b.conn.Close()
			return nil, err
		}
	}
	// What agents asked of people waits in its tabs still.
	waits, err := m.q.OpenBrowserRequests(ctx, row.Slug)
	if err != nil {
		b.conn.Close()
		return nil, err
	}
	b.mu.Lock()
	b.remembered(row.Owners)
	for _, r := range waits {
		if t := b.byTarget(r.Target); t != nil {
			t.asked, t.waiting, t.agent, b.at["agent:"+r.AgentSlug] = r.ID, r.AgentSlug, r.AgentSlug, t
		}
	}
	b.mu.Unlock()
	m.mu.Lock()
	m.open[row.Slug] = b
	m.mu.Unlock()
	go func() {
		<-b.conn.Done()
		m.gone(b)
	}()
	return b, nil
}

// gone is for a browser whose conversation ended: it was closed, or Chrome
// or its host stopped.
func (m *Manager) gone(b *Browser) {
	m.mu.Lock()
	if m.open[b.slug] == b {
		delete(m.open, b.slug)
	}
	m.mu.Unlock()
	b.mu.Lock()
	meant := b.closing
	var agents []string
	for _, t := range b.tabs {
		if agent, ok := strings.CutPrefix(t.driven(), "agent:"); ok {
			agents = append(agents, agent)
		}
	}
	for v := range b.viewers {
		v.end()
	}
	for _, maker := range b.films {
		maker.Close()
	}
	clear(b.films)
	b.mu.Unlock()
	if !meant {
		log.Printf("browser %s: it stopped by itself", b.slug)
		m.record(b.slug, "nexus", "crash", "", "")
		for _, agent := range agents {
			m.tell(agent, b.slug, "crashed", nil, map[string]any{"browser": b.slug,
				"what": "The browser stopped by itself, while you were using it. Its logins are kept. Open it again with browser_open, and read the page before going on."})
		}
	}
	m.changed(b.slug)
}

// Close closes a browser. Its logins are kept, and so are the addresses of
// its tabs, to open them again.
func (m *Manager) Close(ctx context.Context, slug, who string) error {
	b := m.Get(slug)
	if b == nil {
		return nil
	}
	b.mu.Lock()
	b.closing = true
	urls := []string{}
	for _, t := range b.tabs {
		if strings.HasPrefix(t.url, "http") {
			urls = append(urls, t.url)
		}
	}
	b.mu.Unlock()
	if raw, err := json.Marshal(urls); err == nil {
		if err := m.q.SetBrowserTabs(ctx, db.SetBrowserTabsParams{Slug: slug, Tabs: raw}); err != nil {
			log.Printf("browser %s: saving its tabs: %v", slug, err)
		}
	}
	err := m.host(ctx, http.MethodPost, "/v1/browsers/"+slug+"/stop", nil)
	b.conn.Close()
	m.record(slug, who, "stop", "", "")
	return err
}

// Copy gives the browser to, already created and never opened, what the
// browser from saved: its logins above all, and the tabs it had. If from is
// open, it closes for the copy, so that Chrome writes everything, and opens
// again. Nothing opens either of them meanwhile.
func (m *Manager) Copy(ctx context.Context, from, to, who string) error {
	m.starting.Lock()
	open := m.Get(from) != nil
	err := m.copy(ctx, from, to, who, open)
	m.starting.Unlock()
	if open {
		if _, again := m.Open(ctx, from, who); again != nil {
			log.Printf("browser %s: opening it again after the copy: %v", from, again)
		}
	}
	if err == nil {
		m.record(to, who, "copy", "", "of "+from)
		m.changed(to)
	}
	return err
}

// copy copies a browser in the host. The caller holds m.starting.
func (m *Manager) copy(ctx context.Context, from, to, who string, open bool) error {
	if m.Get(to) != nil {
		return Mistake("the browser " + to + " is open: a copy goes only into a new one")
	}
	if open {
		if err := m.Close(ctx, from, who); err != nil {
			return err
		}
	}
	for range 100 { // Chrome and Nexus take a moment to let it go
		stored, err := m.Stored(ctx)
		if err != nil {
			return err
		}
		if !stored[from].Running && m.Get(from) == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err := m.host(ctx, http.MethodPost, "/v1/browsers/"+from+"/copy?to="+to, nil); err != nil {
		return err
	}
	row, err := m.q.GetBrowser(ctx, from)
	if err != nil {
		return err
	}
	return m.q.SetBrowserTabs(ctx, db.SetBrowserTabsParams{Slug: to, Tabs: row.Tabs})
}

// Forget deletes what a browser saved, its logins above all.
func (m *Manager) Forget(ctx context.Context, slug, who string) error {
	if b := m.Get(slug); b != nil {
		b.mu.Lock()
		b.closing = true
		b.mu.Unlock()
		defer b.conn.Close()
	}
	if err := m.host(ctx, http.MethodDelete, "/v1/browsers/"+slug, nil); err != nil {
		return err
	}
	m.q.SetBrowserTabs(ctx, db.SetBrowserTabsParams{Slug: slug, Tabs: json.RawMessage("[]")})
	m.record(slug, who, "forget", "", "")
	return nil
}

// Run keeps the browsers until ctx ends: it finds the ones that were left
// open, closes the ones nobody uses, and closes the requests nobody answered.
func (m *Manager) Run(ctx context.Context) error {
	m.reconnect(ctx)
	m.keepOpen(ctx)
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for n := 0; ; n++ {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
		m.mu.Lock()
		open := make([]*Browser, 0, len(m.open))
		for _, b := range m.open {
			open = append(open, b)
		}
		m.mu.Unlock()
		for _, b := range open {
			b.tick(ctx)
		}
		m.keepOpen(ctx)
		expired, err := m.q.ExpireBrowserRequests(ctx)
		if err != nil && ctx.Err() == nil {
			log.Printf("browsers: %v", err)
		}
		for _, r := range expired {
			m.tell(r.AgentSlug, r.BrowserSlug, "unanswered", r.ParentIds, map[string]any{"browser": r.BrowserSlug, "asked": r.Reason,
				"what": "Nobody answered your request in 24 hours, and it is closed. Ask again with browser_ask if it still matters."})
			if b := m.Get(r.BrowserSlug); b != nil {
				b.settled(r.ID)
			}
			m.changed(r.BrowserSlug)
		}
		if n%4 == 0 {
			m.sample(ctx)
		}
		if n%120 == 0 {
			if err := m.q.DeleteOldBrowserActions(ctx); err != nil && ctx.Err() == nil {
				log.Printf("browsers: %v", err)
			}
			if err := m.q.DeleteOldBrowserMemory(ctx); err != nil && ctx.Err() == nil {
				log.Printf("browsers: %v", err)
			}
		}
	}
}

// sample keeps how much memory each open browser and the whole container use
// now, every two minutes, for the chart of the page: a browser that grows
// with nobody using it shows there.
func (m *Manager) sample(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	health, err := m.Health(ctx)
	if err != nil {
		return
	}
	stored, err := m.Stored(ctx)
	if err != nil {
		return
	}
	at := time.Now().Truncate(time.Second)
	add := func(slug string, memory int64) {
		err := m.q.AddBrowserMemory(ctx, db.AddBrowserMemoryParams{At: at, Slug: slug, Memory: memory})
		if err != nil && ctx.Err() == nil {
			log.Printf("browsers: memory: %v", err)
		}
	}
	add("", health.Memory)
	for slug, s := range stored {
		if s.Running {
			add(slug, s.Memory)
		}
	}
}

// keepOpen opens the browsers that stay open and aren't: after a restart of
// their host, a crash, or someone closing one.
func (m *Manager) keepOpen(ctx context.Context) {
	kept, err := m.q.KeptOpenBrowsers(ctx)
	if err != nil {
		return
	}
	for _, row := range kept {
		if m.Get(row.Slug) != nil {
			continue
		}
		if _, err := m.Open(ctx, row.Slug, "nexus"); err != nil && ctx.Err() == nil {
			log.Printf("browser %s: it stays open, and didn't open: %v", row.Slug, err)
		}
	}
}

// reconnect finds the browsers that a restart of Nexus left running.
func (m *Manager) reconnect(ctx context.Context) {
	stored, err := m.Stored(ctx)
	if err != nil {
		log.Printf("browsers: the host doesn't answer yet: %v", err)
		return
	}
	for slug, s := range stored {
		if !s.Running {
			continue
		}
		row, err := m.q.GetBrowser(ctx, slug)
		if errors.Is(err, pgx.ErrNoRows) {
			m.host(ctx, http.MethodPost, "/v1/browsers/"+slug+"/stop", nil) // nobody's
			continue
		}
		if err == nil {
			_, err = m.connect(ctx, row)
		}
		if err != nil {
			log.Printf("browser %s: %v", slug, err)
		}
	}
}

// record keeps what was done in a browser. Never what a person typed.
func (m *Manager) record(slug, actor, kind, url, detail string) {
	err := m.q.AddBrowserAction(context.Background(), db.AddBrowserActionParams{Browser: slug, Actor: actor, Kind: kind, Url: short(url, 300), Detail: short(detail, 300)})
	if err != nil {
		log.Printf("browser %s: recording %s: %v", slug, kind, err)
	}
}

// changed tells the web app that a browser changed.
func (m *Manager) changed(slug string) {
	if _, err := m.pool.Exec(context.Background(), "SELECT pg_notify('browsers', $1)", slug); err != nil {
		log.Printf("browser %s: %v", slug, err)
	}
}

// tell creates an event about a browser for an agent.
func (m *Manager) tell(agent, slug, what string, parents []string, context_ map[string]any) {
	raw, _ := json.Marshal(context_)
	_, err := m.q.CreateEvent(context.Background(), db.CreateEventParams{
		EventType: "browser." + slug + "." + what, Context: string(raw), Agents: []string{agent}, Source: "browser:" + slug, ParentIds: parents,
	})
	if err != nil {
		log.Printf("browser %s: telling %s that it %s: %v", slug, agent, what, err)
	}
}
