package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5"

	"nexus/internal/agent"
	"nexus/internal/browser"
	"nexus/internal/caller"
	"nexus/internal/db"
)

// The browsers: real Chromes, kept apart from Nexus, that agents drive and
// people watch and drive. A browser's row is here; its saved data, the
// logins above all, is with the browsers' host.

// driver is who is calling, as the browsers and the phones know them: the agent,
// or a person. An API token acts as the first person.
func (s *Server) driver(r *http.Request) string {
	if agent := caller.Agent(r.Context()); agent != "" {
		return "agent:" + agent
	}
	if handle := person(r).Handle; handle != "" {
		return caller.Person(handle)
	}
	handle, _ := s.handle(r) // none, and it is a person all the same
	return caller.Person(handle)
}

// managed returns the browsers' manager, or says that there is none.
func (s *Server) managed() (*browser.Manager, error) {
	if s.browsers == nil {
		return nil, fail(http.StatusServiceUnavailable, "the browsers aren't set up: Nexus needs NEXUS_BROWSER_URL and NEXUS_BROWSER_TOKEN")
	}
	return s.browsers, nil
}

// allowed tells whether the caller may use a browser: a person may use any
// that is on, an agent the ones it was given.
func (s *Server) allowed(r *http.Request, slug string) error {
	row, err := s.q.GetBrowser(r.Context(), slug)
	if err != nil {
		return err
	}
	if !row.Enabled {
		return fail(http.StatusConflict, "this browser is off")
	}
	agent := caller.Agent(r.Context())
	if agent == "" {
		return nil
	}
	mine, err := s.q.AgentBrowsers(r.Context(), agent)
	if err != nil {
		return err
	}
	for _, b := range mine {
		if b.Slug == slug {
			return nil
		}
	}
	return fail(http.StatusForbidden, "this browser wasn't given to you: GET /api/browsers shows each one's agents")
}

type browserView struct {
	db.ListBrowsersRow
	State    *browser.State    `json:"state"`    // nil if it is closed
	Memory   int64             `json:"memory"`   // bytes its Chrome uses, 0 if closed
	Disk     int64             `json:"disk"`     // bytes of its saved data
	Requests []browser.Request `json:"requests"` // what agents asked a person to do in it, that waits
	// Watchers are the scripts that watch its pages and tell what happens there.
	Watchers []db.BrowserWatcher `json:"watchers"`
}

func (s *Server) listBrowsers(_ http.ResponseWriter, r *http.Request) (any, error) {
	rows, err := s.q.ListBrowsers(r.Context())
	if err != nil {
		return nil, err
	}
	out := struct {
		Browsers []browserView   `json:"browsers"`
		Host     *browser.Health `json:"host"`  // nil if it doesn't answer, or there is none
		Setup    bool            `json:"setup"` // whether the browsers are set up here
		MaxTabs  int             `json:"max_tabs"`
	}{Browsers: make([]browserView, len(rows)), Setup: s.browsers != nil, MaxTabs: browser.MaxTabs}
	var stored map[string]browser.Stored
	requests := map[string][]browser.Request{}
	if s.browsers != nil {
		if health, has, err := s.browsers.Glance(r.Context()); err == nil {
			out.Host, stored = &health, has
		}
		if requests, err = s.browsers.Requests(r.Context()); err != nil {
			return nil, err
		}
	}
	watchers, err := s.q.ListBrowserWatchers(r.Context())
	if err != nil {
		return nil, err
	}
	for i, row := range rows {
		v := browserView{ListBrowsersRow: row, Memory: stored[row.Slug].Memory, Disk: stored[row.Slug].Disk, Watchers: []db.BrowserWatcher{}}
		for _, w := range watchers {
			if w.BrowserSlug == row.Slug {
				v.Watchers = append(v.Watchers, w)
			}
		}
		if s.browsers != nil {
			if b := s.browsers.Get(row.Slug); b != nil {
				state := b.State()
				v.State = &state
			}
		}
		if v.Requests = requests[row.Slug]; v.Requests == nil {
			v.Requests = []browser.Request{}
		}
		out.Browsers[i] = v
	}
	return out, nil
}

