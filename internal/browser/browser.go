// Package browser is how agents and people use the browsers: real Chromes
// that the browsers' host keeps, each with its saved logins. An agent drives
// one with tools that work on the page as text; a person watches it live and
// takes the mouse and the keyboard at any moment, to log in or to solve what
// an agent can't. Both come through the same Act.
package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nexus/internal/browser/cdp"
	"nexus/internal/db"
)

// The limits, which the Navegadores page states.
const (
	MaxOpen = 3 // browsers open at once
	MaxTabs = 4 // tabs in a browser
	Width   = 1280
	Height  = 800

	pageChars  = 6000  // of a page, after an action
	readChars  = 20000 // of a page, when it is read
	loadTime   = 30 * time.Second
	settleTime = 10 * time.Second
	callTime   = 20 * time.Second
	// driveTime is how long a driver that does nothing still drives.
	driveTime = 2 * time.Minute
	// User is the person at the web page, as a driver and as an actor.
	User = "user"
)

// Mistake is what went wrong for whoever asked, said so that a model knows
// what to do next.
type Mistake string

func (m Mistake) Error() string { return string(m) }

// slugPattern is what a browser's slug may be, as the database checks.
var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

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
}

// New returns the manager of the browsers of the host at url, or nil if
// there is none: browsers are optional.
func New(pool *pgxpool.Pool, url, token string) *Manager {
	if url == "" {
		return nil
	}
	return &Manager{url: strings.TrimRight(url, "/"), token: token, pool: pool, q: db.New(pool),
		client: &http.Client{Timeout: 30 * time.Second}, open: map[string]*Browser{}}
}

// AllowLocal is for tests: pages that are in the address itself (data:) and
// pages of the local network open too.
func (m *Manager) AllowLocal() { m.local = true }

// host calls the browsers' host.
func (m *Manager) host(ctx context.Context, method, path string, into any) error {
	req, err := http.NewRequestWithContext(ctx, method, m.url+path, nil)
	if err != nil {
		return err
	}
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
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		var e struct{ Error string }
		json.Unmarshal(body, &e)
		return fmt.Errorf("the browsers' host answered %d: %s", resp.StatusCode, e.Error)
	}
	if into != nil {
		return json.Unmarshal(body, into)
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
	m.mu.Lock()
	var others []string
	for _, b := range m.open {
		others = append(others, b.slug+" ("+b.doing()+")")
	}
	m.mu.Unlock()
	if len(others) >= MaxOpen {
		return nil, Mistake(fmt.Sprintf("%d browsers are open, the most at a time. Close one with browser_close: %s", MaxOpen, strings.Join(others, ", ")))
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
		used: time.Now(), viewers: map[*Viewer]bool{}, notifications: row.Notifications, notifiedAt: row.NotifiedAt}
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
	// The tab that is seen is where things go on.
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
	meant, driver := b.closing, b.driver
	for v := range b.viewers {
		v.end()
	}
	b.mu.Unlock()
	if !meant {
		log.Printf("browser %s: it stopped by itself", b.slug)
		m.record(b.slug, "nexus", "crash", "", "")
		if agent, ok := strings.CutPrefix(driver, "agent:"); ok {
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

// Rename gives a browser another slug. What it saved, its logins above all,
// moves with it in the host, and what pointed at the old slug points at the
// new one: its agents, watchers, requests, memory, place on the map and the subscriptions to
// browser.<old>.<something>. Events that already happened keep the old
// slug. An open browser closes for the move and opens again.
func (m *Manager) Rename(ctx context.Context, from, to, who string) error {
	if from == to {
		return nil
	}
	if !slugPattern.MatchString(to) {
		return Mistake("invalid slug: lowercase letters, digits, - and _, starting with a letter or digit")
	}
	if _, err := m.q.GetBrowser(ctx, to); err == nil {
		return Mistake("there is already a browser " + to)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	// Nothing opens a browser while it moves: neither one kept open, nor an
	// agent.
	m.starting.Lock()
	open := m.Get(from) != nil
	if open {
		if err := m.Close(ctx, from, who); err != nil {
			m.starting.Unlock()
			return err
		}
	}
	err := m.move(ctx, from, to)
	m.starting.Unlock()
	if err != nil {
		return err
	}
	m.record(to, who, "rename", "", from+" -> "+to)
	m.changed(from)
	m.changed(to)
	if open {
		_, err = m.Open(ctx, to, who)
	}
	return err
}

// move renames a closed browser in the host and in the database. The caller
// holds m.starting.
func (m *Manager) move(ctx context.Context, from, to string) error {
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
	if err := m.host(ctx, http.MethodPost, "/v1/browsers/"+from+"/rename?to="+to, nil); err != nil {
		return err
	}
	err := pgx.BeginFunc(ctx, m.pool, func(tx pgx.Tx) error { return RenameRows(ctx, m.q.WithTx(tx), from, to) })
	if err != nil { // what the host moved goes back
		if back := m.host(context.WithoutCancel(ctx), http.MethodPost, "/v1/browsers/"+to+"/rename?to="+from, nil); back != nil {
			log.Printf("browser %s: moving it back to %s in the host: %v", to, from, back)
		}
	}
	return err
}

// RenameRows renames a browser in the database, and what points at it.
func RenameRows(ctx context.Context, q *db.Queries, from, to string) error {
	if n, err := q.RenameBrowser(ctx, db.RenameBrowserParams{Old: from, New: to}); err != nil {
		return err
	} else if n == 0 {
		return pgx.ErrNoRows
	}
	return errors.Join(
		q.RenameBrowserMemory(ctx, db.RenameBrowserMemoryParams{Old: from, New: to}),
		q.RenameBrowserPlace(ctx, db.RenameBrowserPlaceParams{Old: from, New: to}),
		q.RenameBrowserSubscriptions(ctx, db.RenameBrowserSubscriptionsParams{Old: from, New: to}),
		q.RenameBrowserSentinelSubscriptions(ctx, db.RenameBrowserSentinelSubscriptionsParams{Old: from, New: to}),
		q.RenameBrowserWebhookSubscriptions(ctx, db.RenameBrowserWebhookSubscriptionsParams{Old: from, New: to}),
	)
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
