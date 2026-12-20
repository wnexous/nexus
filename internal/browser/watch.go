package browser

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"strings"
	"time"

	"nexus/internal/browser/cdp"
	"nexus/internal/db"
)

// A watcher is a script that runs in the pages of a site, in a browser, and
// tells Nexus when something happens there: a notification that came, a
// number that changed. What it tells with nexus.emit becomes an event
// browser.<browser>.vigia.<watcher>, which wakes whoever listens. Nobody
// polls: the page itself says so.
//
// The script runs apart from the page's own scripts, in a world of its own,
// as a browser extension's does: it sees the page, and the page doesn't see
// it, so a site can't make events of its own.

const (
	world     = "nexus-vigia" // the world the watchers run in
	binding   = "__nexusEmit" // what a watcher calls to tell
	maxTold   = 4000          // characters of what a watcher tells at a time
	MaxScript = 20_000        // characters of a watcher's script
	watchKind = "vigia"       // in the type of its events
)

// wrapper is what runs in the page: the script, with nexus.emit, once for
// each version of it in a page.
func wrapper(w db.BrowserWatcher) string {
	slug, _ := json.Marshal(w.Slug)
	sum := sha256.Sum256([]byte(w.Script))
	version, _ := json.Marshal(hex.EncodeToString(sum[:6]))
	return `(() => {
	const key = "__nexusWatch_" + ` + string(slug) + `;
	if (globalThis[key] === ` + string(version) + `) return "running";
	globalThis[key] = ` + string(version) + `;
	const tell = (m) => globalThis.` + binding + `(JSON.stringify(m));
	const nexus = { emit: (data) => tell({ w: ` + string(slug) + `, d: data === undefined ? null : data }) };
	try {
		(function (nexus) {
` + w.Script + `
		})(nexus);
	} catch (e) {
		tell({ w: ` + string(slug) + `, e: String((e && e.stack) || e) });
	}
	return "started";
})()`
}