type browserInput struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`  // for agents: what it is for, what is logged in
	Agents      []string `json:"agents"`       // that may use it
	All         bool     `json:"all_agents"`   // every agent may, the new ones too
	IdleMinutes int32    `json:"idle_minutes"` // without use, it closes by itself; 15 if 0
	KeepOpen    *bool    `json:"keep_open"`    // left out, false in a new one and as it is in one there is; it never closes by itself, and Nexus opens it again when it finds it closed
	// Its sites may show notifications, and each becomes an event
	// browser.<slug>.notification. Left out, as keep_open.
	Notifications *bool `json:"notifications"`
}

func (s *Server) createBrowser(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Slug string `json:"slug"`
		From string `json:"from"` // a browser to copy: the new one starts with what it saved, its logins too
		browserInput
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if in.IdleMinutes == 0 {
		in.IdleMinutes = 15
	}
	if in.From != "" {
		if _, err := s.q.GetBrowser(r.Context(), in.From); err != nil {
			return nil, err
		}
		if _, err := s.managed(); err != nil {
			return nil, err
		}
		// The copy takes people's logins to a browser whose agents the
		// caller chooses: a person's to allow.
		if caller.Agent(r.Context()) != "" {
			if err := s.asks(w, r, agent.Words{
				EN: "copy the browser " + named(in.From) + ", with its logins, to a new one",
				PT: "copiar o navegador " + named(in.From) + ", com os logins, para um novo",
			}, in); err != nil {
				return nil, err
			}
		}
	}
	params := db.CreateBrowserParams{Slug: in.Slug, Name: in.Name, Description: in.Description, AllAgents: in.All, IdleMinutes: in.IdleMinutes,
		KeepOpen: isTrue(in.KeepOpen) && in.From == "", Notifications: isTrue(in.Notifications)} // a copy stays shut until it is whole
	err := s.inTx(r.Context(), func(q *db.Queries) error {
		if err := q.CreateBrowser(r.Context(), params); err != nil {
			return err
		}
		return q.AddBrowserAgents(r.Context(), db.AddBrowserAgentsParams{Slug: in.Slug, Agents: in.Agents})
	})
	if err != nil || in.From == "" {
		return nil, err
	}
	if err := s.browsers.Copy(r.Context(), in.From, in.Slug, s.driver(r)); err != nil {
		s.q.DeleteBrowser(context.WithoutCancel(r.Context()), in.Slug)
		return nil, err
	}
	if isTrue(in.KeepOpen) {
		_, err = s.q.UpdateBrowser(r.Context(), db.UpdateBrowserParams{Slug: in.Slug, Name: in.Name, Description: in.Description, Enabled: new(true),
			AllAgents: in.All, IdleMinutes: in.IdleMinutes, KeepOpen: in.KeepOpen, Notifications: in.Notifications})
	}
	return nil, err
}

func (s *Server) updateBrowser(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Enabled *bool `json:"enabled"` // left out, it stays as it is
		browserInput
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if in.IdleMinutes == 0 {
		in.IdleMinutes = 15
	}
	slug := r.PathValue("slug")
	// A browser keeps the logins people made in it: who may use it is a
	// person's to change.
	if caller.Agent(r.Context()) != "" {
		list, err := s.q.ListBrowsers(r.Context())
		if err != nil {
			return nil, err
		}
		for _, b := range list {
			if b.Slug == slug && (b.AllAgents != in.All || !sameSet(b.Agents, in.Agents)) {
				if err := s.asks(w, r, agent.Words{
					EN: "change which agents use the browser " + named(slug),
					PT: "mudar quais agentes usam o navegador " + named(slug),
				}, in); err != nil {
					return nil, err
				}
			}
		}
	}
	err := s.inTx(r.Context(), func(q *db.Queries) error {
		err := found(q.UpdateBrowser(r.Context(), db.UpdateBrowserParams{Slug: slug, Name: in.Name, Description: in.Description, Enabled: in.Enabled, AllAgents: in.All, IdleMinutes: in.IdleMinutes, KeepOpen: in.KeepOpen, Notifications: in.Notifications}))
		if err != nil {
			return err
		}
		if err := q.RemoveOtherBrowserAgents(r.Context(), db.RemoveOtherBrowserAgentsParams{Slug: slug, Agents: in.Agents}); err != nil {
			return err
		}
		return q.AddBrowserAgents(r.Context(), db.AddBrowserAgentsParams{Slug: slug, Agents: in.Agents})
	})
	if err == nil && s.browsers != nil {
		if isFalse(in.Enabled) {
			err = s.browsers.Close(r.Context(), slug, s.driver(r)) // off, it doesn't stay open
		} else {
			s.browsers.Refresh(r.Context(), slug)
		}
	}
	return nil, err
}

// deleteBrowser deletes a browser and what it saved: its logins are lost.
func (s *Server) deleteBrowser(_ http.ResponseWriter, r *http.Request) (any, error) {
	slug := r.PathValue("slug")
	if _, err := s.q.GetBrowser(r.Context(), slug); err != nil {
		return nil, err
	}
	if s.browsers != nil {
		if err := s.browsers.Forget(r.Context(), slug, s.driver(r)); err != nil {
			return nil, err
		}
	}
	return nil, found(s.q.DeleteBrowser(r.Context(), slug))
}

// forgetBrowser deletes what a browser saved, and keeps the browser.
func (s *Server) forgetBrowser(_ http.ResponseWriter, r *http.Request) (any, error) {
	m, err := s.managed()
	if err != nil {
		return nil, err
	}
	slug := r.PathValue("slug")
	if _, err := s.q.GetBrowser(r.Context(), slug); err != nil {
		return nil, err
	}
	return nil, m.Forget(r.Context(), slug, s.driver(r))
}

func (s *Server) startBrowser(_ http.ResponseWriter, r *http.Request) (any, error) {
	m, err := s.managed()
	if err != nil {
		return nil, err
	}
	slug := r.PathValue("slug")
	if err := s.allowed(r, slug); err != nil {
		return nil, err
	}
	b, err := m.Open(r.Context(), slug, s.driver(r))
	if err != nil {
		return nil, err
	}
	return b.State(), nil
}

func (s *Server) stopBrowser(_ http.ResponseWriter, r *http.Request) (any, error) {
	m, err := s.managed()
	if err != nil {
		return nil, err
	}
	slug := r.PathValue("slug")
	if err := s.allowed(r, slug); err != nil {
		return nil, err
	}
	return nil, m.Close(r.Context(), slug, s.driver(r))
}

// actBrowser does in a browser what the agents' tools do, and answers with
// the same text: the page as it is then. As a person, it takes the tab.
func (s *Server) actBrowser(_ http.ResponseWriter, r *http.Request) (any, error) {
	m, err := s.managed()
	if err != nil {
		return nil, err
	}
	var in browser.Action
	if err := read(r, &in); err != nil {
		return nil, err
	}
	slug := r.PathValue("slug")
	if err := s.allowed(r, slug); err != nil {
		return nil, err
	}
	if in.Kind == "upload" && in.File != "" {
		f, err := s.filesFor(r).Open(r.Context(), in.File)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		in.Content, in.Size = f, f.Size
	}
	text, err := m.Act(r.Context(), s.driver(r), slug, in)
	if err != nil {
		return nil, err
	}
	return map[string]string{"text": text}, nil
}

// goBrowser is a person opening an address in a browser, without waiting
// for the page.
func (s *Server) goBrowser(_ http.ResponseWriter, r *http.Request) (any, error) {
	m, err := s.managed()
	if err != nil {
		return nil, err
	}
	var in struct {
		URL    string `json:"url"` // an address, or back, forward or reload
		NewTab bool   `json:"new_tab"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	slug := r.PathValue("slug")
	if err := s.allowed(r, slug); err != nil {
		return nil, err
	}
	if caller.Agent(r.Context()) != "" {
		return nil, fail(http.StatusBadRequest, "this is for people at the page: use POST /api/browsers/{slug}/act with action open")
	}
	return nil, m.Go(r.Context(), s.driver(r), slug, in.URL, in.NewTab, nil)
}