// site is what tells whether a page is one a watcher watches: its host,
// without www.
func site(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		return address // a page that is its own address, as in tests
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

// Rewatch reads a browser's watchers again, after one was created, changed
// or deleted, and loads the pages they watch again: a page starts over with
// the scripts as they are now.
func (m *Manager) Rewatch(ctx context.Context, slug string) {
	b := m.Get(slug)
	if b == nil {
		return
	}
	b.mu.Lock()
	sites := map[string]bool{}
	for _, w := range b.watchers {
		sites[site(w.Url)] = true
	}
	b.mu.Unlock()
	if err := b.loadWatchers(ctx); err != nil {
		log.Printf("browser %s: reading its watchers: %v", slug, err)
		return
	}
	b.mu.Lock()
	for _, w := range b.watchers {
		sites[site(w.Url)] = true
	}
	var again []*Tab
	for _, t := range b.tabs {
		if sites[site(t.url)] {
			again = append(again, t)
		}
	}
	all := append([]*Tab(nil), b.tabs...)
	b.mu.Unlock()
	for _, t := range all {
		b.listen(ctx, t)
	}
	for _, t := range again {
		b.call(ctx, t.session, "Page.reload", nil, nil)
	}
	b.keepWatched(ctx)
}

// Refresh reads again what a browser's row says: its name, how long it stays
// open without use, and whether it stays open always.
func (m *Manager) Refresh(ctx context.Context, slug string) {
	b := m.Get(slug)
	if b == nil {
		return
	}
	row, err := m.q.GetBrowser(ctx, slug)
	if err != nil {
		return
	}
	b.mu.Lock()
	b.name, b.idle, b.keep = row.Name, time.Duration(row.IdleMinutes)*time.Minute, row.KeepOpen
	changed := b.notifications != row.Notifications
	b.mu.Unlock()
	if changed {
		// Chrome reads whether sites may notify when it starts.
		go m.restart(slug)
	}
}

// restart closes a browser and opens it again, with its tabs.
func (m *Manager) restart(slug string) {
	ctx := context.Background()
	if err := m.Close(ctx, slug, "nexus"); err != nil {
		log.Printf("browser %s: closing it to open it again: %v", slug, err)
		return
	}
	for range 100 { // Chrome and Nexus take a moment to let it go
		stored, err := m.Stored(ctx)
		if err == nil && !stored[slug].Running && m.Get(slug) == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if _, err := m.Open(ctx, slug, "nexus"); err != nil {
		log.Printf("browser %s: opening it again: %v", slug, err)
	}
}

func (b *Browser) loadWatchers(ctx context.Context) error {
	watchers, err := b.m.q.BrowserWatchers(ctx, b.slug)
	if err != nil {
		return err
	}
	b.mu.Lock()
	b.watchers = watchers
	b.mu.Unlock()
	return nil
}

// listen makes a tab able to hear its watchers, in a browser that has any:
// a browser without them is left as it is, since sites can tell that a
// browser is being listened to.
func (b *Browser) listen(ctx context.Context, t *Tab) {
	b.mu.Lock()
	watched := len(b.watchers) > 0
	b.mu.Unlock()
	if !watched {
		return
	}
	// Chrome only tells what a page's scripts call once it is asked to tell
	// about them at all.
	b.call(ctx, t.session, "Runtime.enable", nil, nil)
	b.call(ctx, t.session, "Runtime.addBinding", map[string]string{"name": binding, "executionContextName": world}, nil)
}

// startWatchers starts, in the page a tab is on, the watchers of its site.
// document names the page, so that each is started in once; "" is the page
// that is there, whichever it is.
func (b *Browser) startWatchers(ctx context.Context, t *Tab, document string) {
	b.mu.Lock()
	if document != "" && t.doc == document {
		b.mu.Unlock()
		return
	}
	t.doc = document
	var mine []db.BrowserWatcher
	for _, w := range b.watchers {
		if site(w.Url) == site(t.url) {
			mine = append(mine, w)
		}
	}
	b.mu.Unlock()
	if len(mine) == 0 {
		return
	}
	var made struct {
		ExecutionContextID int `json:"executionContextId"`
	}
	if err := b.call(ctx, t.session, "Page.createIsolatedWorld", map[string]any{"frameId": t.target, "worldName": world}, &made); err != nil {
		return
	}
	for _, w := range mine {
		var out struct {
			ExceptionDetails *struct {
				Text      string `json:"text"`
				Exception struct {
					Description string `json:"description"`
				} `json:"exception"`
			} `json:"exceptionDetails"`
		}
		err := b.call(ctx, t.session, "Runtime.evaluate", map[string]any{"expression": wrapper(w), "contextId": made.ExecutionContextID, "returnByValue": true}, &out)
		if err == nil && out.ExceptionDetails != nil {
			// The script isn't JavaScript that runs: its owner must know.
			b.failed(w.Slug, "the script doesn't run: "+firstLine(out.ExceptionDetails.Exception.Description, out.ExceptionDetails.Text))
		}
	}
}

func firstLine(texts ...string) string {
	for _, t := range texts {
		if line, _, _ := strings.Cut(strings.TrimSpace(t), "\n"); line != "" {
			return short(line, 300)
		}
	}
	return "an error"
}

func (b *Browser) failed(watcher, why string) {
	err := b.m.q.BrowserWatcherFailed(context.Background(), db.BrowserWatcherFailedParams{Browser: b.slug, Slug: watcher, Error: short(why, 500)})
	if err != nil {
		log.Printf("browser %s: watcher %s: %v", b.slug, watcher, err)
	}
	b.m.changed(b.slug)
}

// heard takes what a watcher told, and makes an event of it, unless it says
// what it last said, or it has made too many.
func (b *Browser) heard(e cdp.Event) {
	var called struct {
		Name    string `json:"name"`
		Payload string `json:"payload"`
	}
	if json.Unmarshal(e.Params, &called) != nil {
		return
	}
	if called.Name == noticeBinding {
		b.shown(e, called.Payload)
		return
	}
	if called.Name != binding {
		return
	}
	var said struct {
		Watcher string          `json:"w"`
		Data    json.RawMessage `json:"d"`
		Error   string          `json:"e"`
	}
	if json.Unmarshal([]byte(called.Payload), &said) != nil {
		return
	}
	ctx := context.Background()
	b.mu.Lock()
	t := b.bySession(e.Session)
	var w *db.BrowserWatcher
	for i := range b.watchers {
		if b.watchers[i].Slug == said.Watcher {
			w = &b.watchers[i]
		}
	}
	if t == nil || w == nil || site(w.Url) != site(t.url) {
		b.mu.Unlock()
		return // of a watcher that is gone, or off
	}
	at, title := t.url, t.title
	if said.Error != "" {
		b.mu.Unlock()
		b.failed(said.Watcher, "the script failed: "+firstLine(said.Error))
		return
	}
	data := string(said.Data)
	if len(data) > maxTold {
		cut, _ := json.Marshal(short(data, maxTold))
		data = string(cut) // too long to stay what it was: it goes as text, cut
	}
	first := w.LastPayload == nil
	if w.OnlyChanges && !first && *w.LastPayload == data {
		b.mu.Unlock()
		return
	}
	w.LastPayload = &data
	// The first thing a watcher of changes tells is where it starts from,
	// not a change.
	emit := !(w.OnlyChanges && first)
	hour := time.Now().Add(-time.Hour)
	recent := b.told[w.Slug][:0]
	for _, when := range b.told[w.Slug] {
		if when.After(hour) {
			recent = append(recent, when)
		}
	}
	over := emit && len(recent) >= int(w.MaxPerHour)
	if emit && !over {
		recent = append(recent, time.Now())
	}
	if b.told == nil {
		b.told = map[string][]time.Time{}
	}
	b.told[w.Slug] = recent
	watcher := *w
	b.mu.Unlock()

	if over {
		b.failed(watcher.Slug, fmt.Sprintf("it told more than %d things in an hour, its limit: the rest is left out until the hour passes", watcher.MaxPerHour))
		return
	}
	if emit {
		told, _ := json.Marshal(map[string]any{"browser": b.slug, "watcher": watcher.Slug, "url": short(at, 300), "title": short(title, 200), "data": json.RawMessage(data)})
		_, err := b.m.q.CreateEvent(ctx, db.CreateEventParams{
			EventType: "browser." + b.slug + "." + watchKind + "." + watcher.Slug, Context: string(told), Agents: watcher.Agents, Source: "browser:" + b.slug,
		})
		if err != nil {
			b.failed(watcher.Slug, "its event wasn't created: "+err.Error())
			return
		}
	}
	if err := b.m.q.BrowserWatcherTold(ctx, db.BrowserWatcherToldParams{Browser: b.slug, Slug: watcher.Slug, Payload: &data, Emitted: emit}); err != nil {
		log.Printf("browser %s: watcher %s: %v", b.slug, watcher.Slug, err)
	}
	if emit {
		b.m.changed(b.slug)
	}
}

// keepWatched opens the page of a watcher that has no tab on its site: a
// watcher is there to stay.
func (b *Browser) keepWatched(ctx context.Context) {
	b.keeping.Lock() // one at a time, or two would open the same page
	defer b.keeping.Unlock()
	b.mu.Lock()
	var missing []db.BrowserWatcher
	open := map[string]bool{} // the sites that have a tab, or will
	for _, t := range b.tabs {
		open[site(t.url)] = true
	}
	for _, w := range b.watchers {
		if !open[site(w.Url)] && len(b.tabs)+len(missing) < MaxTabs {
			missing = append(missing, w)
			open[site(w.Url)] = true
		}
	}
	b.mu.Unlock()
	for _, w := range missing {
		if u, err := url.Parse(w.Url); !b.m.local && (err != nil || private(ctx, u.Hostname())) {
			continue
		}
		if t, err := b.newTab(ctx, w.Url); err == nil {
			b.mu.Lock()
			t.url = w.Url // Chrome tells where the tab is a moment later
			b.mu.Unlock()
			b.m.record(b.slug, "nexus", "watch", w.Url, w.Slug)
		}
	}
}

// Check tells what is wrong with a watcher's script as JavaScript, or "" if
// nothing is, or if no browser is open to ask.
func (m *Manager) Check(ctx context.Context, script string) string {
	m.mu.Lock()
	var one *Browser
	for _, b := range m.open {
		one = b
	}
	m.mu.Unlock()
	if one == nil {
		return ""
	}
	t := one.tab(0)
	if t == nil {
		return ""
	}
	// The script is read as a function and not called: what is wrong in how it
	// is written shows, and nothing of it runs.
	var made struct {
		ExecutionContextID int `json:"executionContextId"`
	}
	if err := one.call(ctx, t.session, "Page.createIsolatedWorld", map[string]any{"frameId": t.target, "worldName": "nexus-check"}, &made); err != nil {
		return ""
	}
	var out struct {
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	err := one.call(ctx, t.session, "Runtime.evaluate", map[string]any{"expression": "(function (nexus) {\n" + script + "\n}), 0", "contextId": made.ExecutionContextID, "returnByValue": true}, &out)
	if err != nil || out.ExceptionDetails == nil {
		return ""
	}
	return firstLine(out.ExceptionDetails.Exception.Description, out.ExceptionDetails.Text)
}