func (s *Server) browserScreenshot(w http.ResponseWriter, r *http.Request) (any, error) {
	m, err := s.managed()
	if err != nil {
		return nil, err
	}
	slug := r.PathValue("slug")
	if err := s.allowed(r, slug); err != nil {
		return nil, err
	}
	b := m.Get(slug)
	if b == nil {
		return nil, fail(http.StatusConflict, "the browser is closed")
	}
	// ?tab=<n> is that tab; without it, the one the caller works in.
	tab, err := tabOf(r)
	if err != nil {
		return nil, err
	}
	shot, err := b.Screenshot(r.Context(), s.driver(r), tab)
	if err != nil {
		return nil, err
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(shot)
	return nil, errWritten
}

// browserDownload gives a file that a page downloaded, to keep on a computer.
func (s *Server) browserDownload(w http.ResponseWriter, r *http.Request) (any, error) {
	m, err := s.managed()
	if err != nil {
		return nil, err
	}
	slug := r.PathValue("slug")
	if err := s.allowed(r, slug); err != nil {
		return nil, err
	}
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n < 1 {
		return nil, fail(http.StatusBadRequest, "a download is named by its number")
	}
	d, body, err := m.Downloaded(r.Context(), s.driver(r), slug, n)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Length", strconv.FormatInt(d.Size, 10))
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": d.Name}))
	h.Set("Cache-Control", "no-store")
	io.Copy(w, body)
	return nil, errWritten
}

// saveBrowserDownload puts a file that a page downloaded in the files.
func (s *Server) saveBrowserDownload(_ http.ResponseWriter, r *http.Request) (any, error) {
	m, err := s.managed()
	if err != nil {
		return nil, err
	}
	var in struct {
		File string `json:"file"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	slug := r.PathValue("slug")
	if err := s.allowed(r, slug); err != nil {
		return nil, err
	}
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n < 0 {
		return nil, fail(http.StatusBadRequest, "a download is named by its number, or 0 for your last one")
	}
	text, err := m.SaveDownload(r.Context(), s.driver(r), slug, n, in.File, s.filesFor(r))
	if err != nil {
		return nil, err
	}
	return map[string]string{"text": text}, nil
}

// tabOf reads ?tab=<n>, the number of a tab, 0 if it isn't given.
func tabOf(r *http.Request) (int, error) {
	v := r.URL.Query().Get("tab")
	if v == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0, fail(http.StatusBadRequest, "tab is the number of a tab")
	}
	return n, nil
}

// takeBrowser makes the person the driver of a tab; giveBrowser ends it, and
// tells the agent that waits.
func (s *Server) takeBrowser(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Tab int `json:"tab"` // 0 is the last one used
	}
	if r.ContentLength != 0 {
		if err := read(r, &in); err != nil {
			return nil, err
		}
	}
	b, err := s.openBrowser(r)
	if err != nil {
		return nil, err
	}
	if err := b.Take(r.Context(), s.driver(r), in.Tab); err != nil {
		return nil, err
	}
	return b.State(), nil
}

func (s *Server) giveBrowser(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Tab  int    `json:"tab"`  // 0 is every one the person uses
		Note string `json:"note"` // for the agent; optional
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	b, err := s.openBrowser(r)
	if err != nil {
		return nil, err
	}
	b.Give(r.Context(), s.driver(r), in.Tab, in.Note)
	return b.State(), nil
}

// openBrowser returns a browser that is open, for a person.
func (s *Server) openBrowser(r *http.Request) (*browser.Browser, error) {
	m, err := s.managed()
	if err != nil {
		return nil, err
	}
	if caller.Agent(r.Context()) != "" {
		return nil, fail(http.StatusForbidden, "taking a browser and giving it back is what a person does: an agent drives by acting, and asks with browser_ask")
	}
	b := m.Get(r.PathValue("slug"))
	if b == nil {
		return nil, fail(http.StatusConflict, "the browser is closed")
	}
	return b, nil
}

func (s *Server) browserActions(_ http.ResponseWriter, r *http.Request) (any, error) {
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	return s.q.BrowserActions(r.Context(), db.BrowserActionsParams{Browser: r.PathValue("slug"), Before: before, MaxActions: 100})
}

// browserMemory is how much memory the browsers used in the last hours, from
// the samples Nexus takes every two minutes: each one, and the whole
// container. Over a day the samples are put together, the highest of each
// stretch kept, so that a peak still shows.
func (s *Server) browserMemory(_ http.ResponseWriter, r *http.Request) (any, error) {
	hours := 24
	if v := r.URL.Query().Get("hours"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 168 {
			return nil, fail(http.StatusBadRequest, "hours is from 1 to 168")
		}
		hours = n
	}
	step := int64(hours) * 3600 / 360 // at most 360 points a line
	if step < 120 {
		step = 120
	}
	since := time.Now().Add(-time.Duration(hours) * time.Hour)
	rows, err := s.q.BrowserMemorySince(r.Context(), since)
	if err != nil {
		return nil, err
	}
	out := struct {
		Step      int64                 `json:"step"`      // seconds between points; a longer gap is a time it was closed
		Limit     int64                 `json:"limit"`     // the container's limit, 0 if unknown
		Container [][2]int64            `json:"container"` // [unix seconds, bytes], the oldest first
		Browsers  map[string][][2]int64 `json:"browsers"`  // by slug, the same
	}{Step: step, Container: [][2]int64{}, Browsers: map[string][][2]int64{}}
	if s.browsers != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		if health, err := s.browsers.Health(ctx); err == nil && health.MemoryLimit < 1<<40 {
			out.Limit = health.MemoryLimit
		}
	}
	put := func(line [][2]int64, at, memory int64) [][2]int64 {
		at -= at % step
		if n := len(line); n > 0 && line[n-1][0] == at {
			line[n-1][1] = max(line[n-1][1], memory)
			return line
		}
		return append(line, [2]int64{at, memory})
	}
	for _, row := range rows {
		if row.Slug == "" {
			out.Container = put(out.Container, row.At.Unix(), row.Memory)
		} else {
			out.Browsers[row.Slug] = put(out.Browsers[row.Slug], row.At.Unix(), row.Memory)
		}
	}
	return out, nil
}

func (s *Server) listBrowserRequests(_ http.ResponseWriter, r *http.Request) (any, error) {
	return s.q.ListBrowserRequests(r.Context(), r.URL.Query().Get("status"))
}

// answerBrowserRequest closes what an agent asked: done, or declined. Only
// a person answers: the agent that asked would answer itself.
func (s *Server) answerBrowserRequest(done bool) handler {
	return func(_ http.ResponseWriter, r *http.Request) (any, error) {
		m, err := s.managed()
		if err != nil {
			return nil, err
		}
		var in struct {
			Note string `json:"note"` // for the agent; optional
		}
		if err := read(r, &in); err != nil {
			return nil, err
		}
		if caller.Agent(r.Context()) != "" {
			return nil, fail(http.StatusForbidden, "a person answers what an agent asked")
		}
		return m.Answer(r.Context(), s.driver(r), r.PathValue("id"), done, in.Note)
	}
}

// liveBrowser shows a tab of a browser as it is, ?tab=<n> or the last one
// used, and then the one the person goes to: pictures and the browser's state
// go down, and what the person does on the picture comes up. Binary messages are JPEGs;
// text ones are JSON.
func (s *Server) liveBrowser(w http.ResponseWriter, r *http.Request) {
	refuse := func(err error) {
		handle(func(http.ResponseWriter, *http.Request) (any, error) { return nil, err })(w, r)
	}
	if s.browsers == nil {
		refuse(fail(http.StatusServiceUnavailable, "the browsers aren't set up"))
		return
	}
	slug := r.PathValue("slug")
	b := s.browsers.Get(slug)
	if b == nil {
		refuse(fail(http.StatusConflict, "the browser is closed"))
		return
	}
	tab, err := tabOf(r)
	if err != nil {
		refuse(err)
		return
	}
	conn, err := websocket.Accept(w, r, nil) // refuses other origins
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(1 << 16)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	me := s.driver(r)
	viewer := b.Watch(ctx, me, tab, r.URL.Query().Get("video") == "1")
	defer b.Unwatch(viewer)

	problems := make(chan string, 4)
	tell := func(err error) {
		if err != nil && ctx.Err() == nil {
			select {
			case problems <- explain(err).message:
			default:
			}
		}
	}
	go func() {
		defer cancel()
		for {
			_, raw, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var in browser.Input
			if json.Unmarshal(raw, &in) != nil {
				continue
			}
			if in.T == "nav" {
				// A page takes its time: what comes next doesn't wait for it.
				go func() { tell(s.browsers.Go(ctx, me, slug, in.URL, in.N == -1, viewer)) }()
				continue
			}
			var mistake browser.Mistake
			if err := b.Input(ctx, viewer, in); errors.As(err, &mistake) {
				tell(err)
			} else if err != nil && ctx.Err() != nil {
				return
			}
		}
	}()
	check := time.NewTicker(checkEvery)
	defer check.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case problem := <-problems:
			message, _ := json.Marshal(map[string]string{"error": problem})
			err = limit(ctx, func(ctx context.Context) error { return conn.Write(ctx, websocket.MessageText, message) })
		case <-viewer.Wake:
			frames, state, ended := viewer.Next()
			if state != nil {
				err = limit(ctx, func(ctx context.Context) error { return conn.Write(ctx, websocket.MessageText, state) })
			}
			for _, frame := range frames {
				if err == nil {
					err = limit(ctx, func(ctx context.Context) error { return conn.Write(ctx, websocket.MessageBinary, frame) })
				}
			}
			if ended {
				conn.Close(websocket.StatusGoingAway, "the browser closed")
				return
			}
		case <-check.C:
			err = limit(ctx, func(ctx context.Context) error {
				if ok, _ := s.bearer(r); ok {
					return nil
				}
				_, err := s.q.UserBySession(ctx, sessionHash(r))
				return err
			})
			if errors.Is(err, pgx.ErrNoRows) {
				conn.Close(websocket.StatusPolicyViolation, "logged out")
			} else if err == nil {
				err = limit(ctx, conn.Ping)
			}
		}
		if err != nil {
			return
		}
	}
}

// A watcher is a script that runs in the pages of a site, in a browser, and
// tells Nexus what happens there: what it tells becomes an event.

type watcherInput struct {
	Name        string   `json:"name"`
	URL         string   `json:"url"`          // the page to keep open: the script runs in the pages of its site
	Script      string   `json:"script"`       // JavaScript: it calls nexus.emit(data)
	Agents      []string `json:"agents"`       // to direct its events to, besides who subscribes
	OnlyChanges *bool    `json:"only_changes"` // an event only when it tells something else than last time; true if not given
	MaxPerHour  int32    `json:"max_per_hour"` // the most events in an hour; 20 if 0
	Enabled     *bool    `json:"enabled"`      // only to change one; left out, it stays as it is
}

// watched checks a watcher before it is saved: a person may give one to any
// browser, an agent to the browsers it was given.
func (s *Server) watched(r *http.Request, slug string, in *watcherInput) error {
	if _, err := s.q.GetBrowser(r.Context(), slug); err != nil {
		return err
	}
	if agent := caller.Agent(r.Context()); agent != "" {
		mine, err := s.q.AgentBrowsers(r.Context(), agent)
		if err != nil {
			return err
		}
		given := false
		for _, b := range mine {
			given = given || b.Slug == slug
		}
		if !given {
			return fail(http.StatusForbidden, "this browser wasn't given to you: GET /api/browsers shows each one's agents")
		}
	}
	if in == nil {
		return nil
	}
	u, err := url.Parse(strings.TrimSpace(in.URL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fail(http.StatusBadRequest, "url is the page to watch, starting with http:// or https://")
	}
	in.URL = u.String()
	if strings.TrimSpace(in.Script) == "" || len(in.Script) > browser.MaxScript {
		return fail(http.StatusBadRequest, fmt.Sprintf("script is JavaScript that calls nexus.emit(data), of up to %d characters", browser.MaxScript))
	}
	if in.MaxPerHour == 0 {
		in.MaxPerHour = 20
	}
	for _, agent := range in.Agents {
		if _, err := s.q.GetAgent(r.Context(), agent); errors.Is(err, pgx.ErrNoRows) {
			return fail(http.StatusBadRequest, fmt.Sprintf("there is no agent %q", agent))
		} else if err != nil {
			return err
		}
	}
	if s.browsers != nil {
		if wrong := s.browsers.Check(r.Context(), in.Script); wrong != "" {
			return fail(http.StatusBadRequest, "the script isn't JavaScript that runs: "+wrong)
		}
	}
	return nil
}

func (s *Server) createWatcher(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Slug string `json:"slug"`
		watcherInput
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	slug := r.PathValue("slug")
	if err := s.watched(r, slug, &in.watcherInput); err != nil {
		return nil, err
	}
	err := s.q.CreateBrowserWatcher(r.Context(), db.CreateBrowserWatcherParams{Browser: slug, Slug: in.Slug, Name: in.Name, Url: in.URL, Script: in.Script,
		Agents: in.Agents, OnlyChanges: in.OnlyChanges == nil || *in.OnlyChanges, MaxPerHour: in.MaxPerHour})
	if err == nil && s.browsers != nil {
		s.browsers.Rewatch(r.Context(), slug)
	}
	return nil, err
}

func (s *Server) updateWatcher(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in watcherInput
	if err := read(r, &in); err != nil {
		return nil, err
	}
	slug := r.PathValue("slug")
	if err := s.watched(r, slug, &in); err != nil {
		return nil, err
	}
	err := found(s.q.UpdateBrowserWatcher(r.Context(), db.UpdateBrowserWatcherParams{Browser: slug, Slug: r.PathValue("watcher"), Name: in.Name, Url: in.URL,
		Script: in.Script, Agents: in.Agents, OnlyChanges: in.OnlyChanges == nil || *in.OnlyChanges, MaxPerHour: in.MaxPerHour,
		Enabled: in.Enabled}))
	if err == nil && s.browsers != nil {
		s.browsers.Rewatch(r.Context(), slug)
	}
	return nil, err
}

func (s *Server) deleteWatcher(_ http.ResponseWriter, r *http.Request) (any, error) {
	slug := r.PathValue("slug")
	if err := s.watched(r, slug, nil); err != nil {
		return nil, err
	}
	err := found(s.q.DeleteBrowserWatcher(r.Context(), db.DeleteBrowserWatcherParams{Browser: slug, Slug: r.PathValue("watcher")}))
	if err == nil && s.browsers != nil {
		s.browsers.Rewatch(r.Context(), slug)
	}
	return nil, err
}

// sameSet tells whether two lists have the same items, in any order.
func sameSet(a, b []string) bool {
	in := map[string]bool{}
	for _, x := range a {
		in[x] = true
	}
	seen := map[string]bool{}
	for _, x := range b {
		if !in[x] {
			return false
		}
		seen[x] = true
	}
	return len(seen) == len(in)
}
