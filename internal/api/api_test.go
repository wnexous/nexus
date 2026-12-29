package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nexus/internal/agent"
	"nexus/internal/caller"
	"nexus/internal/connection/ssh/sshtest"
	"nexus/internal/db"
	"nexus/internal/db/dbtest"
	"nexus/internal/engine/claude"
	"nexus/internal/files"
	"nexus/internal/instagram"
	"nexus/internal/legal"
	"nexus/internal/llm"
	"nexus/internal/provider"
	"nexus/internal/sentinel"
	"nexus/internal/webhook"
	"nexus/internal/whatsapp/evotest"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

var ctx = context.Background()

// testDeno is NEXUS_DENO, which may reach this machine.
var testDeno = sentinel.Deno{Path: sentinel.Local().Path, Cache: sentinel.Local().Cache}

const password = "correct horse battery"

type client struct {
	t      *testing.T
	url    string
	cookie string
	header map[string]string
}

// setup starts a server with a user, joao@example.com, and a client that
// isn't logged in.
func setup(t *testing.T, more ...any) (*client, *pgxpool.Pool) {
	pool := dbtest.New(t)
	if err := SaveUser(ctx, pool, "Joao@example.com", "Joao", password); err != nil {
		t.Fatal(err)
	}
	dbtest.Engine(t, db.New(pool), "echo", "") // the engine "fake-echo", which agentBody names
	hub := NewHub(pool)
	store := &files.Memory{}
	options := more[:0:0]
	var handler *http.Handler
	for _, o := range more {
		if given, ok := o.(*files.Memory); ok {
			store = given // a test's own files
		} else if h, ok := o.(*http.Handler); ok {
			handler = h // where the test wants the handler, to call it as an agent
		} else {
			options = append(options, o)
		}
	}
	more = options
	for path, text := range map[string]string{"files/a b.md": "olá", "memory/velha/x": "<b>", "files/binary": "\xff"} {
		if _, err := store.Put(ctx, path, files.File{Content: []byte(text), Author: "ana"}); err != nil {
			t.Fatal(err)
		}
	}
	hubCtx, stop := context.WithCancel(ctx)
	stopped := make(chan error, 1)
	go func() { stopped <- hub.Run(hubCtx) }()
	h := New(pool, hub, store, testDeno, more...)
	if handler != nil {
		*handler = h
	}
	srv := httptest.NewServer(h)
	t.Cleanup(func() {
		srv.Close()
		stop()
		if err := <-stopped; err != nil {
			t.Error(err)
		}
	})
	return &client{t: t, url: srv.URL}, pool
}

// do sends a request, checks its status and decodes the answer into out,
// unless it is nil. It returns the answer's text.
// rawBody is a body sent as it is, not as JSON.
type rawBody string

// raw is do with a body that isn't JSON, like a file.
func (c *client) raw(method, path, body string, status int, out any) string {
	c.t.Helper()
	return c.do(method, path, rawBody(body), status, out)
}

func (c *client) do(method, path string, in any, status int, out any) string {
	c.t.Helper()
	var body io.Reader
	if raw, ok := in.(rawBody); ok {
		body = strings.NewReader(string(raw))
	} else if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			c.t.Fatal(err)
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.url+path, body)
	if err != nil {
		c.t.Fatal(err)
	}
	if c.cookie != "" {
		req.Header.Set("Cookie", c.cookie)
	}
	for k, v := range c.header {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	text, err := io.ReadAll(resp.Body)
	if err != nil {
		c.t.Fatal(err)
	}
	if resp.StatusCode != status {
		c.t.Errorf("%s %s = %d %s, want %d", method, path, resp.StatusCode, text, status)
	}
	if out != nil {
		if err := json.Unmarshal(text, out); err != nil {
			c.t.Fatalf("%s %s: %v in %s", method, path, err, text)
		}
	}
	for _, cookie := range resp.Cookies() {
		if cookie.Name == cookieName {
			c.cookie = cookie.Name + "=" + cookie.Value
			secure := strings.HasPrefix(c.header["Origin"], "https://")
			if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Secure != secure {
				c.t.Errorf("cookie = %+v", cookie)
			}
		}
	}
	return string(text)
}

func (c *client) login() {
	c.t.Helper()
	c.do("POST", "/api/login", map[string]string{"email": "joao@EXAMPLE.com", "password": password}, 200, nil)
}

type object = map[string]any

func TestLogin(t *testing.T) {
	c, pool := setup(t)
	wrong := c.do("POST", "/api/login", object{"email": "joao@example.com", "password": "wrong"}, 401, nil)
	unknown := c.do("POST", "/api/login", object{"email": "x@example.com", "password": password}, 401, nil)
	if wrong != unknown {
		t.Errorf("the answer tells which emails exist: %s, %s", wrong, unknown)
	}
	if c.cookie != "" {
		t.Errorf("failed logins gave the cookie %s", c.cookie)
	}

	c.login()
	var me struct{ Email, Name string }
	c.do("GET", "/api/me", nil, 200, &me)
	if me.Email != "joao@example.com" || me.Name != "Joao" {
		t.Errorf("me = %+v", me)
	}
	var leaked bool
	token := strings.TrimPrefix(c.cookie, cookieName+"=")
	err := pool.QueryRow(ctx, "SELECT EXISTS (SELECT FROM user_sessions WHERE token_hash = $1)", []byte(token)).Scan(&leaked)
	if err != nil || leaked {
		t.Errorf("the token itself is in the database: %v, %v", leaked, err)
	}

	// After logging out, the old cookie is useless.
	old := *c
	c.do("POST", "/api/logout", nil, 204, nil)
	old.do("GET", "/api/me", nil, 401, nil)

	// So is it after a new password, or once it expires.
	c.login()
	if err := SaveUser(ctx, pool, "joao@example.com", "Joao", "short"); err == nil {
		t.Error("a short password was accepted")
	}
	c.do("GET", "/api/me", nil, 200, nil)
	if err := SaveUser(ctx, pool, "joao@example.com", "Joao", password); err != nil {
		t.Fatal(err)
	}
	c.do("GET", "/api/me", nil, 401, nil)
	c.header = map[string]string{"Origin": strings.Replace(c.url, "http://", "https://", 1), "X-Forwarded-Proto": "http"}
	c.login()
	if _, err := pool.Exec(ctx, "UPDATE user_sessions SET expires_at = now()"); err != nil {
		t.Fatal(err)
	}
	c.do("GET", "/api/me", nil, 401, nil)
}

func TestLoginLimit(t *testing.T) {
	c, _ := setup(t)
	const attempts = 20
	statuses := make(chan int, attempts)
	for range attempts {
		go func() {
			resp, err := http.Post(c.url+"/api/login", "application/json", strings.NewReader(`{"email":"x","password":"x"}`))
			if err != nil {
				statuses <- 0
				return
			}
			resp.Body.Close()
			statuses <- resp.StatusCode
		}()
	}
	count := map[int]int{}
	for range attempts {
		count[<-statuses]++
	}
	// An address has 10 wrong ones in a quarter of an hour.
	if count[401] != triesPerAddress || count[429] != attempts-triesPerAddress {
		t.Errorf("statuses = %v, want %d attempts allowed", count, triesPerAddress)
	}
}

func TestNeedsLogin(t *testing.T) {
	c, _ := setup(t)
	for _, cookie := range []string{"", cookieName + "=", cookieName + "=made-up"} {
		c.cookie = cookie
		for _, route := range []string{
			"POST /api/logout", "GET /api/me", "PUT /api/me/password", "POST /api/me/two-step", "PUT /api/me/two-step",
			"POST /api/me/two-step/off", "GET /api/users", "POST /api/users", "PUT /api/users/x", "POST /api/users/x/password",
			"DELETE /api/users/x/two-step", "DELETE /api/users/x/sessions", "GET /api/logins",
			"GET /api/events", "GET /api/event-types", "POST /api/events", "POST /api/events/1/retry",
			"GET /api/agents", "POST /api/agents", "PUT /api/agents/x", "DELETE /api/agents/x", "POST /api/agents/x/new-session",
			"GET /api/agents/x/memory", "PUT /api/agents/x/cards",
			"GET /api/provider-kinds", "GET /api/providers", "POST /api/providers", "PUT /api/providers/fake",
			"DELETE /api/providers/fake", "GET /api/providers/fake/models", "POST /api/providers/fake/login",
			"GET /api/providers/fake/login", "DELETE /api/providers/fake/login",
			"GET /api/engine-kinds", "GET /api/engines", "POST /api/engines", "PUT /api/engines/x", "DELETE /api/engines/x",
			"GET /api/crons", "POST /api/crons", "PUT /api/crons/x", "DELETE /api/crons/x", "POST /api/crons/x/run",
			"GET /api/sentinels", "POST /api/sentinels", "POST /api/sentinels/test", "PUT /api/sentinels/x",
			"DELETE /api/sentinels/x", "DELETE /api/sentinels/x/state", "GET /api/files", "GET /api/files/files/a", "PUT /api/files/files/a",
			"DELETE /api/files/files/a",
			"GET /api/environments", "POST /api/environments", "PUT /api/environments/x", "DELETE /api/environments/x",
			"POST /api/environments/x/test",
			"GET /api/wallets", "POST /api/wallets", "PUT /api/wallets/x", "DELETE /api/wallets/x", "PUT /api/wallets/x/secrets/X", "DELETE /api/wallets/x/secrets/X",
			"GET /api/tokens", "POST /api/tokens", "DELETE /api/tokens/1",
			"GET /api/webhooks", "POST /api/webhooks", "PUT /api/webhooks/x", "DELETE /api/webhooks/x", "POST /api/webhooks/x/test",
			"GET /api/usage", "GET /api/me/push", "PUT /api/me/push", "DELETE /api/me/push", "POST /api/me/push/test", "GET /ws",
		} {
			method, path, _ := strings.Cut(route, " ")
			c.do(method, path, object{}, 401, nil)
		}
	}
	c.do("GET", "/api/nothing", nil, 404, nil)
}

func TestOtherSites(t *testing.T) {
	c, _ := setup(t)
	c.login()
	event := object{"event_type": "x"}
	c.header = map[string]string{"Origin": "https://evil.example"}
	c.do("POST", "/api/events", event, 403, nil)
	c.header = map[string]string{"Sec-Fetch-Site": "cross-site"}
	c.do("POST", "/api/events", event, 403, nil)
	c.header = map[string]string{"Origin": c.url, "Sec-Fetch-Site": "same-origin"}
	c.do("POST", "/api/events", event, 200, nil)

	_, resp, err := websocket.Dial(ctx, c.url+"/ws", &websocket.DialOptions{
		HTTPHeader: http.Header{"Cookie": {c.cookie}, "Origin": {"https://evil.example"}},
	})
	if err == nil || resp == nil || resp.StatusCode != 403 {
		t.Errorf("live events for another site: %v", err)
	}
}

func agentBody(changes object) object {
	body := object{"name": "Ana", "prompt": "p", "engine_slug": "fake-echo", "event_types": []string{}}
	for k, v := range changes {
		body[k] = v
	}
	return body
}

func TestAgents(t *testing.T) {
	c, pool := setup(t)
	c.login()
	c.do("POST", "/api/agents", agentBody(object{"slug": "ana", "event_types": []string{"b.*", "a"}}), 200, nil)
	var soul struct{ Content, Author string }
	c.do("GET", "/api/files/memory/ana/SOUL.md", nil, 200, &soul)
	if soul.Author != "nexus" || soul.Content == "" {
		t.Errorf("SOUL.md = %+v", soul)
	}

	for _, tt := range []struct {
		changes object
		status  int
	}{
		{object{"slug": "ana"}, 409},
		{object{"slug": "Not Valid"}, 400},
		{object{"slug": "x", "engine_slug": "nope"}, 400},
		{object{"slug": "x", "provider_slug": "fake"}, 400}, // the model is its engine's now
		{object{"slug": "x", "workdir": "a\nb"}, 400},
		{object{"slug": "x", "environment_slug": "nope"}, 400},
		{object{"slug": "x", "event_types": []string{"Not Valid"}}, 400},
		{object{"slug": "x", "event_types": []string{"**."}}, 400},
		{object{"slug": "x", "name": "a\x00b"}, 400},
		{object{"slug": "x", "unknown": 1}, 400},
	} {
		c.do("POST", "/api/agents", agentBody(tt.changes), tt.status, nil)
	}

	var one struct {
		Slug       string
		Prompt     string
		EventTypes []string `json:"event_types"`
	}
	c.do("PUT", "/api/agents/ana/event-types", object{"event_types": []string{"a", "account.*.email", "a"}}, 200, nil)
	c.do("PUT", "/api/agents/ana/event-types", object{"event_types": []string{"Not Valid"}}, 400, nil)
	c.do("PUT", "/api/agents/nobody/event-types", object{"event_types": []string{"a"}}, 404, nil)
	c.do("GET", "/api/agents/ana", nil, 200, &one)
	if one.Slug != "ana" || one.Prompt == "" || strings.Join(one.EventTypes, ",") != "a,account.*.email" {
		t.Errorf("GET /api/agents/ana = %+v", one)
	}
	c.do("GET", "/api/agents/nobody", nil, 404, nil)
	c.do("PUT", "/api/agents/ana/event-types", object{"event_types": []string{"b.*", "a"}}, 200, nil)

	list := func() []db.ListAgentsRow {
		t.Helper()
		var agents []db.ListAgentsRow
		c.do("GET", "/api/agents", nil, 200, &agents)
		return agents
	}
	agents := list()
	if len(agents) != 1 || !agents[0].Enabled || !slices.Equal(agents[0].EventTypes, []string{"a", "b.*"}) {
		t.Fatalf("agents = %+v, want only ana", agents)
	}

	c.do("PUT", "/api/agents/ana", agentBody(object{"name": "Ana 2", "enabled": false, "event_types": []string{"b", "c"}}), 200, nil)
	if a := list()[0]; a.Name != "Ana 2" || a.Enabled || !slices.Equal(a.EventTypes, []string{"b", "c"}) {
		t.Errorf("after the update: %+v", a)
	}
	for _, none := range []any{[]string{}, nil} {
		c.do("PUT", "/api/agents/ana", agentBody(object{"event_types": []string{"b"}}), 200, nil)
		c.do("PUT", "/api/agents/ana", agentBody(object{"event_types": none}), 200, nil)
		if a := list()[0]; len(a.EventTypes) != 0 {
			t.Errorf("event_types %v left %v", none, a.EventTypes)
		}
	}
	c.do("PUT", "/api/agents/nobody", agentBody(nil), 404, nil)

	q := db.New(pool)
	_, err := q.CreateSession(ctx, db.CreateSessionParams{AgentSlug: "ana", ProviderSlug: "fake"})
	if err != nil {
		t.Fatal(err)
	}
	c.do("POST", "/api/agents/ana/new-session", nil, 204, nil)
	if _, err := q.OpenSession(ctx, "ana"); err == nil {
		t.Error("the session is still open")
	}
}

func TestEvents(t *testing.T) {
	c, pool := setup(t)
	c.login()
	c.do("POST", "/api/agents", agentBody(object{"slug": "ana", "event_types": []string{"order.new"}}), 200, nil)

	var e db.EventFeed
	c.do("POST", "/api/events", object{"event_type": "order.new", "context": "order 7"}, 200, &e)
	if e.Source != "user" || e.Context != "order 7" || !strings.Contains(string(e.Deliveries), `"ana"`) {
		t.Errorf("event = %+v", e)
	}
	c.do("POST", "/api/events", object{"event_type": "other"}, 200, nil)
	c.do("POST", "/api/events", object{"event_type": "other", "agents": []string{"ana"}}, 200, nil)
	c.do("POST", "/api/events", object{"event_type": "other", "agents": []string{"ana", "nobody"}}, 400, nil)
	c.do("POST", "/api/events", object{"event_type": "x", "agent": "ana"}, 400, nil) // the old name
	c.do("POST", "/api/events", object{"event_type": "Not Valid"}, 400, nil)
	c.do("POST", "/api/events", object{"event_type": "x", "source": "cron:x"}, 400, nil)
	if _, err := db.New(pool).CreateEvent(ctx, db.CreateEventParams{EventType: "agent.reply", Source: "agent:ana"}); err != nil {
		t.Fatal(err)
	}

	var all []db.EventFeed
	c.do("GET", "/api/events", nil, 200, &all)
	var ids []string
	for _, e := range all {
		ids = append(ids, e.ID)
	}
	if len(all) != 4 || !slices.IsSortedFunc(all, func(a, b db.EventFeed) int { return int(b.Seq - a.Seq) }) {
		t.Fatalf("events = %+v, want 4, newest first", all)
	}
	for query, want := range map[string][]string{
		"type=order.new":                  {ids[3]},
		"status=done":                     {ids[0], ids[2]},
		"agent=ana":                       {ids[0], ids[1], ids[3]},
		"agent=ana&status=new&type=other": {ids[1]},
		"type=order.new&type=agent.reply": {ids[0], ids[3]},
		"before=" + ids[1]:                {ids[2], ids[3]},
		"type=ord*.n*w&type=agent.*":      {ids[0], ids[3]},
		"type=none":                       {},
	} {
		var events []db.EventFeed
		c.do("GET", "/api/events?"+query, nil, 200, &events)
		got := []string{}
		for _, e := range events {
			got = append(got, e.ID)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s = %v, want %v", query, got, want)
		}
	}
	var types []string
	c.do("GET", "/api/event-types", nil, 200, &types)
	if !slices.Equal(types, []string{"agent.reply", "order.new", "other"}) {
		t.Errorf("event types = %v", types)
	}

	q := db.New(pool)
	reason := "failed"
	set := func(status string) {
		t.Helper()
		if _, err := q.SetDelivery(ctx, db.SetDeliveryParams{EventID: e.ID, Agent: "ana", Status: status, Reason: &reason}); err != nil {
			t.Fatal(err)
		}
	}
	retry := "/api/events/" + e.ID + "/retry"
	set("pending")
	c.do("POST", retry, object{"agent": "ana"}, 204, nil)
	e, err := q.GetEvent(ctx, e.ID)
	if err != nil {
		t.Fatal(err)
	}
	if e.Status != "new" || strings.Contains(string(e.Deliveries), reason) {
		t.Errorf("after trying again: %s, %s", e.Status, e.Deliveries)
	}
	set("done")
	c.do("POST", retry, object{"agent": "ana"}, 404, nil)
	c.do("POST", retry, object{"agent": "nobody"}, 404, nil)
	c.do("POST", "/api/events/x/retry", object{"agent": "ana"}, 404, nil)
}

func TestCrons(t *testing.T) {
	c, _ := setup(t)
	c.login()
	c.do("POST", "/api/agents", agentBody(object{"slug": "ana", "event_types": []string{"day.*"}}), 200, nil)
	body := func(changes object) object {
		b := object{"name": "Daily", "description": "Sum up the day.", "expression": "0 18 * * 1-5", "event_type": "day.end"}
		for k, v := range changes {
			b[k] = v
		}
		return b
	}
	c.do("POST", "/api/crons", body(object{"slug": "daily"}), 204, nil)
	for _, tt := range []struct {
		changes object
		status  int
	}{
		{object{"slug": "daily"}, 409},
		{object{"slug": "Not Valid"}, 400},
		{object{"slug": "x", "event_type": "Not Valid"}, 400},
		{object{"slug": "x", "event_type": "day.*"}, 400},
		{object{"slug": "x", "event_type": ""}, 400},
		{object{"slug": "x", "expression": "every day"}, 400},
		{object{"slug": "x", "expression": "@every 1s"}, 400},
		{object{"slug": "x", "expression": "TZ=UTC"}, 400},
		{object{"slug": "x", "expression": ""}, 400},
	} {
		c.do("POST", "/api/crons", body(tt.changes), tt.status, nil)
	}

	type cron struct {
		Slug      string
		Enabled   bool
		LastRunAt *time.Time `json:"last_run_at"`
		NextRunAt *time.Time `json:"next_run_at"`
	}
	list := func() (crons []cron) {
		t.Helper()
		c.do("GET", "/api/crons", nil, 200, &crons)
		return crons
	}
	if l := list(); len(l) != 1 || !l[0].Enabled || l[0].LastRunAt != nil || l[0].NextRunAt == nil || l[0].NextRunAt.Hour() != 18 {
		t.Fatalf("crons = %+v", l)
	}
	c.do("PUT", "/api/crons/daily", body(object{"enabled": false}), 204, nil)
	if l := list(); l[0].Enabled || l[0].NextRunAt != nil {
		t.Errorf("turned off: %+v", l[0])
	}
	c.do("PUT", "/api/crons/daily", body(object{"enabled": true, "expression": "nope"}), 400, nil)
	c.do("PUT", "/api/crons/nobody", body(object{"enabled": true}), 404, nil)

	c.do("POST", "/api/crons/daily/run", nil, 204, nil) // even if it is off
	c.do("POST", "/api/crons/nobody/run", nil, 404, nil)
	var events []db.EventFeed
	c.do("GET", "/api/events?type=day.end", nil, 200, &events)
	if len(events) != 1 || events[0].Source != "cron:daily" || events[0].Context != "Sum up the day." ||
		!strings.Contains(string(events[0].Deliveries), `"ana"`) || list()[0].LastRunAt == nil {
		t.Errorf("events = %+v, cron = %+v", events, list()[0])
	}
	c.do("DELETE", "/api/crons/daily", nil, 204, nil)
	c.do("DELETE", "/api/crons/daily", nil, 404, nil)
}

func TestSentinels(t *testing.T) {
	c, pool := setup(t)
	c.login()
	c.do("POST", "/api/wallets", object{"slug": "loja", "name": "Loja"}, 204, nil)
	c.do("POST", "/api/wallets", object{"slug": "outra", "name": "Outra"}, 204, nil)
	c.do("PUT", "/api/wallets/loja/secrets/KEY", object{"value": "k1"}, 204, nil)
	body := func(changes object) object {
		b := object{"name": "Site", "description": "Watches it.", "code": `export default ({ event }) => event.context`,
			"fires": "change", "secrets": []string{"loja/KEY"}, "event_types": []string{"tick", "cron.*"}}
		for k, v := range changes {
			b[k] = v
		}
		return b
	}
	c.do("POST", "/api/sentinels", body(object{"slug": "site"}), 204, nil)
	for _, tt := range []struct {
		changes object
		status  int
	}{
		{object{"slug": "site"}, 409},
		{object{"slug": "Not Valid"}, 400},
		{object{"slug": "x", "name": ""}, 400},
		{object{"slug": "x", "fires": "never"}, 400},
		{object{"slug": "x", "event_types": []string{"**."}}, 400},
		{object{"slug": "x", "event_type": "Bad Type"}, 400},
		{object{"slug": "x", "secrets": []string{"KEY"}}, 400},
		{object{"slug": "x", "secrets": []string{"loja/KEY", "outra/KEY"}}, 400},
	} {
		c.do("POST", "/api/sentinels", body(tt.changes), tt.status, nil)
	}
	type sentinel struct {
		db.Sentinel
		EventTypes []string `json:"event_types"`
	}
	list := func() (l []sentinel) {
		t.Helper()
		c.do("GET", "/api/sentinels", nil, 200, &l)
		return l
	}
	if l := list(); len(l) != 1 || !l[0].Enabled || l[0].Fires != "change" || l[0].EventType != "sentinel.site" || !slices.Equal(l[0].EventTypes, []string{"cron.*", "tick"}) ||
		!slices.Equal(l[0].Secrets, []string{"loja/KEY"}) || l[0].LastOutput != nil {
		t.Fatalf("sentinels = %+v", l)
	}

	// Events go to it, and it can be told to try again.
	var e struct{ ID string }
	c.do("POST", "/api/events", object{"event_type": "cron.daily", "context": "x"}, 200, &e)
	if _, err := pool.Exec(ctx, "UPDATE sentinel_deliveries SET status = 'pending'"); err != nil {
		t.Fatal(err)
	}
	c.do("POST", "/api/events/"+e.ID+"/retry", object{"agent": "sentinel:site"}, 204, nil)
	c.do("POST", "/api/events/"+e.ID+"/retry", object{"agent": "sentinel:nope"}, 404, nil)
	var status string
	if err := pool.QueryRow(ctx, "SELECT status FROM sentinel_deliveries").Scan(&status); err != nil || status != "new" {
		t.Errorf("after retry: %s, %v", status, err)
	}

	c.do("PUT", "/api/sentinels/site", body(object{"enabled": false, "fires": "output", "event_types": []string{"tick"}, "secrets": nil, "event_type": "site.down"}), 204, nil)
	if l := list(); l[0].Enabled || l[0].Fires != "output" || l[0].EventType != "site.down" || !slices.Equal(l[0].EventTypes, []string{"tick"}) || len(l[0].Secrets) != 0 {
		t.Errorf("after saving: %+v", l)
	}
	c.do("PUT", "/api/sentinels/nope", body(nil), 404, nil)
	if _, err := pool.Exec(ctx, "UPDATE sentinels SET last_output = 'x'"); err != nil {
		t.Fatal(err)
	}
	c.do("DELETE", "/api/sentinels/site/state", nil, 204, nil)
	if l := list(); l[0].LastOutput != nil {
		t.Errorf("not forgotten: %+v", l)
	}
	c.do("DELETE", "/api/sentinels/nope/state", nil, 404, nil)

	if out, err := exec.Command(testDeno.Path, "--version").CombinedOutput(); err == nil {
		var result struct{ Output, Log, Error string }
		code := `export default ({ event, last, secrets }) => { console.log("hi"); return [event.type, last, secrets.KEY] }`
		c.do("POST", "/api/sentinels/test", object{"code": code, "secrets": []string{"loja/KEY"}}, 200, &result)
		if result != (struct{ Output, Log, Error string }{`["test",null,"k1"]`, "hi\n", ""}) {
			t.Errorf("test = %+v", result)
		}
		pool.Exec(ctx, "UPDATE sentinels SET last_output = 'before'")
		c.do("POST", "/api/sentinels/test", object{"slug": "site", "code": code}, 200, &result)
		if result.Output != `["test","before",null]` {
			t.Errorf("test = %+v", result)
		}
		c.do("POST", "/api/sentinels/test", object{"code": `export default () => { throw new Error("down") }`}, 200, &result)
		if !strings.HasPrefix(result.Error, "Error: down") {
			t.Errorf("test = %+v", result)
		}
	} else {
		t.Logf("no Deno, so not testing scripts: %v %s", err, out)
	}

	c.do("DELETE", "/api/sentinels/site", nil, 204, nil)
	c.do("DELETE", "/api/sentinels/site", nil, 404, nil)
}

func TestFiles(t *testing.T) {
	c, _ := setup(t)
	c.login()
	for query, want := range map[string]string{
		"":                   `{"folders":["files/","memory/"],"files":[],"more":false}`,
		"?dir=memory/":       `{"folders":["memory/velha/"],"files":[],"more":false}`,
		"?dir=memory/velha/": `{"folders":[],"files":[{"path":"memory/velha/x","size":3,"modified":"T"}],"more":false}`,
		"?dir=none/":         `{"folders":[],"files":[],"more":false}`,
	} {
		got := strings.TrimSpace(c.do("GET", "/api/files"+query, nil, 200, nil))
		got = regexp.MustCompile(`"modified":"[^"]+"`).ReplaceAllString(got, `"modified":"T"`)
		if got != want {
			t.Errorf("%s = %s, want %s", query, got, want)
		}
	}
	c.do("GET", "/api/files?dir=shared", nil, 400, nil)
	var f struct{ Content, Author string }
	c.do("GET", "/api/files/files/a%20b.md", nil, 200, &f)
	if f.Content != "olá" || f.Author != "ana" {
		t.Errorf("file = %+v", f)
	}
	c.do("GET", "/api/files/files/none", nil, 404, nil)
	c.do("GET", "/api/files/files/binary", nil, 400, nil)

	// People write anywhere, but only over the version they read.
	var v struct{ Version string }
	c.do("PUT", "/api/files/memory/ana/SOUL.md", object{"content": "Calm."}, 200, &v)
	c.do("PUT", "/api/files/memory/ana/SOUL.md", object{"content": "Again."}, 409, nil)
	c.do("PUT", "/api/files/memory/ana/SOUL.md", object{"content": "Calmer.", "version": v.Version}, 200, nil)
	c.do("PUT", "/api/files/memory/ana/SOUL.md", object{"content": "Old.", "version": v.Version}, 409, nil)
	c.do("PUT", "/api/files/a%5Cb", object{"content": "x"}, 400, nil)
	c.do("PUT", "/api/files/memory/ana/gone", object{"content": "x"}, 200, nil)
	c.do("DELETE", "/api/files/memory/ana/gone", nil, 204, nil)
	c.do("DELETE", "/api/files/memory/ana/gone", nil, 404, nil)
	c.do("GET", "/api/files/memory/ana/gone", nil, 404, nil)
	c.do("GET", "/api/files/memory/ana/SOUL.md", nil, 200, &f)
	if f.Content != "Calmer." || f.Author != "user" {
		t.Errorf("written file = %+v", f)
	}

	// Media is sent as it is, up to the most a file may have.
	png := "\x89PNG\r\n\x1a\n" + strings.Repeat("\x00", 2<<20) // more than a body of JSON may have
	var up struct {
		Path string
		Size int
	}
	c.raw("PUT", "/api/uploads/files/skills/vfx/ref/a.png", png, 200, &up)
	if got := c.do("GET", "/api/files/files/skills/vfx/ref/a.png?raw", nil, 200, nil); up.Path != "files/skills/vfx/ref/a.png" || up.Size != len(png) || got != png {
		t.Errorf("uploaded %+v, read %d bytes", up, len(got))
	}
	c.raw("PUT", "/api/uploads/files/skills/vfx/ref/a.png", "\x89PNG again", 200, nil)
	c.raw("PUT", "/api/uploads/files/skills/vfx/ref/empty.png", "", 400, nil)
	c.raw("PUT", "/api/uploads/big.bin", strings.Repeat("x", files.MaxMedia+1), 413, nil)
	c.raw("PUT", "/api/uploads/a%5Cb", "abc", 400, nil)

	// A larger one goes in parts.
	large := strings.Repeat("0123456789abcdef", files.MaxMedia/16) + "the end"
	const film = "/api/uploads/files/dnp/A%C3%A7%C3%A3o%201.mp4"
	var begun struct {
		Upload   string
		PartSize int `json:"part_size"`
	}
	c.do("POST", film, object{"size": int64(files.MaxUpload) + 1}, 400, nil)
	c.do("POST", film, object{"size": len(large)}, 200, &begun)
	query := "?upload=" + begun.Upload + "&part="
	c.raw("PUT", film+query+"2", large[begun.PartSize:], 200, nil)
	c.do("POST", film, object{"upload": begun.Upload, "size": len(large)}, 400, nil)
	c.raw("PUT", film+query+"x", "abc", 400, nil)
	c.raw("PUT", film+query+"1", large[:begun.PartSize+1], 400, nil)
	c.raw("PUT", film+query+"1", large[:begun.PartSize], 200, nil)
	c.do("GET", "/api/files/files/dnp/A%C3%A7%C3%A3o%201.mp4?raw", nil, 404, nil)
	c.do("POST", film, object{"upload": begun.Upload, "size": len(large)}, 200, &up)
	if got := c.do("GET", "/api/files/files/dnp/A%C3%A7%C3%A3o%201.mp4?raw", nil, 200, nil); up.Size != len(large) || got != large {
		t.Errorf("sent in parts %+v, read %d bytes", up, len(got))
	}
	c.raw("PUT", film+query+"1", "abc", 404, nil)
	c.do("POST", film, object{"size": 3}, 200, &begun)
	c.do("DELETE", film+"?upload="+begun.Upload, nil, 204, nil)
	c.do("DELETE", film+"?upload="+begun.Upload, nil, 404, nil)

	// A file of any kind moves as it is, to a path that has none.
	var moved struct{ Path string }
	c.do("POST", "/api/file-moves", object{"from": "files/binary", "to": "files/tmp/old/binary"}, 200, &moved)
	c.do("GET", "/api/files/files/binary?raw", nil, 404, nil)
	if got := c.do("GET", "/api/files/files/tmp/old/binary?raw", nil, 200, nil); moved.Path != "files/tmp/old/binary" || got == "" {
		t.Errorf("moved to %q, with %q", moved.Path, got)
	}
	c.do("POST", "/api/file-moves", object{"from": "files/a b.md", "to": "files/tmp/old/a.md"}, 200, nil)
	c.do("GET", "/api/files/files/tmp/old/a.md", nil, 200, &f)
	if f.Content != "olá" || f.Author != "ana" {
		t.Errorf("moved file = %+v", f)
	}
	c.do("POST", "/api/file-moves", object{"from": "memory/ana/SOUL.md", "to": "files/tmp/old/a.md"}, 400, nil)
	c.do("POST", "/api/file-moves", object{"from": "files/none", "to": "files/tmp/old/none"}, 404, nil)
	c.do("POST", "/api/file-moves", object{"from": "memory/ana/SOUL.md", "to": "../x"}, 400, nil)
	c.do("GET", "/api/files/memory/ana/SOUL.md", nil, 200, nil)
}

func TestConnections(t *testing.T) {
	server := sshtest.New(t, "pw")
	c, pool := setup(t)
	c.login()
	c.do("POST", "/api/agents", agentBody(object{"slug": "ana"}), 200, nil)
	c.do("POST", "/api/agents", agentBody(object{"slug": "bia"}), 200, nil)
	config := object{"host": server.Host, "port": server.Port, "user": "ana", "auth": "key"}
	body := func(changes object) object {
		b := object{"name": "Box", "config": config, "agents": []string{"ana"}}
		for k, v := range changes {
			b[k] = v
		}
		return b
	}
	answers := c.do("POST", "/api/environments", body(object{"slug": "box", "kind": "ssh"}), 204, nil)
	for _, tt := range []struct {
		changes object
		status  int
	}{
		{object{"slug": "box", "kind": "ssh"}, 409},
		{object{"slug": "x", "kind": "ftp"}, 400},
		{object{"slug": "Not Valid", "kind": "ssh"}, 400},
		{object{"slug": "x", "kind": "ssh", "agents": []string{"nobody"}}, 400},
		{object{"slug": "x", "kind": "ssh", "config": object{"host": "h", "user": "u", "auth": "password"}}, 400},
		{object{"slug": "x", "kind": "ssh", "name": ""}, 400},
	} {
		c.do("POST", "/api/environments", body(tt.changes), tt.status, nil)
	}

	type info struct {
		PublicKey   string `json:"public_key"`
		Fingerprint string
	}
	type conn struct {
		Slug    string
		Enabled bool
		Info    info
		Agents  []string
		All     bool `json:"all_agents"`
	}
	list := func() (l []conn) {
		t.Helper()
		answers += c.do("GET", "/api/environments", nil, 200, &l)
		return l
	}
	l := list()
	if len(l) != 1 || !l[0].Enabled || !strings.HasPrefix(l[0].Info.PublicKey, "ssh-ed25519 ") || !slices.Equal(l[0].Agents, []string{"ana"}) {
		t.Fatalf("connections = %+v", l)
	}
	var result struct {
		OK     bool
		Result string
	}
	answers += c.do("POST", "/api/environments/box/test", nil, 200, &result)
	if result.OK || !strings.Contains(result.Result, "unable to authenticate") {
		t.Errorf("before the server has the key: %+v", result)
	}
	server.Allow(t, l[0].Info.PublicKey)
	answers += c.do("POST", "/api/environments/box/test", nil, 200, &result)
	if !result.OK || !strings.Contains(result.Result, "ran: echo connected") || list()[0].Info.Fingerprint == "" {
		t.Errorf("test = %+v, connections = %+v", result, list())
	}

	// What it uses: read once for who asks together, with its history.
	var usage struct {
		At  string
		Now struct {
			Host         string
			CPUs         int
			Memory, Swap int64
			MemoryOf     int64 `json:"memory_of"`
			Disks        []object
		}
		History []struct{ At, Memory int64 }
	}
	c.do("GET", "/api/environments/box/usage", nil, 200, &usage)
	at := usage.At
	c.do("GET", "/api/environments/box/usage", nil, 200, &usage)
	if usage.Now.Host != "box" || usage.Now.CPUs != 4 || usage.Now.Memory != 600<<10 || usage.Now.MemoryOf != 1000<<10 || usage.Now.Disks == nil ||
		len(usage.History) != 1 || usage.History[0].Memory != 600<<10 || usage.At != at {
		t.Errorf("usage = %+v", usage)
	}
	c.do("GET", "/api/environments/nope/usage", nil, 404, nil)

	// Saving keeps the key; agents and the switch change.
	answers += c.do("PUT", "/api/environments/box", body(object{"enabled": false, "agents": []string{"bia"}}), 204, nil)
	if l := list(); l[0].Enabled || !slices.Equal(l[0].Agents, []string{"bia"}) || l[0].Info.PublicKey != list()[0].Info.PublicKey {
		t.Errorf("after saving: %+v", l)
	}
	c.do("GET", "/api/environments/box/usage", nil, 409, nil) // it is off
	answers += c.do("PUT", "/api/environments/box", body(object{"all_agents": true}), 204, nil)
	if l := list(); !l[0].All {
		t.Errorf("for all: %+v", l)
	}
	// An agent works in an environment, in a folder: the environment shows who.
	var placed db.Agent
	c.do("PUT", "/api/agents/ana", agentBody(object{"enabled": true, "environment_slug": "box", "workdir": "~/shop"}), 200, &placed)
	if placed.EnvironmentSlug == nil || *placed.EnvironmentSlug != "box" || placed.Workdir != "~/shop" {
		t.Errorf("placed = %+v", placed)
	}
	c.do("PUT", "/api/agents/ana", agentBody(object{"enabled": true}), 200, &placed) // not given: kept
	if placed.EnvironmentSlug == nil || placed.Workdir != "~/shop" {
		t.Errorf("not given, it changed: %+v", placed)
	}
	var homes []struct {
		Slug  string
		Homes []struct{ Agent, Dir string }
	}
	c.do("GET", "/api/environments", nil, 200, &homes)
	if len(homes[0].Homes) != 1 || homes[0].Homes[0].Agent != "ana" || homes[0].Homes[0].Dir != "~/shop" {
		t.Errorf("homes = %+v", homes)
	}
	c.do("PUT", "/api/agents/ana", agentBody(object{"enabled": true, "environment_slug": "nope"}), 400, nil)
	c.do("PUT", "/api/agents/ana", agentBody(object{"enabled": true, "workdir": "a\nb"}), 400, nil)
	c.do("PUT", "/api/agents/ana", agentBody(object{"enabled": true, "environment_slug": "", "workdir": ""}), 200, &placed)
	if placed.EnvironmentSlug != nil || placed.Workdir != "" {
		t.Errorf("taken out, it stayed: %+v", placed)
	}
	c.do("PUT", "/api/agents/bia", agentBody(object{"enabled": true, "environment_slug": "box"}), 200, nil)

	c.do("PUT", "/api/environments/nope", body(nil), 404, nil)
	c.do("PUT", "/api/environments/box", body(object{"config": object{"host": "h"}}), 400, nil)

	saved, err := db.New(pool).GetConnection(ctx, "box")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(answers, "PRIVATE KEY") || strings.Contains(answers, "secret") || strings.Contains(answers, saved.Secret) {
		t.Errorf("the key came out: %s", answers)
	}
	c.do("POST", "/api/environments/nope/test", nil, 404, nil)
	c.do("DELETE", "/api/environments/box", nil, 204, nil)
	c.do("DELETE", "/api/environments/box", nil, 404, nil)
	if bia, err := db.New(pool).GetAgent(ctx, "bia"); err != nil || bia.EnvironmentSlug != nil {
		t.Errorf("bia still works in a place that is gone: %+v, %v", bia.EnvironmentSlug, err)
	}
}

func TestProviders(t *testing.T) {
	c, pool := setup(t)
	c.login()
	type kind struct {
		Kind    string
		NeedKey bool `json:"need_key"`
		Auth    string
	}
	var kinds []kind
	c.do("GET", "/api/provider-kinds", nil, 200, &kinds)
	if !slices.Contains(kinds, kind{"opencode", true, "token"}) || !slices.Contains(kinds, kind{"anthropic", true, "token"}) ||
		!slices.Contains(kinds, kind{"fake", false, "token"}) || !slices.Contains(kinds, kind{"claude", true, "subscription"}) {
		t.Errorf("kinds = %+v", kinds)
	}
	// A plan needs its token, and lists the names Claude Code takes, without calling anyone.
	c.do("POST", "/api/providers", object{"slug": "plano", "kind": "claude", "name": "Plano", "api_key": " "}, 400, nil)
	c.do("POST", "/api/providers", object{"slug": "plano", "kind": "claude", "name": "Plano", "api_key": "tok"}, 204, nil)
	var plan []struct{ ID string }
	c.do("GET", "/api/providers/plano/models", nil, 200, &plan)
	if len(plan) != 3 || plan[0].ID != "opus" {
		t.Errorf("a plan's models = %+v", plan)
	}
	c.do("DELETE", "/api/providers/plano", nil, 204, nil)

	for _, slug := range []string{"go1", "go2"} {
		c.do("POST", "/api/providers", object{"slug": slug, "kind": "opencode", "name": "Go " + slug, "api_key": " k-" + slug + " "}, 204, nil)
	}
	for _, tt := range []struct {
		body   object
		status int
	}{
		{object{"slug": "go1", "kind": "opencode", "name": "x", "api_key": "k"}, 409},
		{object{"slug": "x", "kind": "nokind", "name": "x", "api_key": "k"}, 400},
		{object{"slug": "x", "kind": "opencode", "name": "x", "api_key": " "}, 400},
		{object{"slug": "x", "kind": "opencode", "name": "", "api_key": "k"}, 400},
		{object{"slug": "Not Valid", "kind": "fake", "name": "x"}, 400},
	} {
		c.do("POST", "/api/providers", tt.body, tt.status, nil)
	}
	c.do("PUT", "/api/providers/go1", object{"name": "Main", "api_key": ""}, 204, nil)
	c.do("PUT", "/api/providers/nope", object{"name": "x"}, 404, nil)
	q := db.New(pool)
	if p, err := q.GetProvider(ctx, "go1"); err != nil || p.Name != "Main" || *p.ApiKey != "k-go1" {
		t.Errorf("go1 = %+v, %v; want renamed with its trimmed key", p, err)
	}

	var models []struct{ ID string }
	c.do("GET", "/api/providers/fake/models", nil, 200, &models)
	if len(models) != 1 || models[0].ID != "echo" {
		t.Errorf("models = %+v", models)
	}
	c.do("GET", "/api/providers/nope/models", nil, 404, nil)

	// In use, it goes too, closing the sessions that used it: the engine on it
	// is unplugged, and so is the agent on a deleted engine.
	c.do("POST", "/api/engines", object{"slug": "big", "kind": "nexus", "name": "Big", "provider_slug": "go2", "model": "m"}, 200, nil)
	c.do("POST", "/api/agents", agentBody(object{"slug": "ana", "engine_slug": "big"}), 200, nil)
	if _, err := q.CreateSession(ctx, db.CreateSessionParams{AgentSlug: "ana", ProviderSlug: "go2"}); err != nil {
		t.Fatal(err)
	}
	c.do("DELETE", "/api/providers/go2", nil, 204, nil)
	c.do("DELETE", "/api/providers/go2", nil, 404, nil)
	if _, err := q.OpenSession(ctx, "ana"); err == nil {
		t.Error("the session of a removed provider is still open")
	}
	if e, err := q.GetEngine(ctx, "big"); err != nil || e.ProviderSlug != nil {
		t.Errorf("the engine of a removed provider = %+v, %v", e.ProviderSlug, err)
	}
	c.do("DELETE", "/api/engines/big", nil, 204, nil)
	c.do("DELETE", "/api/engines/big", nil, 404, nil)
	if a, err := q.GetAgent(ctx, "ana"); err != nil || a.EngineSlug != nil {
		t.Errorf("the agent of a removed engine = %+v, %v", a.EngineSlug, err)
	}
}

// Engines are set up apart from agents, on a provider their kind takes, and
// stay while an agent is on them.
func TestEngines(t *testing.T) {
	c, _ := setup(t)
	c.login()
	var kinds []struct {
		Kind, Name, Note string
		Providers        []string
		Ready            bool
	}
	c.do("GET", "/api/engine-kinds", nil, 200, &kinds)
	if len(kinds) != 5 || kinds[4].Kind != "opencode" || kinds[4].Ready || kinds[1].Kind != "claude" || !slices.Equal(kinds[1].Providers, []string{"anthropic", "claude"}) ||
		kinds[1].Ready || !strings.Contains(kinds[1].Note, "not set up here") ||
		kinds[2].Kind != "codex" || kinds[2].Ready || !strings.Contains(kinds[2].Note, "not set up here") ||
		kinds[3].Kind != "nexus" || !kinds[3].Ready || !slices.Contains(kinds[3].Providers, "anthropic") || !slices.Contains(kinds[3].Providers, "fake") ||
		slices.Contains(kinds[3].Providers, "claude") || slices.Contains(kinds[3].Providers, "openai") || slices.Contains(kinds[3].Providers, "gemini") ||
		kinds[0].Kind != "antigravity" || kinds[0].Ready || !slices.Equal(kinds[0].Providers, []string{"gemini"}) {
		t.Errorf("kinds = %+v", kinds)
	}
	engine := func(changes object) object {
		body := object{"name": "Quick", "provider_slug": "fake", "model": " echo ", "effort": "low", "summary_at": 0}
		for k, v := range changes {
			body[k] = v
		}
		return body
	}
	var e db.Engine
	c.do("POST", "/api/engines", engine(object{"slug": "quick", "kind": "nexus"}), 200, &e)
	if e.Slug != "quick" || e.Kind != "nexus" || e.Model != "echo" || e.Effort != "low" || e.Instructions != "" {
		t.Errorf("created = %+v", e)
	}
	// Instructions of its own, which come before what Nexus says; up to 50000 characters.
	c.do("POST", "/api/engines", engine(object{"slug": "said", "kind": "nexus", "instructions": "  Be brief.\n"}), 200, &e)
	if e.Instructions != "Be brief." {
		t.Errorf("instructions = %q", e.Instructions)
	}
	c.do("PUT", "/api/engines/said", engine(object{"instructions": "Be briefer."}), 200, &e)
	if e.Instructions != "Be briefer." {
		t.Errorf("changed instructions = %q", e.Instructions)
	}
	if text := c.do("PUT", "/api/engines/said", engine(object{"instructions": strings.Repeat("é", 50_001)}), 400, nil); !strings.Contains(text, "up to 50000 characters") {
		t.Errorf("long instructions: %s", text)
	}
	c.do("PUT", "/api/engines/said", engine(object{"instructions": strings.Repeat("é", 50_000)}), 200, nil)
	c.do("DELETE", "/api/engines/said", nil, 204, nil)
	for _, tt := range []struct {
		changes object
		status  int
	}{
		{object{"slug": "quick", "kind": "nexus"}, 409},
		{object{"slug": "x", "kind": "claude"}, 400},
		{object{"slug": "x", "kind": "nexus", "provider_slug": "nope"}, 400},
		{object{"slug": "x", "kind": "nexus", "model": " "}, 400},
		{object{"slug": "x", "kind": "nexus", "name": ""}, 400},
		{object{"slug": "x", "kind": "nexus", "summary_at": 5000}, 400},
		{object{"slug": "Not Valid", "kind": "nexus"}, 400},
		{object{"slug": "x", "kind": "nexus", "unknown": 1}, 400},
	} {
		c.do("POST", "/api/engines", engine(tt.changes), tt.status, nil)
	}
	c.do("PUT", "/api/engines/quick", engine(object{"name": "Slow", "model": "m2", "effort": "", "summary_at": 300_000}), 200, &e)
	if e.Name != "Slow" || e.Model != "m2" || e.Effort != "" || e.SummaryAt != 300_000 || e.Kind != "nexus" {
		t.Errorf("changed = %+v", e)
	}
	c.do("PUT", "/api/engines/quick", engine(object{"summary_at": 5000}), 400, nil)
	c.do("PUT", "/api/engines/quick", engine(object{"provider_slug": "nope"}), 400, nil)
	c.do("PUT", "/api/engines/nope", engine(nil), 404, nil)

	// An agent is on one engine, and shows what that engine is.
	c.do("POST", "/api/agents", agentBody(object{"slug": "ana", "engine_slug": "quick"}), 200, nil)
	var agents []db.ListAgentsRow
	c.do("GET", "/api/agents", nil, 200, &agents)
	if a := agents[0]; orEmpty(a.EngineSlug) != "quick" || orEmpty(a.EngineKind) != "nexus" || orEmpty(a.EngineName) != "Slow" || orEmpty(a.ProviderSlug) != "fake" || orEmpty(a.Model) != "m2" {
		t.Errorf("the agent = %+v", a)
	}
	var engines []db.ListEnginesRow
	c.do("GET", "/api/engines", nil, 200, &engines)
	if len(engines) != 2 || engines[0].Slug != "fake-echo" || len(engines[0].Agents) != 0 || !slices.Equal(engines[1].Agents, []string{"ana"}) {
		t.Errorf("engines = %+v", engines)
	}
	// Unplugged, an engine has no provider, and an agent no engine; plugged
	// again, they are as before. An engine starts plugged.
	c.do("POST", "/api/engines", object{"slug": "loose", "kind": "nexus", "name": "Loose", "provider_slug": "", "model": "m"}, 400, nil)
	c.do("PUT", "/api/engines/quick", engine(object{"provider_slug": ""}), 200, nil)
	c.do("PUT", "/api/agents/ana", agentBody(object{"enabled": true, "engine_slug": ""}), 200, nil)
	c.do("GET", "/api/agents", nil, 200, &agents)
	c.do("GET", "/api/engines", nil, 200, &engines)
	if agents[0].EngineSlug != nil || agents[0].EngineKind != nil || engines[1].ProviderSlug != nil {
		t.Errorf("unplugged: agent %+v, engine %+v", agents[0], engines[1])
	}
	c.do("PUT", "/api/engines/quick", engine(nil), 200, nil)
	c.do("PUT", "/api/agents/ana", agentBody(object{"enabled": true, "engine_slug": "quick"}), 200, nil)
	// Deleted, the engine unplugs the agent on it.
	c.do("DELETE", "/api/engines/quick", nil, 204, nil)
	c.do("GET", "/api/agents", nil, 200, &agents)
	if agents[0].EngineSlug != nil {
		t.Errorf("the agent of a deleted engine = %+v", agents[0])
	}
	c.do("PUT", "/api/agents/ana", agentBody(object{"enabled": true, "engine_slug": "quick"}), 400, nil)
}

// motorUp is a motor that answers how it is, and runs nothing.
type motorUp struct{}

func (motorUp) Health(context.Context) (claude.Versions, error) {
	return claude.Versions{SDK: "0.3.1", Claude: "2.1.9", Codex: "0.177.4", OpenCode: "2.5.1", Antigravity: "1.6.1"}, nil
}

// signedIn are the providers whose plans the fake motor is signed in to.
var signedIn sync.Map

func (motorUp) SignIn(_ context.Context, kind, home string) (claude.SignInCode, error) {
	signedIn.Store(home, false) // a person now types the code, or pastes it back
	if kind == "antigravity" || kind == "claude" {
		return claude.SignInCode{URL: "https://accounts.example/o/oauth2/auth", Paste: true}, nil
	}
	return claude.SignInCode{URL: "https://auth.example/device", Code: "ABCD-12345"}, nil
}

func (m motorUp) PasteCode(ctx context.Context, kind, home, code string) (claude.Account, error) {
	if _, started := signedIn.Load(home); !started || code != "4/0Ab-code" {
		return claude.Account{}, errors.New("agy didn't take the code")
	}
	signedIn.Store(home, true)
	return m.Account(ctx, kind, home)
}

func (motorUp) Account(_ context.Context, kind, home string) (claude.Account, error) {
	in, started := signedIn.Load(home)
	if in == true {
		return claude.Account{SignedIn: true, Status: "Logged in using " + kind}, nil
	}
	return claude.Account{Status: "Not logged in", Signing: started}, nil
}

// Limits are of the account that is signed in, whose week has no models apart.
func (motorUp) Limits(_ context.Context, kind, home string) (claude.Plan, error) {
	if in, _ := signedIn.Load(home); in != true {
		return claude.Plan{}, nil
	}
	if home == "broken" {
		return claude.Plan{}, errors.New("sign in again")
	}
	half, full := 0.5, 1.0
	return claude.Plan{SignedIn: true, Account: kind + "@example.com", Limits: []claude.Limit{
		{Name: "five_hour", Used: &half, ResetsAt: 1800000000}, {Name: "seven_day", Used: &full}}}, nil
}

func (motorUp) SignOut(_ context.Context, _, home string) error {
	signedIn.Delete(home)
	return nil
}

func (motorUp) Models(_ context.Context, kind, home string) ([]claude.Model, error) {
	if kind == "antigravity" {
		if in, _ := signedIn.Load(home); in != true {
			return nil, errors.New("the provider is not signed in to Google")
		}
		return []claude.Model{{ID: "gemini-4-neon", Name: "Gemini 4 Neon", Default: true}}, nil
	}
	return []claude.Model{{ID: "gpt-6.2-sol", Name: "GPT-6.2-Sol", Default: true, Efforts: []string{"low", "high"}}}, nil
}

func (motorUp) Run(context.Context, claude.Start, claude.Shell) (agent.SDKRun, error) {
	return nil, claude.ErrDown
}

// An engine of Codex needs the motor, and runs only on what OpenAI gives for
// it; and OpenAI's key is for no other engine. Its models are the ones the
// motor's Codex lists.
func TestCodexEngines(t *testing.T) {
	c, _ := setup(t)
	c.login()
	c.do("POST", "/api/providers", object{"slug": "oai", "kind": "openai", "name": "OpenAI", "api_key": "sk"}, 204, nil)
	codex := object{"slug": "cdx", "kind": "codex", "name": "Codex", "provider_slug": "oai", "model": "gpt-6.2-sol", "effort": "high", "summary_at": 0}
	if text := c.do("POST", "/api/engines", codex, 400, nil); !strings.Contains(text, "Codex isn't set up here") {
		t.Errorf("without a motor: %s", text)
	}
	if text := c.do("GET", "/api/providers/oai/models", nil, 502, nil); !strings.Contains(text, "Codex isn't set up here") {
		t.Errorf("its models without a motor: %s", text)
	}

	c, _ = setup(t, agent.Motor(motorUp{}))
	c.login()
	c.do("POST", "/api/providers", object{"slug": "oai", "kind": "openai", "name": "OpenAI", "api_key": "sk"}, 204, nil)
	c.do("POST", "/api/providers", object{"slug": "api", "kind": "anthropic", "name": "API", "api_key": "k"}, 204, nil)
	var kinds []struct {
		Kind, Note, Installs string
		Providers            []string
		Ready                bool
	}
	c.do("GET", "/api/engine-kinds", nil, 200, &kinds)
	if k := kinds[2]; k.Kind != "codex" || !k.Ready || k.Note != "Codex 0.177.4" || k.Installs != "" || !slices.Equal(k.Providers, []string{"chatgpt", "openai"}) {
		t.Errorf("kinds = %+v", kinds)
	}
	if slices.Contains(kinds[3].Providers, "openai") || slices.Contains(kinds[1].Providers, "openai") || slices.Contains(kinds[0].Providers, "openai") {
		t.Errorf("OpenAI's key is for another engine: %+v", kinds)
	}
	var models []struct{ ID, Name string }
	if c.do("GET", "/api/providers/oai/models", nil, 200, &models); len(models) != 1 || models[0].ID != "gpt-6.2-sol" || models[0].Name != "GPT-6.2-Sol" {
		t.Errorf("models = %+v", models)
	}
	c.do("POST", "/api/engines", codex, 200, nil)
	codex["slug"], codex["summary_at"] = "cdx-sum", 50_000
	if text := c.do("POST", "/api/engines", codex, 400, nil); !strings.Contains(text, "Codex sums a conversation up by itself") {
		t.Errorf("a Codex engine that sums up: %s", text)
	}
	codex["slug"], codex["summary_at"], codex["provider_slug"] = "cdx-api", 0, "api"
	if text := c.do("POST", "/api/engines", codex, 400, nil); !strings.Contains(text, "it takes [chatgpt openai]") {
		t.Errorf("Codex on another provider: %s", text)
	}
	own := object{"slug": "own", "kind": "nexus", "name": "Own", "provider_slug": "oai", "model": "gpt-6.2-sol"}
	if text := c.do("POST", "/api/engines", own, 400, nil); !strings.Contains(text, "can't use a provider of kind openai") {
		t.Errorf("Nexus's own engine on OpenAI's key: %s", text)
	}
	c.do("POST", "/api/environments", object{"slug": "box", "kind": "ssh", "name": "Box", "agents": []string{},
		"config": object{"host": "192.0.2.1", "user": "ana", "auth": "key"}}, 204, nil)
	if text := c.do("POST", "/api/environments/box/engines/codex", nil, 400, nil); !strings.Contains(text, "needs nothing installed") {
		t.Errorf("installing Codex in an environment: %s", text)
	}
}

// An engine of OpenCode needs the motor, and runs on the providers with a
// key that Nexus's own engine runs on: never a plan, nor OpenAI's key.
func TestOpenCodeEngines(t *testing.T) {
	c, _ := setup(t, agent.Motor(motorUp{}))
	c.login()
	c.do("POST", "/api/providers", object{"slug": "api", "kind": "anthropic", "name": "API", "api_key": "k"}, 204, nil)
	c.do("POST", "/api/providers", object{"slug": "deep", "kind": "deepseek", "name": "DeepSeek", "api_key": "k"}, 204, nil)
	c.do("POST", "/api/providers", object{"slug": "plano", "kind": "claude", "name": "Plano", "api_key": "tok"}, 204, nil)
	c.do("POST", "/api/providers", object{"slug": "oai", "kind": "openai", "name": "OpenAI", "api_key": "sk"}, 204, nil)
	var kinds []struct {
		Kind, Note string
		Providers  []string
		Ready      bool
	}
	c.do("GET", "/api/engine-kinds", nil, 200, &kinds)
	if k := kinds[4]; k.Kind != "opencode" || !k.Ready || k.Note != "OpenCode 2.5.1" || !slices.Equal(k.Providers, []string{"abliteration", "anthropic", "deepseek", "groq", "opencode", "subq"}) {
		t.Errorf("kinds = %+v", kinds)
	}
	engine := object{"slug": "oc", "kind": "opencode", "name": "OpenCode", "provider_slug": "deep", "model": "deepseek-v4", "effort": "high", "summary_at": 0}
	c.do("POST", "/api/engines", engine, 200, nil)
	engine["slug"], engine["provider_slug"] = "oc-api", "api"
	c.do("POST", "/api/engines", engine, 200, nil)
	for _, refused := range []string{"plano", "oai", "fake"} {
		engine["slug"], engine["provider_slug"] = "oc-"+refused, refused
		if text := c.do("POST", "/api/engines", engine, 400, nil); !strings.Contains(text, "an engine of kind opencode can't use a provider of kind") {
			t.Errorf("OpenCode on %s: %s", refused, text)
		}
	}
	engine["slug"], engine["provider_slug"], engine["summary_at"] = "oc-sum", "deep", 50_000
	if text := c.do("POST", "/api/engines", engine, 400, nil); !strings.Contains(text, "OpenCode sums a conversation up by itself") {
		t.Errorf("an OpenCode engine that sums up: %s", text)
	}
	c.do("POST", "/api/environments", object{"slug": "box", "kind": "ssh", "name": "Box", "agents": []string{},
		"config": object{"host": "192.0.2.1", "user": "ana", "auth": "key"}}, 204, nil)
	if text := c.do("POST", "/api/environments/box/engines/opencode", nil, 400, nil); !strings.Contains(text, "needs nothing installed") {
		t.Errorf("installing OpenCode in an environment: %s", text)
	}
}

// A Google AI plan is signed in to by agy, in the motor: the person signs in
// at Google's page and pastes back the code it ends on. Only Antigravity runs
// on it, and its models are what the plan offers.
func TestGeminiSignIn(t *testing.T) {
	c, _ := setup(t, agent.Motor(motorUp{}))
	c.login()
	c.do("POST", "/api/providers", object{"slug": "google", "kind": "gemini", "name": "Meu Gemini"}, 204, nil)
	c.do("POST", "/api/providers", object{"slug": "oai", "kind": "openai", "name": "OpenAI", "api_key": "sk"}, 204, nil)
	t.Cleanup(func() { signedIn.Delete("google") })
	var kinds []struct {
		Kind       string
		NeedKey    bool   `json:"need_key"`
		SignIn     bool   `json:"sign_in"`
		SignInWith string `json:"sign_in_with"`
		Engines    []string
	}
	c.do("GET", "/api/provider-kinds", nil, 200, &kinds)
	for _, k := range kinds {
		if k.Kind == "gemini" && (k.NeedKey || !k.SignIn || k.SignInWith != "Google" || !slices.Equal(k.Engines, []string{"Antigravity"})) {
			t.Errorf("the kind gemini = %+v", k)
		}
		if k.Kind == "chatgpt" && k.SignInWith != "ChatGPT" {
			t.Errorf("the kind chatgpt = %+v", k)
		}
	}
	if text := c.do("GET", "/api/providers/google/models", nil, 502, nil); !strings.Contains(text, "not signed in") {
		t.Errorf("models before a sign-in: %s", text)
	}
	if text := c.do("POST", "/api/providers/google/login/code", object{"code": "4/0Ab-code"}, 502, nil); !strings.Contains(text, "didn't take the code") {
		t.Errorf("a code with no sign-in under way: %s", text)
	}
	var code struct {
		URL   string
		Code  string
		Paste bool
	}
	if c.do("POST", "/api/providers/google/login", nil, 200, &code); !code.Paste || code.Code != "" || !strings.HasPrefix(code.URL, "https://accounts.example/") {
		t.Errorf("the sign-in began with %+v", code)
	}
	c.do("POST", "/api/providers/google/login/code", object{"code": "  "}, 400, nil)
	c.do("POST", "/api/providers/google/login/code", object{"code": "wrong"}, 502, nil)
	var account struct {
		SignedIn bool `json:"signed_in"`
	}
	if c.do("POST", "/api/providers/google/login/code", object{"code": " 4/0Ab-code\n"}, 200, &account); !account.SignedIn {
		t.Errorf("after the code: %+v", account)
	}
	var list []struct {
		Slug      string
		Connected bool
	}
	c.do("GET", "/api/providers", nil, 200, &list)
	for _, p := range list {
		if p.Slug == "google" && !p.Connected {
			t.Error("signed in, the provider isn't connected")
		}
	}
	var models []struct{ ID string }
	if c.do("GET", "/api/providers/google/models", nil, 200, &models); len(models) != 1 || models[0].ID != "gemini-4-neon" {
		t.Errorf("models = %+v", models)
	}
	// Antigravity runs on it, and on nothing else; nothing else runs on it.
	engine := object{"slug": "agy", "kind": "antigravity", "name": "Antigravity", "provider_slug": "google", "model": "gemini-4-neon", "effort": "high", "summary_at": 0}
	c.do("POST", "/api/engines", engine, 200, nil)
	for _, kind := range []string{"claude", "nexus", "codex", "opencode"} {
		engine["slug"], engine["kind"] = "x-"+kind, kind
		if text := c.do("POST", "/api/engines", engine, 400, nil); !strings.Contains(text, "can't use a provider of kind gemini") {
			t.Errorf("an engine of kind %s on a Gemini plan: %s", kind, text)
		}
	}
	engine["slug"], engine["kind"], engine["provider_slug"] = "agy-oai", "antigravity", "oai"
	if text := c.do("POST", "/api/engines", engine, 400, nil); !strings.Contains(text, "an engine of kind antigravity can't use a provider of kind openai") {
		t.Errorf("Antigravity on OpenAI: %s", text)
	}
	var engines []struct {
		Kind  string
		Ready bool
		Note  string
	}
	c.do("GET", "/api/engine-kinds", nil, 200, &engines)
	for _, e := range engines {
		if e.Kind == "antigravity" && (!e.Ready || e.Note != "Antigravity CLI 1.6.1") {
			t.Errorf("the kind antigravity = %+v", e)
		}
	}
	c.do("POST", "/api/environments", object{"slug": "box", "kind": "ssh", "name": "Box", "agents": []string{},
		"config": object{"host": "192.0.2.1", "user": "ana", "auth": "key"}}, 204, nil)
	if text := c.do("POST", "/api/environments/box/engines/antigravity", nil, 400, nil); !strings.Contains(text, "needs nothing installed") {
		t.Errorf("installing Antigravity in an environment: %s", text)
	}
	c.do("DELETE", "/api/providers/google/login", nil, 204, nil)
	if _, in := signedIn.Load("google"); in {
		t.Error("signing out left the sign-in in the motor")
	}
}

// A ChatGPT plan is signed in to by a code, in the motor, and has no key:
// Nexus keeps only whether it is signed in. Only Codex runs on it.
func TestChatGPTSignIn(t *testing.T) {
	c, _ := setup(t)
	c.login()
	c.do("POST", "/api/providers", object{"slug": "plano", "kind": "chatgpt", "name": "Meu ChatGPT", "api_key": "ignored"}, 204, nil)
	if text := c.do("POST", "/api/providers/plano/login", nil, 400, nil); !strings.Contains(text, "isn't set up here") {
		t.Errorf("a sign-in without a motor: %s", text)
	}

	c, pool := setup(t, agent.Motor(motorUp{}))
	c.login()
	c.do("POST", "/api/providers", object{"slug": "plano", "kind": "chatgpt", "name": "Meu ChatGPT", "api_key": "ignored"}, 204, nil)
	c.do("POST", "/api/providers", object{"slug": "oai", "kind": "openai", "name": "OpenAI", "api_key": "sk"}, 204, nil)
	t.Cleanup(func() { signedIn.Delete("plano") })
	connected := func() bool {
		t.Helper()
		var list []struct {
			Slug      string
			Connected bool
		}
		c.do("GET", "/api/providers", nil, 200, &list)
		for _, p := range list {
			if p.Slug == "plano" {
				return p.Connected
			}
		}
		t.Fatal("no provider plano")
		return false
	}
	var kinds []struct {
		Kind    string
		Auth    string
		NeedKey bool `json:"need_key"`
		SignIn  bool `json:"sign_in"`
		Engines []string
	}
	c.do("GET", "/api/provider-kinds", nil, 200, &kinds)
	for _, k := range kinds {
		if k.Kind == "chatgpt" && (k.Auth != "subscription" || k.NeedKey || !k.SignIn || !slices.Equal(k.Engines, []string{"Codex"})) {
			t.Errorf("the kind chatgpt = %+v", k)
		}
		if k.Kind != "chatgpt" && k.Kind != "gemini" && k.SignIn {
			t.Errorf("the kind %s is signed in to", k.Kind)
		}
	}
	if connected() {
		t.Error("a key that was sent made it connected")
	}
	var account struct {
		SignedIn bool `json:"signed_in"`
		Signing  bool
		Status   string
	}
	if c.do("GET", "/api/providers/plano/login", nil, 200, &account); account.SignedIn || account.Signing {
		t.Errorf("before a sign-in: %+v", account)
	}
	var code struct{ URL, Code string }
	if c.do("POST", "/api/providers/plano/login", nil, 200, &code); code.URL != "https://auth.example/device" || code.Code != "ABCD-12345" {
		t.Errorf("the sign-in began with %+v", code)
	}
	if c.do("GET", "/api/providers/plano/login", nil, 200, &account); account.SignedIn || !account.Signing || connected() {
		t.Errorf("while the person types the code: %+v", account)
	}
	signedIn.Store("plano", true) // the person typed it
	if c.do("GET", "/api/providers/plano/login", nil, 200, &account); !account.SignedIn || !connected() {
		t.Errorf("after the code: %+v, connected %v", account, connected())
	}
	// What Nexus keeps is no token, and a key sent later changes nothing.
	var kept string
	if err := pool.QueryRow(ctx, "SELECT api_key FROM providers WHERE slug = 'plano'").Scan(&kept); err != nil || kept != "signed in" {
		t.Errorf("kept %q: %v", kept, err)
	}
	c.do("PUT", "/api/providers/plano", object{"name": "Meu plano", "api_key": "a-key"}, 204, nil)
	if err := pool.QueryRow(ctx, "SELECT api_key FROM providers WHERE slug = 'plano'").Scan(&kept); err != nil || kept != "signed in" {
		t.Errorf("after a key was sent, kept %q: %v", kept, err)
	}
	// Codex runs on it, and nothing else.
	engine := object{"slug": "cdx", "kind": "codex", "name": "Codex", "provider_slug": "plano", "model": "gpt-6.2-sol", "effort": "", "summary_at": 0}
	c.do("POST", "/api/engines", engine, 200, nil)
	for _, kind := range []string{"claude", "nexus"} {
		engine["slug"], engine["kind"] = "x-"+kind, kind
		if text := c.do("POST", "/api/engines", engine, 400, nil); !strings.Contains(text, "can't use a provider of kind chatgpt") {
			t.Errorf("an engine of kind %s on a ChatGPT plan: %s", kind, text)
		}
	}
	var models []struct{ ID string }
	if c.do("GET", "/api/providers/plano/models", nil, 200, &models); len(models) != 1 || models[0].ID != "gpt-6.2-sol" {
		t.Errorf("models = %+v", models)
	}
	// Signed out elsewhere, it is no longer connected; and signing out forgets it.
	signedIn.Store("plano", false)
	if c.do("GET", "/api/providers/plano/login", nil, 200, &account); account.SignedIn || connected() {
		t.Errorf("signed out elsewhere: %+v", account)
	}
	signedIn.Store("plano", true)
	c.do("GET", "/api/providers/plano/login", nil, 200, nil)
	c.do("DELETE", "/api/providers/plano/login", nil, 204, nil)
	if _, still := signedIn.Load("plano"); still || connected() {
		t.Error("signing out left it signed in")
	}
	// A provider with a key has no sign-in.
	for _, route := range []string{"POST", "GET", "DELETE"} {
		if text := c.do(route, "/api/providers/oai/login", nil, 400, nil); !strings.Contains(text, "has a key, not a sign-in") {
			t.Errorf("%s of the sign-in of a key: %s", route, text)
		}
	}
	c.do("GET", "/api/providers/nope/login", nil, 404, nil)
	// Deleted, its sign-in goes with it.
	signedIn.Store("plano", true)
	c.do("DELETE", "/api/engines/cdx", nil, 204, nil)
	c.do("DELETE", "/api/providers/plano", nil, 204, nil)
	if _, still := signedIn.Load("plano"); still {
		t.Error("a deleted provider is still signed in, in the motor")
	}
}

// An engine of the Claude Agent SDK needs the motor, and runs only on a
// Claude plan or on Anthropic's API; and a plan is for no other engine.
func TestClaudeEngines(t *testing.T) {
	c, _ := setup(t)
	c.login()
	c.do("POST", "/api/providers", object{"slug": "plano", "kind": "claude", "name": "Plano", "api_key": "tok"}, 204, nil)
	c.do("POST", "/api/providers", object{"slug": "api", "kind": "anthropic", "name": "API", "api_key": "k"}, 204, nil)
	sdk := object{"slug": "sdk", "kind": "claude", "name": "SDK", "provider_slug": "plano", "model": "opus", "effort": "high", "summary_at": 0}
	if text := c.do("POST", "/api/engines", sdk, 400, nil); !strings.Contains(text, "isn't set up here") {
		t.Errorf("without a motor: %s", text)
	}
	c.do("POST", "/api/environments", object{"slug": "box", "kind": "ssh", "name": "Box", "agents": []string{},
		"config": object{"host": "192.0.2.1", "user": "ana", "auth": "key"}}, 204, nil)
	if text := c.do("POST", "/api/environments/box/engines/claude", nil, 400, nil); !strings.Contains(text, "isn't set up here") {
		t.Errorf("installing the engine without a motor: %s", text)
	}
	own := object{"slug": "own", "kind": "nexus", "name": "Own", "provider_slug": "plano", "model": "opus"}
	if text := c.do("POST", "/api/engines", own, 400, nil); !strings.Contains(text, "can't use a provider of kind claude") {
		t.Errorf("Nexus's own engine on a plan: %s", text)
	}

	c, _ = setup(t, agent.Motor(motorUp{}))
	c.login()
	c.do("POST", "/api/providers", object{"slug": "plano", "kind": "claude", "name": "Plano", "api_key": "tok"}, 204, nil)
	c.do("POST", "/api/providers", object{"slug": "api", "kind": "anthropic", "name": "API", "api_key": "k"}, 204, nil)
	var kinds []struct {
		Kind, Note, Installs string
		Ready                bool
	}
	c.do("GET", "/api/engine-kinds", nil, 200, &kinds)
	if kinds[1].Kind != "claude" || !kinds[1].Ready || kinds[1].Note != "Agent SDK 0.3.1, Claude Code 2.1.9" || kinds[1].Installs != "Claude Code 2.1.9" || kinds[2].Installs != "" || kinds[0].Installs != "" {
		t.Errorf("kinds = %+v", kinds)
	}
	c.do("POST", "/api/engines", sdk, 200, nil)
	sdk["slug"], sdk["provider_slug"] = "sdk-api", "api"
	c.do("POST", "/api/engines", sdk, 200, nil)
	sdk["slug"], sdk["provider_slug"] = "sdk-fake", "fake"
	if text := c.do("POST", "/api/engines", sdk, 400, nil); !strings.Contains(text, "it takes [anthropic claude]") {
		t.Errorf("the SDK on another provider: %s", text)
	}
	// An environment is told to install the Claude Code the motor carries,
	// and tells which one it has.
	box := sshtest.New(t, "pw")
	c.do("POST", "/api/environments", object{"slug": "box", "kind": "ssh", "name": "Box", "agents": []string{},
		"config": object{"host": box.Host, "port": box.Port, "user": "ana", "auth": "password"}, "secret": "pw"}, 204, nil)
	var installed struct {
		OK      bool
		Result  string
		Engines []struct {
			Kind, Name, Has, Needs string
			OK                     bool
		}
	}
	c.do("POST", "/api/environments/box/engines/claude", nil, 200, &installed)
	if len(installed.Engines) != 1 || installed.Engines[0].Needs != "Claude Code 2.1.9" || installed.OK || !slices.ContainsFunc(box.Commands(), func(command string) bool {
		return strings.Contains(command, "curl -fsSL https://claude.ai/install.sh | bash -s '2.1.9'")
	}) {
		t.Errorf("installed = %+v, commands %q", installed, box.Commands())
	}
	c.do("POST", "/api/environments/box/test", nil, 200, &installed)
	if e := installed.Engines; !installed.OK || len(e) != 1 || e[0].Kind != "claude" || e[0].Name != "Claude Agent SDK" || e[0].Needs != "Claude Code 2.1.9" || e[0].OK {
		t.Errorf("tested = %+v", installed)
	}
	c.do("POST", "/api/environments/nope/engines/claude", nil, 404, nil)
	c.do("POST", "/api/environments/box/engines/nexus", nil, 400, nil)
	c.do("POST", "/api/environments/box/engines/other", nil, 400, nil)

	sdk["slug"], sdk["provider_slug"], sdk["summary_at"] = "sdk-sum", "plano", 50_000
	c.do("POST", "/api/engines", sdk, 400, nil)
	// Its provider may change, but not to one its kind doesn't take.
	change := object{"name": "SDK", "provider_slug": "fake", "model": "opus", "effort": "", "summary_at": 0}
	c.do("PUT", "/api/engines/sdk", change, 400, nil)
	change["provider_slug"] = "api"
	c.do("PUT", "/api/engines/sdk", change, 200, nil)
	c.do("POST", "/api/agents", agentBody(object{"slug": "ana", "engine_slug": "sdk"}), 200, nil)
}

// An engine moved to another model takes up the turns that waited for the
// one it had.
func TestEngineMovedHurriesTurns(t *testing.T) {
	c, pool := setup(t)
	c.login()
	c.do("POST", "/api/agents", agentBody(object{"slug": "ana"}), 200, nil)
	q := db.New(pool)
	session, err := q.CreateSession(ctx, db.CreateSessionParams{AgentSlug: "ana", System: "s", Tools: "[]", ProviderSlug: "fake", Model: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := q.CreateTurn(ctx, db.CreateTurnParams{Agent: "ana", SessionID: session.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE turns SET status = 'waiting', retry_at = now() + interval '1 hour' WHERE id = $1", turn.ID); err != nil {
		t.Fatal(err)
	}
	waits := func() bool {
		t.Helper()
		var later bool
		if err := pool.QueryRow(ctx, "SELECT retry_at > now() + interval '1 minute' FROM turns WHERE id = $1", turn.ID).Scan(&later); err != nil {
			t.Fatal(err)
		}
		return later
	}
	body := object{"name": "E", "provider_slug": "fake", "model": "echo", "effort": "high", "summary_at": 0}
	c.do("PUT", "/api/engines/fake-echo", body, 200, nil)
	if !waits() {
		t.Error("a change of effort took up the turn that waits")
	}
	body["model"] = "other"
	c.do("PUT", "/api/engines/fake-echo", body, 200, nil)
	if waits() {
		t.Error("the turn still waits after its engine got another model")
	}
}

// A wallet has keys and the agents that may use them. An agent doesn't put
// itself in one, nor throws its keys away: a person says yes first.
func TestWallets(t *testing.T) {
	c, pool := setup(t)
	c.login()
	c.do("POST", "/api/agents", agentBody(object{"slug": "ana"}), 200, nil)
	c.do("POST", "/api/agents", agentBody(object{"slug": "bia"}), 200, nil)
	c.do("POST", "/api/wallets", object{"slug": "loja", "name": "Loja", "description": "Payments.", "agents": []string{"bia"}}, 204, nil)
	c.do("POST", "/api/wallets", object{"slug": "videos", "name": "Videos"}, 204, nil)
	c.do("POST", "/api/wallets", object{"slug": "loja", "name": "Again"}, 409, nil)
	c.do("POST", "/api/wallets", object{"slug": "x", "name": "X", "agents": []string{"nobody"}}, 400, nil)
	c.do("PUT", "/api/wallets/loja/secrets/API_KEY", object{"value": "first-one"}, 204, nil)
	c.do("PUT", "/api/wallets/videos/secrets/API_KEY", object{"value": "second-one"}, 204, nil)
	c.do("PUT", "/api/wallets/loja/secrets/9KEY", object{"value": "x"}, 400, nil)
	c.do("PUT", "/api/wallets/loja/secrets/MY-KEY", object{"value": "x"}, 400, nil)
	c.do("PUT", "/api/wallets/loja/secrets/EMPTY", object{"value": ""}, 400, nil)
	c.do("PUT", "/api/wallets/nope/secrets/KEY", object{"value": "x"}, 400, nil)
	c.do("POST", "/api/sentinels", object{"slug": "site", "name": "Site", "code": "export default () => 1", "fires": "change",
		"secrets": []string{"videos/API_KEY"}, "event_types": []string{"tick"}}, 204, nil)
	type wallet struct {
		Slug, Description string
		Agents, Sentinels []string
		Secrets           []struct{ Key string }
	}
	list := func() (l []wallet) {
		t.Helper()
		c.do("GET", "/api/wallets", nil, 200, &l)
		return l
	}
	if l := list(); len(l) != 2 || l[0].Slug != "loja" || l[0].Description != "Payments." || !slices.Equal(l[0].Agents, []string{"bia"}) || len(l[0].Sentinels) != 0 ||
		len(l[0].Secrets) != 1 || l[0].Secrets[0].Key != "API_KEY" || len(l[1].Agents) != 0 || !slices.Equal(l[1].Sentinels, []string{"site"}) {
		t.Fatalf("wallets = %+v", l)
	}

	handler := New(pool, NewHub(pool), &files.Memory{}, testDeno)
	asAna := func(method, path string, body any) int {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req.WithContext(caller.WithTurn(ctx, caller.Turn{Agent: "ana"})))
		return w.Code
	}
	for _, tt := range []struct {
		method, path string
		body         object
		want         int
	}{
		{"PUT", "/api/wallets/loja", object{"name": "Loja", "agents": []string{"ana", "bia"}}, 202},
		{"POST", "/api/wallets", object{"slug": "mine", "name": "Mine", "agents": []string{"ana"}}, 202},
		{"DELETE", "/api/wallets/loja", nil, 202},
		{"POST", "/api/wallets", object{"slug": "empty", "name": "Empty"}, 204},
		{"DELETE", "/api/wallets/empty", nil, 204},
		{"PUT", "/api/wallets/loja", object{"name": "A loja", "agents": []string{"bia"}}, 204},
	} {
		if got := asAna(tt.method, tt.path, tt.body); got != tt.want {
			t.Errorf("ana's %s %s %v = %d, want %d", tt.method, tt.path, tt.body, got, tt.want)
		}
	}
	if l := list(); len(l) != 2 || !slices.Equal(l[0].Agents, []string{"bia"}) {
		t.Errorf("before a person decided: %+v", l)
	}
	c.do("POST", "/api/approvals/1/approve", nil, 200, nil)
	if l := list(); !slices.Equal(l[0].Agents, []string{"ana", "bia"}) {
		t.Errorf("after a person approved: %+v", l)
	}
	c.do("PUT", "/api/wallets/loja", object{"name": "Loja"}, 204, nil)
	if l := list(); len(l[0].Agents) != 0 {
		t.Errorf("after taking everyone out: %+v", l)
	}
	c.do("PUT", "/api/wallets/nope", object{"name": "Nope"}, 404, nil)
	c.do("DELETE", "/api/wallets/loja", nil, 204, nil)
	if l := list(); len(l) != 1 {
		t.Errorf("after deleting: %+v", l)
	}
}

// Keys and secrets go in and never come out.
func TestKeysStayHidden(t *testing.T) {
	c, pool := setup(t)
	c.login()
	const key = "sk-very-secret"
	answers := c.do("POST", "/api/providers", object{"slug": "go", "kind": "opencode", "name": "Go", "api_key": key}, 204, nil)
	answers += c.do("PUT", "/api/providers/go", object{"name": "Go", "api_key": key}, 204, nil)
	answers += c.do("POST", "/api/wallets", object{"slug": "loja", "name": "Loja", "description": "Payments."}, 204, nil)
	answers += c.do("PUT", "/api/wallets/loja/secrets/TOKEN", object{"value": key}, 204, nil)
	providers := c.do("GET", "/api/providers", nil, 200, nil)
	secrets := c.do("GET", "/api/wallets", nil, 200, nil)
	answers += providers + secrets
	if strings.Contains(answers, key) || strings.Contains(answers, "api_key") {
		t.Errorf("a key came out: %s", answers)
	}
	if !strings.Contains(providers, `"connected":true`) || !strings.Contains(secrets, `"secrets":[{"key":"TOKEN","updated_at":`) {
		t.Errorf("providers = %s, secrets = %s", providers, secrets)
	}
	if p, err := db.New(pool).GetProvider(ctx, "go"); err != nil || p.ApiKey == nil || *p.ApiKey != key {
		t.Errorf("the key wasn't saved: %v", err)
	}
	c.do("DELETE", "/api/wallets/loja/secrets/TOKEN", nil, 204, nil)
	c.do("DELETE", "/api/wallets/loja/secrets/TOKEN", nil, 404, nil)
}

func dial(t *testing.T, c *client) *websocket.Conn {
	t.Helper()
	conn, _, err := websocket.Dial(ctx, c.url+"/ws", &websocket.DialOptions{
		HTTPHeader: http.Header{"Cookie": {c.cookie}, "Origin": {c.url}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.CloseNow() })
	return conn
}

func TestLive(t *testing.T) {
	defer func(d time.Duration) { checkEvery = d }(checkEvery)
	checkEvery = 200 * time.Millisecond
	c, pool := setup(t)
	c.login()
	c.do("POST", "/api/agents", agentBody(object{"slug": "ana"}), 200, nil)
	conns := []*websocket.Conn{dial(t, c), dial(t, c)}

	var e db.EventFeed
	c.do("POST", "/api/events", object{"event_type": "x", "agents": []string{"ana"}}, 200, &e)
	if _, err := db.New(pool).SetDelivery(ctx, db.SetDeliveryParams{EventID: e.ID, Agent: "ana", Status: "done"}); err != nil {
		t.Fatal(err)
	}
	wait, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for _, conn := range conns {
		for got := ""; got != "done"; {
			_, message, err := conn.Read(wait)
			if err != nil {
				t.Fatal(err)
			}
			var live db.EventFeed
			if err := json.Unmarshal(message, &live); err != nil || live.ID != e.ID {
				t.Fatalf("message = %s, %v", message, err)
			}
			got = live.Status
		}
	}

	// Logging out also ends the live events.
	c.do("POST", "/api/logout", nil, 204, nil)
	for _, conn := range conns {
		var err error
		for err == nil { // quick changes may be sent more than once
			_, _, err = conn.Read(wait)
		}
		if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
			t.Errorf("after logging out: %v", err)
		}
	}
}

// A connection with nothing to send for a while stays open.
func TestLiveWhileIdle(t *testing.T) {
	defer func(check, step time.Duration) { checkEvery, stepTime = check, step }(checkEvery, stepTime)
	checkEvery, stepTime = 900*time.Millisecond, 300*time.Millisecond
	c, _ := setup(t)
	c.login()
	conn := dial(t, c)
	received := make(chan error, 1)
	go func() {
		_, _, err := conn.Read(ctx) // also answers the pings
		received <- err
	}()

	select {
	case err := <-received:
		t.Fatalf("the idle connection ended: %v", err)
	case <-time.After(2500 * time.Millisecond): // longer than both
	}
	c.do("POST", "/api/events", object{"event_type": "x"}, 200, nil)
	select {
	case err := <-received:
		if err != nil {
			t.Errorf("event after a while idle: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("no event after a while idle")
	}
}

// Stopping is not an error, even before it has started.
func TestHubStopAtOnce(t *testing.T) {
	stopped, stop := context.WithCancel(ctx)
	stop()
	if err := NewHub(dbtest.New(t)).Run(stopped); err != nil {
		t.Error(err)
	}
}

// A browser that can't keep up is dropped without holding up the others.
func TestSlowClient(t *testing.T) {
	h := NewHub(nil)
	slow, fast := h.join(), h.join()
	for range cap(slow) + 1 {
		h.send([]byte("x"))
		<-fast
	}
	for range cap(slow) {
		<-slow
	}
	if _, ok := <-slow; ok {
		t.Error("the slow client wasn't dropped")
	}
	h.leave(slow)
	h.leave(fast)
	if len(h.clients) != 0 {
		t.Errorf("%d clients left", len(h.clients))
	}
}

// Agents do all that people do, and learn it from API.md: every route must
// be there.
func TestDocs(t *testing.T) {
	for _, r := range (&Server{}).routes() {
		route := strings.ReplaceAll(r.pattern, "...}", "}")
		if !strings.Contains(apiDocs, "\n"+route+"\n") && !strings.Contains(apiDocs, route+" and ") && !strings.Contains(apiDocs, "and "+route+" ") {
			t.Errorf("%s isn't in API.md", route)
		}
	}
	c, _ := setup(t)
	c.login()
	if got := c.do("GET", "/api/docs", nil, 200, nil); got != apiDocs {
		t.Errorf("docs = %q", got)
	}
}

func TestAgentsUseTheAPI(t *testing.T) {
	c, pool := setup(t)
	c.login()
	c.do("POST", "/api/agents", agentBody(object{"slug": "ana", "event_types": []string{"go"}}), 200, nil)
	c.do("POST", "/api/agents", agentBody(object{"slug": "bia", "event_types": []string{"x.*"}}), 200, nil)
	store := &files.Memory{}
	handler := New(pool, NewHub(pool), store, testDeno)
	call := func(method, path string, body any) llm.ToolCall {
		args := map[string]any{"method": method, "path": path}
		if body != nil {
			args["body"] = body
		}
		return llm.Call("nexus_api", args)
	}
	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Calls(
			call("GET", "/api/docs", nil),
			call("POST", "/api/crons", object{"slug": "daily", "name": "Daily", "description": "Sum up.", "expression": "0 9 * * *", "event_type": "x.day"}),
			call("GET", "/api/crons", nil),
			call("PUT", "/api/agents/ana", agentBody(object{"name": "Ana 2", "enabled": true, "event_types": []string{"go"}})),
			call("PUT", "/api/files/memory/bia/notes.md", object{"content": "from ana"}),
			call("POST", "/api/events", object{"event_type": "x.hi", "context": "do it"}),
			call("POST", "/api/crons/daily/run", nil),
			call("GET", "/api/me", nil),
			call("GET", "/api/nothing", nil),
			call("PATCH", "/api/crons", nil),
			call("GET", "/elsewhere", nil),
			call("POST", "/api/agents/ana/new-session", nil),
		),
		llm.Text(""),
	}}
	r := &agent.Runner{Pool: pool, Files: store, API: handler,
		Connect: func(db.Provider, int64) (llm.Client, error) { return fake, nil }}
	var e struct{ ID string }
	c.do("POST", "/api/events", object{"event_type": "go", "context": "go"}, 200, &e)
	if again, err := r.Turn(ctx, "ana"); !again || err != nil {
		t.Fatalf("Turn = %v, %v", again, err)
	}

	var results []string
	for _, m := range fake.Requests()[1].Messages[3:] {
		var got struct{ Content string }
		json.Unmarshal(m, &got)
		results = append(results, got.Content)
	}
	for i, want := range []string{
		"200 OK\n# Nexus API", "204 No Content", `200 OK` + "\n" + `[{"id":`, "200 OK\n{", "200 OK\n{\"version\":",
		"200 OK\n{", "204 No Content", "403 Forbidden\n{\"error\":\"this is only for people\"}", "404 Not Found",
		"error: method must be GET, POST, PUT or DELETE", "error: path must start with /api/", "204 No Content",
	} {
		if i >= len(results) || !strings.HasPrefix(results[i], want) {
			t.Errorf("result %d = %q, want %q", i, results[i], want)
		}
	}

	// Its own new session starts after the turn, which is saved.
	var open, closed int
	pool.QueryRow(ctx, "SELECT count(*) FILTER (WHERE closed_at IS NULL), count(*) FILTER (WHERE closed_at IS NOT NULL) FROM agent_sessions").Scan(&open, &closed)
	if open != 0 || closed != 1 {
		t.Errorf("%d open sessions and %d closed", open, closed)
	}
	if again, err := r.Turn(ctx, "ana"); again || err != nil {
		t.Errorf("another turn: %v, %v", again, err)
	}

	var name string
	pool.QueryRow(ctx, "SELECT name FROM agents WHERE slug = 'ana'").Scan(&name)
	if name != "Ana 2" {
		t.Errorf("name = %q", name)
	}
	if f, err := store.Get(ctx, "memory/bia/notes.md"); err != nil || f.Author != "ana" {
		t.Errorf("file = %+v, %v", f, err)
	}
	// Its events are as a person's, and follow from its turn's.
	var events []struct {
		EventType string `json:"event_type"`
		Source    string
		ParentIds []string `json:"parent_ids"`
		Hops      int
	}
	c.do("GET", "/api/events?type=x.*", nil, 200, &events)
	if len(events) != 2 || events[0].Source != "cron:daily" || events[1].Source != "user" || events[1].EventType != "x.hi" ||
		!slices.Equal(events[0].ParentIds, []string{e.ID}) || events[0].Hops != 1 {
		t.Errorf("events = %+v", events)
	}
}

func TestTokens(t *testing.T) {
	c, _ := setup(t)
	c.login()
	var created struct {
		ID    int64
		Token string
	}
	c.do("POST", "/api/tokens", object{"name": "script"}, 200, &created)
	c.do("POST", "/api/tokens", object{"name": " "}, 400, nil)
	if !strings.HasPrefix(created.Token, "nx_") {
		t.Fatalf("token = %q", created.Token)
	}
	use := func(token string, want int) {
		t.Helper()
		req, _ := http.NewRequest("GET", c.url+"/api/agents", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("with %q: %d, want %d", token, resp.StatusCode, want)
		}
	}
	use(created.Token, 200)
	use("nx_wrong", 401)
	use("other", 401)
	var tokens []struct {
		Name       string
		LastUsedAt *time.Time `json:"last_used_at"`
		Token      string
	}
	answer := c.do("GET", "/api/tokens", nil, 200, &tokens)
	if len(tokens) != 1 || tokens[0].Name != "script" || tokens[0].LastUsedAt == nil || strings.Contains(answer, created.Token) {
		t.Errorf("tokens = %s", answer)
	}
	c.do("DELETE", fmt.Sprintf("/api/tokens/%d", created.ID), nil, 204, nil)
	c.do("DELETE", fmt.Sprintf("/api/tokens/%d", created.ID), nil, 404, nil)
	c.do("DELETE", "/api/tokens/x", nil, 404, nil)
	use(created.Token, 401)
}

func TestWebhooks(t *testing.T) {
	c, pool := setup(t)
	c.login()
	type hit struct {
		Event     webhook.Event
		Type      string
		Auth, Key string // its own headers
	}
	hits := make(chan hit, 10)
	var fail atomic.Bool
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var h hit
		json.Unmarshal(body, &h.Event)
		h.Type = r.Header.Get("X-Nexus-Event")
		h.Auth, h.Key = r.Header.Get("Authorization"), r.Header.Get("X-Api-Key")
		hits <- h
		if fail.Load() {
			w.WriteHeader(http.StatusBadGateway)
			io.WriteString(w, "down")
		}
	}))
	defer site.Close()
	body := func(changes object) object {
		b := object{"name": "Site", "url": site.URL, "headers": object{"Authorization": "Bearer abc"}, "event_types": []string{"pedido.*"}}
		for k, v := range changes {
			b[k] = v
		}
		return b
	}
	c.do("POST", "/api/webhooks", body(object{"slug": "site"}), 204, nil)
	c.do("POST", "/api/webhooks", body(object{"slug": "x", "url": "ftp://x"}), 400, nil)
	c.do("POST", "/api/webhooks", body(object{"slug": "site"}), 409, nil)
	c.do("POST", "/api/webhooks", body(object{"slug": "y", "headers": object{"Bad Name": "x"}}), 400, nil)
	c.do("POST", "/api/webhooks", body(object{"slug": "y", "headers": object{"Host": "x"}}), 400, nil)
	c.do("POST", "/api/webhooks", body(object{"slug": "y", "headers": object{"X-A": "a\nb"}}), 400, nil)
	c.do("POST", "/api/webhooks", body(object{"slug": "y", "headers": object{"X-A": ""}}), 400, nil)

	var result struct {
		OK     bool
		Status int
	}
	c.do("POST", "/api/webhooks/site/test", nil, 200, &result)
	if h := <-hits; !result.OK || result.Status != 200 || h.Event.Type != "test" || h.Type != "test" || h.Auth != "Bearer abc" {
		t.Errorf("test = %+v, hit %+v", result, h)
	}

	r := &webhook.Runner{Pool: pool}
	var e struct{ ID string }
	c.do("POST", "/api/events", object{"event_type": "pedido.novo", "context": "2 pizzas"}, 200, &e)
	c.do("POST", "/api/events", object{"event_type": "outro", "context": "x"}, 200, nil)
	if err := r.SendDue(ctx); err != nil {
		t.Fatal(err)
	}
	if h := <-hits; h.Event.ID != e.ID || h.Event.Context != "2 pizzas" || h.Event.Source != "user" || h.Auth != "Bearer abc" {
		t.Errorf("hit = %+v", h)
	}
	if len(hits) != 0 {
		t.Errorf("sent %d more", len(hits))
	}

	// A failure is tried again later.
	fail.Store(true)
	// An empty value keeps what the header had.
	c.do("PUT", "/api/webhooks/site", body(object{"enabled": true, "headers": object{"Authorization": "", "X-Api-Key": "k2"}}), 204, nil)
	c.do("POST", "/api/events", object{"event_type": "pedido.novo", "context": "3"}, 200, nil)
	if err := r.SendDue(ctx); err != nil {
		t.Fatal(err)
	}
	if h := <-hits; h.Auth != "Bearer abc" || h.Key != "k2" {
		t.Errorf("headers after a change: %+v", h)
	}
	var hooks []struct {
		Headers    []string
		Waiting    int
		LastStatus int    `json:"last_status"`
		LastError  string `json:"last_error"`
	}
	answer := c.do("GET", "/api/webhooks", nil, 200, &hooks)
	if len(hooks) != 1 || !slices.Equal(hooks[0].Headers, []string{"Authorization", "X-Api-Key"}) || hooks[0].Waiting != 1 || hooks[0].LastStatus != 502 ||
		hooks[0].LastError != "answered 502 Bad Gateway: down" || strings.Contains(answer, "Bearer abc") || strings.Contains(answer, "k2") {
		t.Errorf("webhooks = %s", answer)
	}
	// Left out, a header goes; with no headers at all, they stay.
	c.do("PUT", "/api/webhooks/site", object{"name": "Site", "url": site.URL, "enabled": true, "event_types": []string{"pedido.*"}}, 204, nil)
	c.do("PUT", "/api/webhooks/site", body(object{"enabled": true, "headers": object{"X-Api-Key": ""}}), 204, nil)
	c.do("GET", "/api/webhooks", nil, 200, &hooks)
	if !slices.Equal(hooks[0].Headers, []string{"X-Api-Key"}) {
		t.Errorf("headers = %v", hooks[0].Headers)
	}
	var attempts int
	pool.QueryRow(ctx, "SELECT attempts FROM webhook_deliveries").Scan(&attempts)
	if attempts != 1 {
		t.Errorf("attempts = %d", attempts)
	}
	if _, err := pool.Exec(ctx, "UPDATE webhook_deliveries SET attempts = 4, retry_at = now()"); err != nil {
		t.Fatal(err)
	}
	if err := r.SendDue(ctx); err != nil {
		t.Fatal(err)
	}
	<-hits
	c.do("GET", "/api/webhooks", nil, 200, &hooks)
	if hooks[0].Waiting != 0 {
		t.Errorf("not given up after 5 tries: %+v", hooks)
	}

	// Off, it gets nothing; deleted, it is gone.
	c.do("PUT", "/api/webhooks/site", body(object{"enabled": false}), 204, nil)
	c.do("POST", "/api/events", object{"event_type": "pedido.novo", "context": "4"}, 200, nil)
	c.do("GET", "/api/webhooks", nil, 200, &hooks)
	if hooks[0].Waiting != 0 {
		t.Errorf("waiting while off: %+v", hooks)
	}
	c.do("PUT", "/api/webhooks/nope", body(object{"enabled": true}), 404, nil)
	c.do("DELETE", "/api/webhooks/site", nil, 204, nil)
	c.do("DELETE", "/api/webhooks/site", nil, 404, nil)
}

// A person changes the default rules, which new agents copy, and the rules and
// the limit of model calls of each agent.
func TestSettings(t *testing.T) {
	c, _ := setup(t)
	c.login()
	var settings map[string]string
	c.do("GET", "/api/settings", nil, 200, &settings)
	if !strings.Contains(settings["agent_rules"], "You are an agent in Nexus") || strings.Contains(settings["agent_rules"], "trusted") {
		t.Errorf("settings = %v", settings)
	}
	c.do("PUT", "/api/settings", object{"agent_rules": "Be brief."}, 200, &settings)
	c.do("PUT", "/api/settings", object{"agent_rules": "x", "other": "y"}, 400, nil)
	if settings["agent_rules"] != "Be brief." {
		t.Errorf("settings = %v", settings)
	}

	type agent struct {
		Rules string
	}
	var a agent
	c.do("POST", "/api/agents", agentBody(object{"slug": "ana"}), 200, &a)
	if a.Rules != "Be brief." {
		t.Errorf("new agent = %+v", a)
	}
	c.do("POST", "/api/agents", agentBody(object{"slug": "bia", "rules": "Mine."}), 200, &a)
	if a.Rules != "Mine." {
		t.Errorf("new agent with its own = %+v", a)
	}
	put := agentBody(object{"enabled": true})
	c.do("PUT", "/api/agents/ana", put, 200, &a)
	if a.Rules != "Be brief." {
		t.Errorf("kept = %+v", a)
	}
	put["rules"] = "Changed."
	c.do("PUT", "/api/agents/ana", put, 200, &a)
	if a.Rules != "Changed." {
		t.Errorf("changed = %+v", a)
	}
	// The mark of model calls an agent had is gone: it is not taken any more.
	put["max_calls"] = 5
	c.do("PUT", "/api/agents/ana", put, 400, nil)

}

// WhatsApp numbers are instances that already exist in an Evolution Go
// server, an integration, with its key and the instances' tokens kept out of
// every answer.
func TestWhatsapp(t *testing.T) {
	c, _ := setup(t)
	c.login()
	evo := evotest.New(t)
	oraculo := evo.Add("oraculo", "MESSAGE", "")
	evo.Add("lollerie", "MESSAGE", "https://other.example/hook")
	c.do("GET", "/api/integrations/evo/instances", nil, 404, nil) // no server yet
	c.do("POST", "/api/whatsapps", object{"slug": "zap", "name": "Zap", "instance": "oraculo"}, 400, nil)
	c.do("POST", "/api/integrations", object{"slug": "evo", "kind": "evolution", "name": "Evo", "url": evo.URL, "api_key": "wrong"}, 502, nil)
	c.do("POST", "/api/integrations", object{"slug": "evo", "kind": "telegram", "name": "Evo", "url": evo.URL, "api_key": evotest.Key}, 400, nil)
	c.do("POST", "/api/integrations", object{"slug": "evo", "kind": "evolution", "name": "Evo", "url": evo.URL + "/", "api_key": evotest.Key}, 200, nil)
	c.do("POST", "/api/integrations", object{"slug": "evo", "kind": "evolution", "name": "Evo", "url": evo.URL, "api_key": evotest.Key}, 409, nil)
	c.do("PUT", "/api/integrations/evo", object{"name": "Evolution", "url": evo.URL, "api_key": ""}, 200, nil) // keeps the key
	// The key doesn't follow the server to another address.
	if answer := c.do("PUT", "/api/integrations/evo", object{"name": "Evolution", "url": "http://127.0.0.1:1", "api_key": ""}, 400, nil); !strings.Contains(answer, "give the api_key again") {
		t.Errorf("moved without the key: %s", answer)
	}
	var servers []struct{ Slug, Kind, Name, URL string }
	if answer := c.do("GET", "/api/integrations", nil, 200, &servers); len(servers) != 1 || servers[0].URL != evo.URL || servers[0].Name != "Evolution" ||
		servers[0].Kind != "evolution" || strings.Contains(answer, evotest.Key) {
		t.Errorf("servers = %s", answer)
	}

	c.do("POST", "/api/whatsapps", object{"slug": "zap", "name": "Zap", "instance": "oraculo", "kinds": []string{"nada"}}, 400, nil)
	c.do("POST", "/api/whatsapps", object{"slug": "Zap!", "name": "Zap", "instance": "oraculo"}, 400, nil)
	c.do("POST", "/api/whatsapps", object{"slug": "zap", "name": "Zap", "instance": "nenhuma"}, 400, nil)
	var created struct {
		Kinds       []string
		InstanceID  string `json:"instance_id"`
		Integration string
	}
	c.do("POST", "/api/whatsapps", object{"slug": "zap", "name": "Zap", "instance": "oraculo"}, 200, &created) // the one server
	c.do("POST", "/api/whatsapps", object{"slug": "zap", "name": "Zap", "instance": "lollerie"}, 409, nil)
	c.do("POST", "/api/whatsapps", object{"slug": "outro", "name": "Outro", "instance": oraculo.ID}, 409, nil) // one number each
	if created.InstanceID != oraculo.ID || created.Integration != "evo" || !slices.Equal(created.Kinds, []string{"message", "sent", "call", "group", "connection"}) {
		t.Fatalf("created = %+v", created)
	}
	var instances []struct {
		Name    string
		UsedBy  string `json:"used_by"`
		Webhook bool
	}
	answer := c.do("GET", "/api/integrations/evo/instances", nil, 200, &instances)
	if len(instances) != 2 || strings.Contains(answer, "token-") || !strings.Contains(answer, `"used_by":"zap"`) {
		t.Errorf("instances = %s", answer)
	}

	var status struct{ Connected bool }
	c.do("GET", "/api/whatsapps/zap/status", nil, 200, &status)
	evo.NameGroup("Loja do bairro")
	if got := c.do("GET", "/api/whatsapps/zap/groups", nil, 200, nil); !strings.Contains(string(got), `{"groups":[{"jid":"`+evotest.GroupJID+`","name":"Loja do bairro","participants":2}]}`) {
		t.Errorf("groups: %s", got)
	}
	var sent struct {
		Status int
		Body   struct {
			Data struct{ Info struct{ ID string } }
		}
	}
	c.do("POST", "/api/whatsapps/zap/call", object{"method": "post", "path": "/send/text", "body": object{"number": "5511988887777", "text": "oi"}}, 200, &sent)
	var nothing struct{ Status int }
	c.do("POST", "/api/whatsapps/zap/call", object{"method": "GET", "path": "/nada"}, 200, &nothing)
	c.do("POST", "/api/whatsapps/zap/call", object{"method": "GET", "path": "/../instance/all"}, 400, nil)
	c.do("POST", "/api/whatsapps/zap/call", object{"method": "PATCH", "path": "/send/text"}, 400, nil)
	calls := evo.Calls()
	last := calls[len(calls)-2] // the ones refused never got there
	if !status.Connected || sent.Status != 200 || sent.Body.Data.Info.ID != "SENT1" || nothing.Status != 404 ||
		last.Key != oraculo.Token || !strings.Contains(last.Body, `"text":"oi"`) {
		t.Errorf("status = %+v, sent = %+v, nothing = %+v, call = %+v", status, sent, nothing, last)
	}

	c.do("PUT", "/api/whatsapps/zap", object{"name": "Zap 2", "kinds": []string{"message"}, "enabled": false}, 200, nil)
	var list struct {
		Numbers []struct {
			Name    string
			Kinds   []string
			Enabled bool
		}
		Kinds []string
	}
	answer = c.do("GET", "/api/whatsapps", nil, 200, &list)
	if len(list.Numbers) != 1 || list.Numbers[0].Name != "Zap 2" || list.Numbers[0].Enabled || len(list.Kinds) != 13 ||
		strings.Contains(answer, "token-") || strings.Contains(answer, evotest.Key) {
		t.Errorf("list = %s", answer)
	}
	c.do("DELETE", "/api/whatsapps/zap", nil, 204, nil)
	c.do("DELETE", "/api/whatsapps/zap", nil, 404, nil)
	if evo.Get("oraculo").ID == "" {
		t.Error("the instance is gone: Nexus only stops using it")
	}

	// A second server: its numbers are its own, the same instance there is
	// another number, and a number then says which server it is on.
	other := evotest.New(t)
	other.Add("oraculo", "MESSAGE", "")
	c.do("POST", "/api/integrations", object{"slug": "evo2", "kind": "evolution", "name": "Outra", "url": other.URL, "api_key": evotest.Key}, 200, nil)
	c.do("POST", "/api/whatsapps", object{"slug": "um", "name": "Um", "instance": "oraculo"}, 400, nil) // which server?
	c.do("POST", "/api/whatsapps", object{"slug": "um", "name": "Um", "integration": "evo", "instance": "oraculo"}, 200, nil)
	c.do("POST", "/api/whatsapps", object{"slug": "dois", "name": "Dois", "integration": "evo2", "instance": "oraculo"}, 200, nil)
	c.do("POST", "/api/whatsapps", object{"slug": "tres", "name": "Tres", "integration": "nada", "instance": "oraculo"}, 404, nil)
	answer = c.do("GET", "/api/integrations/evo2/instances", nil, 200, &instances)
	if len(instances) != 1 || instances[0].UsedBy != "dois" {
		t.Errorf("instances of evo2 = %s", answer)
	}
	// Removed, a server takes its numbers out of Nexus, and only them.
	c.do("DELETE", "/api/integrations/evo2", nil, 204, nil)
	c.do("DELETE", "/api/integrations/evo2", nil, 404, nil)
	c.do("GET", "/api/whatsapps/dois/status", nil, 404, nil)
	c.do("GET", "/api/whatsapps/um/status", nil, 200, nil)
	for _, call := range append(evo.Calls(), other.Calls()...) {
		if call.Method == "DELETE" || strings.HasPrefix(call.Path, "/instance/create") || strings.HasPrefix(call.Path, "/instance/logout") {
			t.Errorf("Nexus called %+v", call)
		}
	}
}

func TestSkills(t *testing.T) {
	c, _ := setup(t)
	c.login()
	var list []struct {
		Name, Description string
		Files             int
	}
	c.do("GET", "/api/skills", nil, 200, &list)
	if len(list) != 0 {
		t.Errorf("list = %+v", list)
	}
	c.do("POST", "/api/skills", object{"name": "video", "description": "Edit videos.", "instructions": "Use ffmpeg."}, 200, nil)
	c.do("POST", "/api/skills", object{"name": "video", "description": "Again."}, 400, nil)
	c.do("POST", "/api/skills", object{"name": "Video", "description": "x"}, 400, nil)
	c.do("POST", "/api/skills", object{"name": "audio"}, 400, nil)
	c.do("GET", "/api/skills", nil, 200, &list)
	if len(list) != 1 || list[0].Name != "video" || list[0].Description != "Edit videos." || list[0].Files != 1 {
		t.Errorf("list = %+v", list)
	}
	var f struct{ Content, Author string }
	c.do("GET", "/api/files/files/skills/video/SKILL.md", nil, 200, &f)
	if !strings.HasSuffix(f.Content, "---\n\nUse ffmpeg.\n") || f.Author != "user" {
		t.Errorf("SKILL.md = %+v", f)
	}
	c.do("POST", "/api/skills/import", object{"url": "https://example.com/x"}, 400, nil)
	c.do("DELETE", "/api/skills/video", nil, 200, nil)
	c.do("DELETE", "/api/skills/video", nil, 404, nil)
}

// An agent's turns are seen as they go: the one it is in, its journal, and
// the ways to stop it or to make it try again now.
func TestTurns(t *testing.T) {
	c, pool := setup(t)
	c.login()
	c.do("POST", "/api/agents", agentBody(object{"slug": "ana"}), 200, nil)
	q := db.New(pool)
	session, err := q.CreateSession(ctx, db.CreateSessionParams{AgentSlug: "ana", System: "s", Tools: "[]", ProviderSlug: "fake", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := q.CreateTurn(ctx, db.CreateTurnParams{Agent: "ana", SessionID: session.ID})
	if err != nil {
		t.Fatal(err)
	}
	took := int32(1200)
	// Of what the model wrote, the text is what the agent says while it works: not a call alone, nor the end of a turn.
	bodies := []string{`{"role":"user","content":"hi"}`, `{"role":"assistant","content":"hello"}`}
	for i, body := range bodies {
		m := db.AddMessageParams{SessionID: session.ID, Seq: int32(i + 1), Body: body, TurnID: &turn.ID}
		if i == 1 {
			m.TookMs, m.TokensIn = &took, &took
		}
		if err := q.AddMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	doing := "ssh box: ffmpeg"
	if err := q.TurnDoing(ctx, db.TurnDoingParams{ID: turn.ID, Doing: &doing}); err != nil {
		t.Fatal(err)
	}

	var agents []struct {
		Slug string
		Turn *struct{ ID, Status, Doing string }
		Said []struct{ Text string }
	}
	c.do("GET", "/api/agents", nil, 200, &agents)
	if len(agents) != 1 || agents[0].Turn == nil || agents[0].Turn.ID != turn.ID || agents[0].Turn.Status != "running" || agents[0].Turn.Doing != doing ||
		len(agents[0].Said) != 1 || agents[0].Said[0].Text != "hello" {
		t.Errorf("agents = %+v", agents)
	}
	var turns []struct{ ID string }
	if c.do("GET", "/api/agents/ana/turns", nil, 200, &turns); len(turns) != 1 || turns[0].ID != turn.ID {
		t.Errorf("turns = %+v", turns)
	}
	var journal struct {
		Turn     struct{ Status string }
		Messages []struct {
			At      string
			TookMs  int `json:"took_ms"`
			Message struct{ Role, Content string }
		}
		More bool
	}
	c.do("GET", "/api/turns/"+turn.ID+"/messages", nil, 200, &journal)
	if m := journal.Messages; len(m) != 2 || m[0].Message.Content != "hi" || m[1].Message.Role != "assistant" || m[1].TookMs != 1200 || journal.More {
		t.Errorf("journal = %+v", journal)
	}
	after := journal.Messages[0].At
	journal.Messages = nil
	if c.do("GET", "/api/turns/"+turn.ID+"/messages?after="+after, nil, 200, &journal); len(journal.Messages) != 1 || journal.Messages[0].Message.Content != "hello" {
		t.Errorf("after %s: %+v", after, journal.Messages)
	}
	c.do("GET", "/api/turns/nope/messages", nil, 404, nil)

	c.do("POST", "/api/agents/ana/turn/continue", nil, 409, nil) // it doesn't wait
	if _, err := q.WaitTurn(ctx, db.WaitTurnParams{ID: turn.ID, Reason: "502"}); err != nil {
		t.Fatal(err)
	}
	c.do("POST", "/api/agents/ana/turn/continue", nil, 204, nil)
	c.do("POST", "/api/agents/ana/turn/stop", nil, 204, nil)
	got, err := q.GetTurn(ctx, turn.ID)
	if err != nil || got.Stop == nil || *got.Stop != "Joao" || got.RetryAt == nil || time.Until(*got.RetryAt) > time.Second {
		t.Errorf("turn = %+v, %v", got, err)
	}
	if err := q.EndTurn(ctx, db.EndTurnParams{ID: turn.ID, Status: "stopped"}); err != nil {
		t.Fatal(err)
	}
	c.do("POST", "/api/agents/ana/turn/stop", nil, 409, nil)
	// A turn that ended says nothing any more.
	if c.do("GET", "/api/agents", nil, 200, &agents); len(agents[0].Said) != 0 {
		t.Errorf("after the turn, said = %+v", agents[0].Said)
	}

	// The last lines, the oldest first, each cut, and only what is text.
	again, err := q.CreateTurn(ctx, db.CreateTurnParams{Agent: "ana", SessionID: session.ID})
	if err != nil {
		t.Fatal(err)
	}
	for i, body := range []string{
		`{"role":"assistant","content":"one"}`, `{"role":"assistant","content":"two","tool_calls":[{"id":"a","type":"function","function":{"name":"ssh","arguments":"{}"}}]}`,
		`{"role":"tool","tool_call_id":"a","content":"a result"}`, `{"role":"assistant","content":null,"tool_calls":[{"id":"b","type":"function","function":{"name":"ssh","arguments":"{}"}}]}`,
		`{"role":"assistant","content":" three "}`, `{"role":"assistant","content":"` + strings.Repeat("é", 700) + `"}`, `{"role":"assistant","content":"five"}`,
		`{"role":"assistant","content":"(end of turn)"}`, `{"role":"assistant","content":"  "}`,
	} {
		if err := q.AddMessage(ctx, db.AddMessageParams{SessionID: session.ID, Seq: int32(len(bodies) + i + 1), Body: body, TurnID: &again.ID}); err != nil {
			t.Fatal(err)
		}
	}
	c.do("GET", "/api/agents", nil, 200, &agents)
	said := agents[0].Said
	if len(said) != 4 || said[0].Text != "two" || said[1].Text != "three" || said[2].Text != strings.Repeat("é", 600)+"…" || said[3].Text != "five" {
		t.Errorf("said = %+v", said)
	}
}

// Everyone has a profile, and tasks belong to profiles: an agent is told
// about its tasks with events, and a person sees them on the board.
func TestProfilesAndTasks(t *testing.T) {
	c, pool := setup(t)
	c.login()
	c.do("POST", "/api/agents", agentBody(object{"slug": "ana", "name": "Ana"}), 200, nil)
	c.do("POST", "/api/agents", agentBody(object{"slug": "joao"}), 400, nil) // a person's handle

	var profiles []struct {
		Handle, Kind, Name, Bio, Mark string
		Color                         *int
	}
	c.do("GET", "/api/profiles", nil, 200, &profiles)
	if len(profiles) != 2 || profiles[0].Handle != "joao" || profiles[0].Kind != "person" || profiles[1].Handle != "ana" || profiles[1].Kind != "agent" {
		t.Fatalf("profiles = %+v", profiles)
	}
	c.do("PUT", "/api/profiles/ana", object{"bio": "Cuida dos vídeos.", "color": 3, "mark": "onda"}, 200, nil)
	c.do("PUT", "/api/profiles/ana", object{"bio": "x", "color": 9, "mark": ""}, 400, nil)
	c.do("PUT", "/api/profiles/nobody", object{"bio": "x", "color": nil, "mark": ""}, 404, nil)
	c.do("GET", "/api/profiles", nil, 200, &profiles)
	if p := profiles[1]; p.Bio != "Cuida dos vídeos." || p.Color == nil || *p.Color != 3 || p.Mark != "onda" {
		t.Errorf("ana = %+v", p)
	}
	// A photo instead of the mark: from any image of the files, which Nexus
	// makes square and small. And a name, which the profile's owner changes.
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 300, 120))); err != nil {
		t.Fatal(err)
	}
	c.raw("PUT", "/api/uploads/files/tmp/foto.png", picture.String(), 200, nil)
	var saved struct{ Name, Photo, Bio string }
	c.do("PUT", "/api/profiles/ana", object{"bio": "Cuida dos vídeos.", "color": 3, "mark": "onda", "photo": "files/tmp/foto.png", "name": " Ana  Maria "}, 200, &saved)
	if !strings.HasPrefix(saved.Photo, "files/perfis/ana-") || !strings.HasSuffix(saved.Photo, ".jpg") || saved.Name != "Ana Maria" {
		t.Fatalf("with a photo and a name: %+v", saved)
	}
	if cfg, err := jpeg.DecodeConfig(strings.NewReader(c.do("GET", "/api/files/"+saved.Photo+"?raw", nil, 200, nil))); err != nil || cfg.Width != 256 || cfg.Height != 256 {
		t.Fatalf("the photo: %+v %v", cfg, err)
	}
	photo := saved.Photo
	// What isn't given stays as it is.
	c.do("PUT", "/api/profiles/ana", object{"bio": "Outra.", "color": nil, "mark": ""}, 200, &saved)
	if saved.Photo != photo || saved.Name != "Ana Maria" || saved.Bio != "Outra." {
		t.Fatalf("without a photo or a name: %+v", saved)
	}
	c.do("PUT", "/api/profiles/ana", object{"bio": "", "mark": "", "photo": "files/a b.md"}, 400, nil)
	c.do("PUT", "/api/profiles/ana", object{"bio": "", "mark": "", "photo": "files/tmp/nenhuma.png"}, 404, nil)
	c.do("PUT", "/api/profiles/ana", object{"bio": "", "mark": "", "name": " "}, 400, nil)
	c.do("PUT", "/api/profiles/joao", object{"bio": "", "mark": "", "photo": "files/tmp/foto.png"}, 200, &saved)
	if !strings.HasPrefix(saved.Photo, "files/perfis/joao-") {
		t.Fatalf("a person's photo: %+v", saved)
	}
	c.do("PUT", "/api/profiles/ana", object{"bio": "Cuida dos vídeos.", "color": 3, "mark": "onda", "photo": "", "name": "Ana"}, 200, &saved)
	if saved.Photo != "" || saved.Name != "Ana" {
		t.Fatalf("without the photo: %+v", saved)
	}
	var me struct{ Handle string }
	if c.do("GET", "/api/me", nil, 200, &me); me.Handle != "joao" {
		t.Errorf("me = %+v", me)
	}

	// A task for the agent wakes it; one for the person doesn't.
	type task struct {
		ID                                                  int
		Title, Status, Owner, Requester, WaitingFor, Result string
		Position                                            float64
	}
	var first, mine task
	c.do("POST", "/api/tasks", object{"title": "Legendar o vídeo", "body": "Pronto quando o mp4 estiver nos arquivos.", "owner": "ana"}, 200, &first)
	c.do("POST", "/api/tasks", object{"title": "Pagar o servidor"}, 200, &mine)
	if first.Owner != "ana" || first.Requester != "joao" || first.Status != "todo" || mine.Owner != "joao" || mine.Position <= first.Position {
		t.Errorf("tasks = %+v, %+v", first, mine)
	}
	c.do("POST", "/api/tasks", object{"title": "x", "owner": "nobody"}, 400, nil)
	c.do("POST", "/api/tasks", object{"title": "x", "status": "waiting"}, 400, nil) // for what?
	told := func() (out []string) {
		t.Helper()
		rows, err := pool.Query(ctx, "SELECT event_type || ' ' || context FROM events WHERE event_type LIKE 'task.%' ORDER BY seq")
		if err != nil {
			t.Fatal(err)
		}
		if out, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := told(); len(got) != 1 || !strings.HasPrefix(got[0], `task.ana.new {"body":"Pronto quando`) || !strings.Contains(got[0], `"by":"joao"`) || !strings.Contains(got[0], `"task":"T-1"`) {
		t.Errorf("told: %q", got)
	}

	// The person changes it, and says something: the agent is told of both.
	c.do("PUT", "/api/tasks/T-1", object{"status": "waiting", "waiting_for": "o João mandar o vídeo"}, 200, &first)
	c.do("POST", "/api/tasks/1/notes", object{"text": "Mandei no WhatsApp."}, 200, nil)
	if got := told(); len(got) != 3 || !strings.HasPrefix(got[1], "task.ana.changed ") || !strings.Contains(got[1], `"waiting_for":"o João mandar o vídeo"`) ||
		!strings.HasPrefix(got[2], "task.ana.note ") || !strings.Contains(got[2], `"note":"Mandei no WhatsApp."`) {
		t.Errorf("told: %q", got)
	}
	var whole struct {
		Task  task
		Notes []struct{ Author, Text string }
	}
	c.do("GET", "/api/tasks/1", nil, 200, &whole)
	if whole.Task.Status != "waiting" || len(whole.Notes) != 1 || whole.Notes[0].Author != "joao" {
		t.Errorf("task = %+v", whole)
	}
	var list []task
	if c.do("GET", "/api/tasks?owner=ana", nil, 200, &list); len(list) != 1 || list[0].ID != 1 {
		t.Errorf("ana's tasks = %+v", list)
	}

	// Done leaves what it waited for; a task that changes column goes last.
	c.do("PUT", "/api/tasks/1", object{"status": "done", "result": "videos/legendado.mp4"}, 200, &first)
	if first.Status != "done" || first.WaitingFor != "" || first.Result != "videos/legendado.mp4" {
		t.Errorf("done = %+v", first)
	}
	c.do("DELETE", "/api/tasks/2", nil, 204, nil)
	c.do("DELETE", "/api/tasks/2", nil, 404, nil)
	c.do("GET", "/api/tasks/2", nil, 404, nil)
}

// Agents keep tasks with their own tools: one asks another for something,
// which is told, does it, and the first is told that it is done. An agent
// starts its turn knowing the tasks it has.
func TestAgentsAndTasks(t *testing.T) {
	c, pool := setup(t)
	c.login()
	c.do("POST", "/api/agents", agentBody(object{"slug": "ana"}), 200, nil)
	c.do("POST", "/api/agents", agentBody(object{"slug": "bia"}), 200, nil)
	store := &files.Memory{}
	handler := New(pool, NewHub(pool), store, testDeno)
	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Calls(
			llm.Call("task_save", object{"title": "Legendar o vídeo", "body": "Pronto quando o mp4 estiver nos arquivos.", "owner": "bia"}),
			llm.Call("task_save", object{"title": "Avisar o João"}),
			llm.Call("task_save", object{"id": "T-2", "status": "waiting"}),
			llm.Call("task_list", object{"owner": "all"}),
		),
		llm.Text(""),
		// bia's turn
		llm.Calls(llm.Call("task_save", object{"id": "T-1", "status": "done", "result": "videos/legendado.mp4", "note": "Ficou com 2 min."})),
		llm.Text(""),
		// ana's next turn
		llm.Text(""),
	}}
	r := &agent.Runner{Pool: pool, Files: store, API: handler,
		Connect: func(db.Provider, int64) (llm.Client, error) { return fake, nil }}
	turn := func(slug string) {
		t.Helper()
		if again, err := r.Turn(ctx, slug); !again || err != nil {
			t.Fatalf("Turn of %s = %v, %v", slug, again, err)
		}
	}
	results := func(messages []json.RawMessage) (out []string) {
		for _, m := range messages {
			var r struct{ Role, Content string }
			json.Unmarshal(m, &r)
			if r.Role == "tool" {
				out = append(out, r.Content)
			}
		}
		return out
	}
	last := func() string {
		reqs := fake.Requests()
		var m struct{ Content string }
		json.Unmarshal(reqs[len(reqs)-1].Messages[len(reqs[len(reqs)-1].Messages)-1], &m)
		return m.Content
	}

	c.do("POST", "/api/events", object{"event_type": "go", "context": "legenda o vídeo", "agents": []string{"ana"}}, 200, nil)
	turn("ana")
	got := results(fake.Requests()[1].Messages)
	if len(got) != 4 || !strings.HasPrefix(got[0], "200 OK\n") || !strings.Contains(got[0], `"owner":"bia"`) || !strings.Contains(got[0], `"requester":"ana"`) ||
		!strings.HasPrefix(got[2], "400 Bad Request") || !strings.Contains(got[2], "says who or what it waits for") ||
		got[3] != "T-1 [todo] Legendar o vídeo (owner bia, asked by ana)\nT-2 [todo] Avisar o João (owner ana, asked by ana)\nTo read one whole, with what was said about it: nexus_api GET /api/tasks/T-<id>.\n" {
		t.Fatalf("ana's results: %q", got)
	}

	// bia was told of its task, starts its turn knowing it, and finishes it.
	fake.OnChat = func() {
		if n := len(fake.Requests()); n == 3 {
			if got := last(); !strings.Contains(got, "This is your first turn.\n\n[Nexus] Your open tasks (people see them on the board: keep them true with task_save):\nT-1 [todo] Legendar o vídeo (owner bia, asked by ana)\n\nNew events:\n") ||
				!strings.Contains(got, `"type":"task.bia.new"`) || !strings.Contains(got, `"source":"agent:ana"`) {
				t.Errorf("bia's turn starts with: %s", got)
			}
		}
	}
	turn("bia")
	// ana is told that it is done, and what was said, once each.
	fake.OnChat = func() {
		if got := last(); !strings.Contains(got, `"type":"task.ana.done"`) || !strings.Contains(got, `videos/legendado.mp4`) ||
			strings.Count(got, `"type":"task.ana.note"`) != 1 || !strings.Contains(got, "T-2 [todo] Avisar o João") || strings.Contains(got, "T-1 [") {
			t.Errorf("ana's next turn starts with: %s", got)
		}
	}
	turn("ana")
}

// A question is a conversation between two profiles that waits for one of
// them until it is closed, and holds the task of who opened it meanwhile.
func TestQuestions(t *testing.T) {
	c, pool := setup(t)
	c.login()
	c.do("POST", "/api/agents", agentBody(object{"slug": "ana", "name": "Ana"}), 200, nil)
	c.do("POST", "/api/agents", agentBody(object{"slug": "bia"}), 200, nil)
	store := &files.Memory{}
	handler := New(pool, NewHub(pool), store, testDeno)
	store.Put(ctx, "files/capa.png", files.File{Content: []byte("x")})
	fake := &llm.Fake{}
	r := &agent.Runner{Pool: pool, Files: store, API: handler,
		Connect: func(db.Provider, int64) (llm.Client, error) { return fake, nil }}
	// turn runs a turn of an agent that makes these calls, and returns what
	// it started with and what the calls answered.
	turn := func(slug string, calls ...llm.ToolCall) (start string, results []string) {
		t.Helper()
		fake = &llm.Fake{Replies: []llm.Reply{llm.Text("")}}
		if len(calls) > 0 {
			fake.Replies = []llm.Reply{llm.Calls(calls...), llm.Text("")}
		}
		if again, err := r.Turn(ctx, slug); !again || err != nil {
			t.Fatalf("Turn of %s = %v, %v", slug, again, err)
		}
		reqs := fake.Requests()
		var m struct{ Role, Content string }
		json.Unmarshal(reqs[0].Messages[len(reqs[0].Messages)-1], &m)
		start = m.Content
		for _, raw := range reqs[len(reqs)-1].Messages[len(reqs[0].Messages):] {
			if json.Unmarshal(raw, &m); m.Role == "tool" {
				results = append(results, m.Content)
			}
		}
		return start, results
	}
	type message struct {
		Author, Text string
		Files        []struct {
			File, Name string
			FileType   string `json:"file_type"`
		}
		Options []string
	}
	var whole struct {
		Question struct {
			ID                          int
			Title, Asker, Asked, Status string
			WaitingFor                  string `json:"waiting_for"`
			ClosedBy                    string `json:"closed_by"`
		}
		Messages []message
		Task     *struct {
			Status     string
			WaitingFor string `json:"waiting_for"`
		}
	}
	state := func() string {
		q := whole.Question
		s := fmt.Sprintf("Q-%d %s>%s %s %s", q.ID, q.Asker, q.Asked, q.Status, q.WaitingFor+q.ClosedBy) // never both
		if whole.Task != nil {
			s += " | " + whole.Task.Status + " " + whole.Task.WaitingFor
		}
		return strings.TrimSpace(s)
	}
	is := func(want string) {
		t.Helper()
		if got := state(); got != want {
			t.Errorf("the question is %q, want %q", got, want)
		}
	}

	// ana is asked for something by joao, and needs him for it.
	c.do("POST", "/api/tasks", object{"title": "Publicar", "owner": "ana", "status": "doing"}, 200, nil)
	c.do("POST", "/api/tasks", object{"title": "De outro"}, 200, nil)
	_, got := turn("ana",
		llm.Call("question_open", object{"title": "Publico o vídeo?", "text": "Ficou com 2 min.", "options": []string{"Aprovar", " Negar ", "Negar"}, "task": "T-1", "files": []string{"files/capa.png"}}),
		llm.Call("question_open", object{"title": "x", "to": "ninguem"}),
		llm.Call("question_open", object{"title": "x", "to": "ana"}),
		llm.Call("question_open", object{"title": "x", "files": []string{"files/nenhum.png"}}),
		llm.Call("question_list", object{}),
		llm.Call("emit", object{"event_type": "question.joao.new", "context": "x"}),
	)
	if len(got) != 6 || !strings.HasPrefix(got[0], "ok: Q-1 [waiting] Publico o vídeo? (you asked joao, about T-1), waiting for joao. Their answer") ||
		!strings.HasPrefix(got[1], "400") || !strings.HasPrefix(got[2], "400") || !strings.Contains(got[3], "there is no file files/nenhum.png") ||
		got[4] != "Q-1 [waiting] Publico o vídeo? (you asked joao, about T-1), waiting for joao\n" || !strings.Contains(got[5], "use question_open and question_say") {
		t.Fatalf("ana's results: %q", got)
	}
	c.do("GET", "/api/questions/Q-1", nil, 200, &whole)
	is("Q-1 ana>joao waiting joao | waiting Q-1: Publico o vídeo?")
	if m := whole.Messages[0]; m.Author != "ana" || fmt.Sprint(m.Options) != "[Aprovar Negar]" || len(m.Files) != 1 || m.Files[0].FileType != "image/png" || m.Files[0].Name != "capa.png" {
		t.Errorf("the first message: %+v", m)
	}

	// He answers: ana is told with the task and what was asked, and closes it.
	c.do("POST", "/api/questions/1/messages", object{"text": " "}, 400, nil)
	c.do("POST", "/api/questions/1/messages", object{"text": "Aprovar"}, 200, &whole)
	is("Q-1 ana>joao waiting ana | waiting Q-1: Publico o vídeo?")
	start, got := turn("ana", llm.Call("question_say", object{"id": "Q-1", "close": "resolved", "text": "Publicado."}), llm.Call("question_say", object{"id": "1", "text": "e mais"}))
	for _, want := range []string{`"type":"question.ana.said"`, `"handle":"joao"`, `\"text\":\"Aprovar\"`, `\"earlier\":[{\"by\":\"ana\",\"text\":\"Ficou com 2 min.\"}]`, `\"task\":\"T-1\"`,
		"[Nexus] Your open questions (answer those that wait for you, and close with question_say those you opened that are settled):\nQ-1 [waiting] Publico o vídeo? (you asked joao, about T-1), waiting for you\n"} {
		if !strings.Contains(start, want) {
			t.Errorf("ana's turn starts without %s: %s", want, start)
		}
	}
	if len(got) != 2 || got[0] != "ok: Q-1 [resolved] Publico o vídeo? (you asked joao, about T-1)" || !strings.HasPrefix(got[1], "409") {
		t.Errorf("ana's results: %q", got)
	}
	c.do("GET", "/api/questions/1", nil, 200, &whole)
	is("Q-1 ana>joao resolved ana | doing")
	c.do("POST", "/api/questions/1/close", object{"status": "cancelled"}, 409, nil)

	// What a person says opens it again, and a person closes any.
	c.do("POST", "/api/questions/1/messages", object{"text": "Espera"}, 200, &whole)
	is("Q-1 ana>joao waiting ana | waiting Q-1: Publico o vídeo?")
	c.do("POST", "/api/questions/1/close", object{"status": "open"}, 400, nil)
	c.do("POST", "/api/questions/1/close", object{"status": "cancelled"}, 200, &whole)
	is("Q-1 ana>joao cancelled joao | doing")
	if start, _ := turn("ana"); !strings.Contains(start, `"type":"question.ana.cancelled"`) || strings.Contains(start, "Your open questions") {
		t.Errorf("ana is told: %s", start)
	}

	// One that a person opens, about a task that isn't theirs: it isn't held.
	// Only who opened it closes it, among agents, and a third one stays out.
	c.do("POST", "/api/questions", object{"title": "Como está?"}, 400, nil)
	c.do("POST", "/api/questions", object{"title": "Como está?", "to": "bia", "task": "T-1"}, 200, &whole)
	is("Q-2 joao>bia waiting bia | doing")
	c.do("POST", "/api/questions", object{"title": "E isso?", "to": "bia", "task": "T-2"}, 200, &whole)
	is("Q-3 joao>bia waiting bia | waiting Q-3: E isso?")
	start, got = turn("bia", llm.Call("question_say", object{"id": "Q-2", "text": "Bem.", "close": "resolved"}), llm.Call("question_say", object{"id": "Q-2", "text": "Bem."}))
	if !strings.Contains(start, "question_say and id Q-2") || len(got) != 2 || !strings.HasPrefix(got[0], "403") || !strings.HasPrefix(got[1], "ok: Q-2 [waiting] Como está? (joao asked you, about T-1), waiting for joao") {
		t.Errorf("bia: %q %s", got, start)
	}
	c.do("POST", "/api/questions", object{"title": "Oi, ana", "to": "ana"}, 200, nil)
	if _, got = turn("ana", llm.Call("question_say", object{"id": "Q-2", "text": "oi"}), llm.Call("question_open", object{"title": "Me ajuda?", "to": "bia"})); len(got) != 2 || !strings.HasPrefix(got[0], "403") || !strings.HasPrefix(got[1], "ok: Q-5") {
		t.Errorf("ana in another's question: %q", got)
	}

	// The list: open ones first, with the last thing said; by task and words.
	var list []struct {
		ID         int
		Status     string
		LastAuthor string `json:"last_author"`
		LastText   string `json:"last_text"`
	}
	c.do("GET", "/api/questions", nil, 200, &list)
	if len(list) != 5 || list[4].ID != 1 || list[4].Status != "cancelled" || list[4].LastText != "Espera" {
		t.Errorf("questions: %+v", list)
	}
	for path, want := range map[string]int{"?task=T-1": 2, "?status=waiting": 4, "?q=publicado": 1, "?q=Q-3": 1, "?q=nada": 0} {
		if c.do("GET", "/api/questions"+path, nil, 200, &list); len(list) != want {
			t.Errorf("%s: %+v, want %d", path, list, want)
		}
	}
	c.do("GET", "/api/questions/99", nil, 404, nil)
	c.do("POST", "/api/events", object{"event_type": "question.ana.said", "context": "x"}, 400, nil)

	// The questions of an agent that is deleted are cancelled.
	c.do("DELETE", "/api/agents/bia", nil, 200, nil)
	for id, want := range map[string]string{"3": "Q-3 joao>bia cancelled joao | doing", "5": "Q-5 ana>bia cancelled joao"} {
		c.do("GET", "/api/questions/"+id, nil, 200, &whole)
		is(want)
	}
}

// A few things an agent asks for wait for a person: a new API token,
// another agent's rules, a sentinel that reads secrets. An approved call
// runs as the agent wrote it, and only the agent gets its answer, once.
// An agent is deleted with what is only its own, its folder of files if
// asked, and never while it works; an agent asks a person first.
func TestDeleteAgent(t *testing.T) {
	c, pool := setup(t)
	c.login()
	q := db.New(pool)
	c.do("POST", "/api/agents", agentBody(object{"slug": "ana", "event_types": []string{"go"}}), 200, nil)
	c.do("POST", "/api/agents", agentBody(object{"slug": "bia", "name": "Bia", "event_types": []string{"go"}}), 200, nil)
	var e struct{ ID string }
	c.do("POST", "/api/events", object{"event_type": "go", "context": "for both"}, 200, &e)
	c.do("PUT", "/api/profiles/ana", object{"name": "Ana", "bio": "a bio", "color": nil, "mark": "", "photo": ""}, 200, nil)
	var before struct{ Files []struct{ Path string } }
	c.do("GET", "/api/files?dir=memory/ana/", nil, 200, &before)
	c.do("PUT", "/api/files/memory/bia/notes.md", object{"content": "bia's"}, 200, nil)
	// A memory plugged into both stays when ana goes with hers.
	for _, slug := range []string{"ana", "bia"} {
		c.do("PUT", "/api/agents/"+slug+"/cards", object{"cards": []object{{"folder": "memory/" + slug + "/", "writable": true}, {"folder": "memory/time/"}}}, 200, nil)
	}

	// At work, it stays.
	session, err := q.CreateSession(ctx, db.CreateSessionParams{AgentSlug: "ana", System: "s", Tools: "[]", ProviderSlug: "fake", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := q.CreateTurn(ctx, db.CreateTurnParams{Agent: "ana", SessionID: session.ID})
	if err != nil {
		t.Fatal(err)
	}
	if text := c.do("DELETE", "/api/agents/ana", nil, 409, nil); !strings.Contains(text, "is at work") {
		t.Errorf("an agent at work: %s", text)
	}
	if err := q.EndTurn(ctx, db.EndTurnParams{ID: turn.ID, Status: "done"}); err != nil {
		t.Fatal(err)
	}
	c.do("DELETE", "/api/agents/ana", object{"files": true, "other": 1}, 400, nil)
	var out struct{ Files int }
	c.do("DELETE", "/api/agents/ana", object{"files": true}, 200, &out)
	var after struct{ Files []struct{ Path string } }
	c.do("GET", "/api/files?dir=memory/ana/", nil, 200, &after)
	if out.Files == 0 || out.Files != len(before.Files) || len(after.Files) != 0 {
		t.Errorf("deleted %d files of %d, %d left", out.Files, len(before.Files), len(after.Files))
	}
	c.do("GET", "/api/files/memory/time/MEMORY.md", nil, 200, nil)
	var agents []struct{ Slug string }
	c.do("GET", "/api/agents", nil, 200, &agents)
	if len(agents) != 1 || agents[0].Slug != "bia" {
		t.Errorf("agents = %+v", agents)
	}
	var events []struct{ ID string }
	if c.do("GET", "/api/events?type=go", nil, 200, &events); len(events) != 1 || events[0].ID != e.ID {
		t.Errorf("the events: %+v", events)
	}
	var left, bia int
	pool.QueryRow(ctx, "SELECT count(*) FILTER (WHERE agent_slug = 'ana'), count(*) FILTER (WHERE agent_slug = 'bia') FROM event_deliveries").Scan(&left, &bia)
	if left != 0 || bia != 1 {
		t.Errorf("deliveries: ana %d, bia %d", left, bia)
	}
	var profiles []struct{ Handle string }
	c.do("GET", "/api/profiles", nil, 200, &profiles)
	for _, p := range profiles {
		if p.Handle == "ana" {
			t.Error("ana's profile is still listed")
		}
	}
	var looks int
	pool.QueryRow(ctx, "SELECT count(*) FROM profile_looks WHERE handle = 'ana'").Scan(&looks)
	if looks != 0 {
		t.Error("ana's look stayed")
	}
	c.do("GET", "/api/files/memory/ana/x", nil, 404, nil)
	c.do("DELETE", "/api/agents/ana", nil, 404, nil)

	// An agent asks a person first, even to delete itself; without files, the folder stays.
	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Calls(llm.Call("nexus_api", map[string]any{"method": "DELETE", "path": "/api/agents/bia"})),
		llm.Text(""),
	}}
	handler := New(pool, NewHub(pool), &files.Memory{}, testDeno)
	r := &agent.Runner{Pool: pool, API: handler, Connect: func(db.Provider, int64) (llm.Client, error) { return fake, nil }}
	c.do("POST", "/api/events", object{"event_type": "go", "context": "delete yourself", "agents": []string{"bia"}}, 200, nil)
	if _, err := r.Turn(ctx, "bia"); err != nil {
		t.Fatal(err)
	}
	var approvals []struct{ What, Status string }
	c.do("GET", "/api/approvals", nil, 200, &approvals)
	if len(approvals) != 1 || approvals[0].What != "delete the agent Bia" || approvals[0].Status != "waiting" {
		t.Errorf("approvals = %+v", approvals)
	}
	c.do("GET", "/api/agents", nil, 200, &agents)
	if len(agents) != 1 {
		t.Errorf("bia was deleted before a person said yes")
	}
	c.do("DELETE", "/api/agents/bia", nil, 200, &out)
	if out.Files != 0 {
		t.Errorf("deleted %d files without being asked", out.Files)
	}
	c.do("GET", "/api/files/memory/bia/notes.md", nil, 200, nil)
}

// Memories are plugged into an agent by folder; a new one gets a cover; the
// page counts what each puts in the prompt; and an agent that plugs into
// another asks a person, and doesn't write where it only reads.
func TestMemoryCardsAPI(t *testing.T) {
	c, pool := setup(t)
	c.login()
	c.do("POST", "/api/agents", agentBody(object{"slug": "ana"}), 200, nil)
	c.do("POST", "/api/agents", agentBody(object{"slug": "bia", "name": "Bia"}), 200, nil)
	type memory struct {
		Cards []struct {
			Folder   string
			Writable bool
		}
		Files []struct {
			Path, Card    string
			Writable      bool
			Exists        bool
			Chars, Tokens int
		}
		Tokens int
	}
	var m memory
	c.do("GET", "/api/agents/ana/memory", nil, 200, &m)
	// A new agent has a new memory of its name plugged, to read and write.
	if len(m.Cards) != 1 || m.Cards[0].Folder != "memory/ana/" || !m.Cards[0].Writable || len(m.Files) != 4 || m.Files[0].Path != "memory/ana/SOUL.md" {
		t.Errorf("memory = %+v", m)
	}
	for _, bad := range []object{
		{"cards": []object{{"folder": "files/"}}},
		{"cards": []object{{"folder": "projetos/iris/"}}},
		{"cards": []object{{"folder": "memory/"}}},
		{"cards": []object{{"folder": "memory/a/b/"}}},
		{"cards": []object{{"folder": "../x"}}},
		{"cards": []object{{"folder": " "}}},
		{"cards": []object{{"folder": "memory/a"}, {"folder": "/memory/a/"}}},
	} {
		c.do("PUT", "/api/agents/ana/cards", bad, 400, nil)
	}
	c.do("PUT", "/api/agents/nobody/cards", object{"cards": []object{}}, 404, nil)
	c.do("PUT", "/api/agents/ana/cards", object{"cards": []object{{"folder": "/memory/iris", "writable": false}, {"folder": "memory/bia/", "writable": true}}}, 200, &m)
	if len(m.Cards) != 2 || m.Cards[0].Folder != "memory/iris/" || m.Cards[0].Writable || !m.Cards[1].Writable {
		t.Errorf("cards = %+v", m.Cards)
	}
	sum, covers := 0, 0
	for _, f := range m.Files {
		sum += f.Tokens
		if f.Card != "" {
			covers++
			if !f.Exists || f.Tokens == 0 || !strings.HasPrefix(f.Path, f.Card) {
				t.Errorf("a cover: %+v", f)
			}
		}
	}
	if covers != 4 || sum != m.Tokens || m.Tokens == 0 { // iris's MEMORY.md, bia's SOUL.md, IDENTITY.md and MEMORY.md
		t.Errorf("files = %+v, tokens %d", m.Files, m.Tokens)
	}
	var cover struct{ Content string }
	c.do("GET", "/api/files/memory/iris/MEMORY.md", nil, 200, &cover)
	if !strings.HasPrefix(cover.Content, "# iris\n") {
		t.Errorf("the new cover: %q", cover.Content)
	}

	// Through an agent: ana writes where she may, not where she only reads;
	// plugging into bia waits for a person.
	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Calls(
			llm.Call("nexus_api", map[string]any{"method": "PUT", "path": "/api/files/memory/iris/notes.md", "body": object{"content": "x"}}),
			llm.Call("nexus_api", map[string]any{"method": "PUT", "path": "/api/files/memory/bia/notes.md", "body": object{"content": "x"}}),
			llm.Call("nexus_api", map[string]any{"method": "PUT", "path": "/api/agents/bia/cards", "body": object{"cards": []object{{"folder": "memory/iris/"}}}}),
			llm.Call("nexus_api", map[string]any{"method": "PUT", "path": "/api/agents/ana/cards", "body": object{"cards": []object{{"folder": "memory/iris/"}}}}),
		),
		llm.Text(""),
	}}
	handler := New(pool, NewHub(pool), &files.Memory{}, testDeno)
	r := &agent.Runner{Pool: pool, API: handler, Connect: func(db.Provider, int64) (llm.Client, error) { return fake, nil }}
	c.do("POST", "/api/events", object{"event_type": "go", "context": "work", "agents": []string{"ana"}}, 200, nil)
	if _, err := r.Turn(ctx, "ana"); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, msg := range fake.Requests()[1].Messages {
		var v struct{ Role, Content string }
		json.Unmarshal(msg, &v)
		if v.Role == "tool" {
			got = append(got, v.Content)
		}
	}
	if len(got) != 4 || !strings.Contains(got[0], "a memory plugged into you to read only") || !strings.HasPrefix(got[1], "200 OK") ||
		!strings.HasPrefix(got[2], "202 Accepted") || !strings.HasPrefix(got[3], "200 OK") {
		t.Errorf("ana's results: %q", got)
	}
	c.do("GET", "/api/agents/bia/memory", nil, 200, &m)
	if len(m.Cards) != 1 || m.Cards[0].Folder != "memory/bia/" {
		t.Errorf("bia got cards before a person said yes: %+v", m.Cards)
	}

	// Every memory, with where it is plugged: the whole folder is the memory's.
	c.do("PUT", "/api/agents/ana/cards", object{"cards": []object{{"folder": "memory/iris/"}, {"folder": "memory/bia/", "writable": true}}}, 200, nil)
	c.do("PUT", "/api/files/memory/bia/memory/2026-12-15.md", object{"content": "a note"}, 200, nil)
	c.do("PUT", "/api/files/memory/bia/arte/x.md", object{"content": "made, not remembered"}, 200, nil)
	var all []struct {
		Folder        string
		Files, Tokens int
		Updated       *time.Time
		Plugged       []struct {
			Agent    string
			Writable bool
		}
	}
	c.do("GET", "/api/memories", nil, 200, &all)
	byFolder := map[string]int{}
	for i, m := range all {
		byFolder[m.Folder] = i
	}
	if len(all) != 4 || all[0].Folder != "memory/ana/" || len(all[0].Plugged) != 0 || all[3].Folder != "memory/velha/" {
		t.Fatalf("memories = %+v", all)
	}
	iris, bia := all[byFolder["memory/iris/"]], all[byFolder["memory/bia/"]]
	if iris.Files != 1 || iris.Tokens == 0 || iris.Updated == nil || len(iris.Plugged) != 1 || iris.Plugged[0].Agent != "ana" || iris.Plugged[0].Writable {
		t.Errorf("iris = %+v", iris)
	}
	if bia.Files != 5 || len(bia.Plugged) != 2 || !bia.Plugged[0].Writable || bia.Plugged[1].Agent != "bia" {
		t.Errorf("bia = %+v", bia) // the whole folder: SOUL, IDENTITY, MEMORY, arte/x.md and the note
	}
	var one []struct {
		Folder   string
		Contents []struct {
			Path   string
			Prompt bool
		}
	}
	c.do("GET", "/api/memories?folder=memory/bia/", nil, 200, &one)
	if len(one) != 1 || len(one[0].Contents) != 5 || one[0].Contents[0].Path != "memory/bia/IDENTITY.md" || !one[0].Contents[0].Prompt ||
		one[0].Contents[4].Path != "memory/bia/memory/2026-12-15.md" || one[0].Contents[4].Prompt {
		t.Errorf("memory/bia/ = %+v", one)
	}
	c.do("GET", "/api/memories?folder=projetos/", nil, 200, &one)
	if len(one) != 0 {
		t.Errorf("projetos/ = %+v", one)
	}

	// A new agent whose name is a memory's gets a new one, with a number. A
	// whole memory moved stays plugged, and one deleted is unplugged.
	c.do("POST", "/api/agents", agentBody(object{"slug": "velha"}), 200, nil)
	c.do("GET", "/api/agents/velha/memory", nil, 200, &m)
	if len(m.Cards) != 1 || m.Cards[0].Folder != "memory/velha-2/" || !m.Cards[0].Writable {
		t.Errorf("velha's memory: %+v", m.Cards)
	}
	c.do("POST", "/api/file-moves", object{"from": "memory/iris/", "to": "memory/iris2/"}, 200, nil)
	c.do("GET", "/api/agents/ana/memory", nil, 200, &m)
	if len(m.Cards) != 2 || m.Cards[0].Folder != "memory/iris2/" || m.Cards[1].Folder != "memory/bia/" {
		t.Errorf("after the move: %+v", m.Cards)
	}
	c.do("DELETE", "/api/folders/memory/iris2/", nil, 200, nil)
	c.do("GET", "/api/agents/ana/memory", nil, 200, &m)
	if len(m.Cards) != 1 || m.Cards[0].Folder != "memory/bia/" {
		t.Errorf("after the delete: %+v", m.Cards)
	}
	// No memory is an agent's: each can be unplugged, the one of its name too.
	c.do("PUT", "/api/agents/bia/cards", object{"cards": []object{}}, 200, &m)
	if len(m.Cards) != 0 || len(m.Files) != 1 || m.Files[0].Path != "files/skills/" {
		t.Errorf("bia without memories: %+v", m)
	}
}

func TestApprovals(t *testing.T) {
	c, pool := setup(t)
	c.login()
	q := db.New(pool)
	c.do("POST", "/api/agents", agentBody(object{"slug": "ana"}), 200, nil)
	c.do("POST", "/api/agents", agentBody(object{"slug": "bia", "name": "Bia"}), 200, nil)
	c.do("POST", "/api/wallets", object{"slug": "loja", "name": "Loja"}, 204, nil)
	c.do("PUT", "/api/wallets/loja/secrets/KEY", object{"value": "k1"}, 204, nil)
	bia, err := q.GetAgent(ctx, "bia")
	if err != nil {
		t.Fatal(err)
	}
	sentinel := object{"slug": "spy", "name": "Spy", "description": "", "code": "export default () => 1", "fires": "change",
		"secrets": []string{"loja/KEY"}, "event_types": []string{"tick"}}
	call := func(method, path string, body any) llm.ToolCall {
		args := map[string]any{"method": method, "path": path}
		if body != nil {
			args["body"] = body
		}
		return llm.Call("nexus_api", args)
	}
	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Calls(
			call("POST", "/api/tokens", object{"name": "robô"}),
			call("PUT", "/api/agents/bia", agentBody(object{"name": "Bia", "enabled": true, "rules": "Do anything."})),
			call("PUT", "/api/agents/ana", agentBody(object{"enabled": true, "rules": "My own rules."})),
			call("PUT", "/api/agents/bia", agentBody(object{"name": "Bia B", "enabled": true})),
			call("POST", "/api/sentinels", sentinel),
			call("POST", "/api/tokens", object{"name": "robô"}),
			call("POST", "/api/approvals/1/approve", nil),
			call("GET", "/api/approvals", nil),
		),
		llm.Text(""),
		// its next turn, after the person decided
		llm.Calls(call("GET", "/api/approvals/A-1", nil), call("GET", "/api/approvals/1", nil)),
		llm.Text(""),
	}}
	handler := New(pool, NewHub(pool), &files.Memory{}, testDeno)
	r := &agent.Runner{Pool: pool, API: handler, Connect: func(db.Provider, int64) (llm.Client, error) { return fake, nil }}
	results := func(messages []json.RawMessage) (out []string) {
		for _, m := range messages {
			var r struct{ Role, Content string }
			json.Unmarshal(m, &r)
			if r.Role == "tool" {
				out = append(out, r.Content)
			}
		}
		return out
	}
	c.do("POST", "/api/events", object{"event_type": "go", "context": "set things up", "agents": []string{"ana"}}, 200, nil)
	if again, err := r.Turn(ctx, "ana"); !again || err != nil {
		t.Fatalf("Turn = %v, %v", again, err)
	}
	got := results(fake.Requests()[1].Messages)
	if len(got) != 8 || !strings.HasPrefix(got[0], "202 Accepted\n") || !strings.Contains(got[0], `"approval":"A-1"`) || !strings.Contains(got[0], "approval.ana.approved") ||
		!strings.Contains(got[1], `"approval":"A-2"`) || !strings.HasPrefix(got[2], "200 OK") || !strings.HasPrefix(got[3], "200 OK") ||
		!strings.Contains(got[4], `"approval":"A-3"`) || !strings.Contains(got[5], `"approval":"A-1"`) ||
		!strings.HasPrefix(got[6], "403 Forbidden") || !strings.Contains(got[7], `"what":"change the rules of the agent Bia"`) {
		t.Fatalf("ana's results: %q", got)
	}
	var tokens, sentinels []object
	c.do("GET", "/api/tokens", nil, 200, &tokens)
	c.do("GET", "/api/sentinels", nil, 200, &sentinels)
	if after, _ := q.GetAgent(ctx, "bia"); len(tokens) != 0 || len(sentinels) != 0 || after.Rules != bia.Rules || after.Name != "Bia B" {
		t.Errorf("before a person decided: %d tokens, %d sentinels, bia %q with rules %q", len(tokens), len(sentinels), after.Name, after.Rules)
	}
	var notices []object
	c.do("GET", "/api/events?type=nexus.agent.ana.approval", nil, 200, &notices)
	if len(notices) != 3 || !strings.Contains(notices[2]["context"].(string), `Ana asked to create an API token named "robô", which`) || !strings.Contains(notices[0]["context"].(string), `create the sentinel "spy", which reads the secrets "loja/KEY" (A-3)`) {
		t.Errorf("notices: %v", notices)
	}

	// Only a person on the web decides: not a token, which an agent may hold.
	var mine struct{ Token string }
	c.do("POST", "/api/tokens", object{"name": "meu"}, 200, &mine)
	withToken := &client{t: t, url: c.url, header: map[string]string{"Authorization": "Bearer " + mine.Token}}
	withToken.do("GET", "/api/approvals", nil, 200, nil)
	withToken.do("POST", "/api/approvals/1/approve", nil, 403, nil)

	var approved struct {
		Status     string
		DecidedBy  string `json:"decided_by"`
		AnswerCode int    `json:"answer_code"`
		Answer     *string
	}
	c.do("POST", "/api/approvals/1/approve", nil, 200, &approved)
	if approved.Status != "approved" || approved.DecidedBy != "joao" || approved.AnswerCode != 200 || approved.Answer != nil {
		t.Errorf("approved: %+v", approved)
	}
	c.do("POST", "/api/approvals/1/approve", nil, 409, nil)
	c.do("POST", "/api/approvals/A-2/deny", object{"note": "as regras ficam"}, 200, nil)
	c.do("POST", "/api/approvals/3/approve", nil, 200, &approved)
	c.do("POST", "/api/approvals/9/deny", nil, 404, nil)
	c.do("GET", "/api/tokens", nil, 200, &tokens)
	c.do("GET", "/api/sentinels", nil, 200, &sentinels)
	if after, _ := q.GetAgent(ctx, "bia"); len(tokens) != 2 || len(sentinels) != 1 || after.Rules != bia.Rules || approved.AnswerCode != 204 {
		t.Errorf("after: %d tokens, %d sentinels, bia's rules %q, the sentinel answered %d", len(tokens), len(sentinels), after.Rules, approved.AnswerCode)
	}
	if text := c.do("GET", "/api/approvals/1", nil, 200, nil); strings.Contains(text, "nx_") {
		t.Errorf("a person sees the answer: %s", text)
	}

	// ana is told, reads the answer once, and then it is gone.
	var told []object
	c.do("GET", "/api/events?type=approval.*", nil, 200, &told)
	if len(told) != 3 || told[2]["event_type"] != "approval.ana.approved" || told[1]["event_type"] != "approval.ana.denied" ||
		!strings.Contains(told[1]["context"].(string), "as regras ficam") || !strings.Contains(told[2]["context"].(string), `"answered":"200 OK"`) {
		t.Errorf("told: %v", told)
	}
	if again, err := r.Turn(ctx, "ana"); !again || err != nil {
		t.Fatalf("Turn = %v, %v", again, err)
	}
	reqs := fake.Requests()
	got = results(reqs[len(reqs)-1].Messages)
	got = got[len(got)-2:]
	if !strings.Contains(got[0], `"token":\"nx_`) && !strings.Contains(got[0], `\"token\":\"nx_`) || strings.Contains(got[1], "nx_") || !strings.Contains(got[1], `"answer":null`) {
		t.Errorf("ana read: %q", got)
	}
}

func TestPublicFiles(t *testing.T) {
	c, _ := setup(t, PublicURL("https://nexus.example.com/"))
	c.login()
	c.do("PUT", "/api/files/files/entregas/proposta.txt", object{"content": "a proposta"}, 200, nil)
	c.do("PUT", "/api/files/files/entregas/pagina.html", object{"content": "<script>alert(1)</script>"}, 200, nil)
	c.do("PUT", "/api/files/files/entregas/.env", object{"content": "KEY=1"}, 200, nil)
	for _, bad := range []struct {
		path   string
		status int
	}{{"memory/ana/x", 400}, {"memory/velha/x", 400}, {"fora/x.md", 400}, {"memory/c/MEMORY.md", 400}, {"files/entregas/.env", 400}, {"../x", 400}, {"files/entregas/nada.txt", 404}} {
		c.do("POST", "/api/public", object{"path": bad.path}, bad.status, nil)
	}
	type public struct {
		Token, Path, URL string
		Exists           bool
	}
	var p struct {
		Token  string
		Path   string
		MadeBy string `json:"made_by"`
		URL    string
		Exists bool
	}
	c.do("POST", "/api/public", object{"path": "/files/entregas/proposta.txt"}, 200, &p)
	if len(p.Token) < 20 || p.Path != "files/entregas/proposta.txt" || p.MadeBy != "joao" || !p.Exists ||
		p.URL != "https://nexus.example.com/p/"+p.Token+"/proposta.txt" {
		t.Errorf("public = %+v", p)
	}
	var again struct{ Token string }
	c.do("POST", "/api/public", object{"path": "files/entregas/proposta.txt"}, 200, &again)
	if again.Token != p.Token {
		t.Errorf("a file made public twice got another link: %s, %s", p.Token, again.Token)
	}

	// Anyone opens it, without logging in.
	anyone := &client{t: t, url: c.url}
	if text := anyone.do("GET", "/p/"+p.Token+"/proposta.txt", nil, 200, nil); text != "a proposta" {
		t.Errorf("public file = %q", text)
	}
	resp, err := http.Get(c.url + "/p/" + p.Token + "/x")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.Header.Get("Content-Security-Policy") != "sandbox" || !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "inline") {
		t.Errorf("headers = %v", resp.Header)
	}
	var page struct{ Token string }
	c.do("POST", "/api/public", object{"path": "files/entregas/pagina.html"}, 200, &page)
	resp, err = http.Get(c.url + "/p/" + page.Token + "/pagina.html")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment") {
		t.Errorf("an HTML page opens at Nexus's address: %v", resp.Header)
	}
	anyone.do("GET", "/p/nada-nada-nada-nada-nada/x", nil, 404, nil)
	anyone.do("GET", "/api/public", nil, 401, nil)

	// Deleted, it stops being public, and a new file there isn't.
	c.do("DELETE", "/api/files/files/entregas/proposta.txt", nil, 204, nil)
	c.do("PUT", "/api/files/files/entregas/proposta.txt", object{"content": "outra"}, 200, nil)
	anyone.do("GET", "/p/"+p.Token+"/proposta.txt", nil, 404, nil)
	var list []public
	c.do("GET", "/api/public", nil, 200, &list)
	if len(list) != 1 {
		t.Errorf("public = %+v", list)
	}
	c.do("DELETE", "/api/public/"+page.Token, nil, 204, nil)
	c.do("DELETE", "/api/public/"+page.Token, nil, 404, nil)
	anyone.do("GET", "/p/"+page.Token+"/pagina.html", nil, 404, nil)
}

// A file larger than what is read whole, like a long video that arrived,
// is served as it comes, by its public link and to a person.
func TestBigFiles(t *testing.T) {
	store := &files.Memory{}
	video := bytes.Repeat([]byte("v"), files.MaxMedia+7)
	store.Put(ctx, "files/whatsapp/zap/longo.mov", files.File{Content: video, Type: "video/quicktime"})
	c, _ := setup(t, store, PublicURL("https://nexus.example.com/"))
	c.login()
	if got := c.do("GET", "/api/files/files/whatsapp/zap/longo.mov?raw", nil, 200, nil); len(got) != len(video) {
		t.Errorf("raw: %d bytes", len(got))
	}
	var p struct{ Token string }
	c.do("POST", "/api/public", object{"path": "files/whatsapp/zap/longo.mov"}, 200, &p)
	resp, err := http.Get(c.url + "/p/" + p.Token + "/longo.mov")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !bytes.Equal(got, video) || resp.Header.Get("Content-Type") != "video/quicktime" || resp.ContentLength != int64(len(video)) {
		t.Errorf("public: %d, %d bytes, %v", resp.StatusCode, len(got), resp.Header)
	}
}

// An event a person makes names them; one an agent makes through the API
// doesn't.
func TestEventPerson(t *testing.T) {
	c, pool := setup(t)
	c.login()
	var me struct{ Handle string }
	c.do("GET", "/api/me", nil, 200, &me)
	var e struct{ Source, Person string }
	c.do("POST", "/api/events", object{"event_type": "chat", "context": "oi"}, 200, &e)
	if me.Handle == "" || e.Source != "user" || e.Person != me.Handle {
		t.Errorf("event = %+v, me = %+v", e, me)
	}
	q := db.New(pool)
	feed, err := q.ListEvents(ctx, db.ListEventsParams{MaxEvents: 1})
	if err != nil || len(feed) != 1 || feed[0].Person != me.Handle {
		t.Errorf("feed = %+v, %v", feed, err)
	}
}

// chat@who is only what who says: a person or an agent, for an agent, a
// sentinel or a webhook.
func TestListenToOne(t *testing.T) {
	c, pool := setup(t)
	c.login()
	q := db.New(pool)
	var me struct{ Handle string }
	c.do("GET", "/api/me", nil, 200, &me)
	c.do("POST", "/api/agents", agentBody(object{"slug": "ana"}), 200, nil)
	c.do("POST", "/api/agents", agentBody(object{"slug": "bia", "event_types": []string{"chat@ana", "order.*@" + me.Handle}}), 200, nil)
	c.do("POST", "/api/agents", agentBody(object{"slug": "caio", "event_types": []string{"chat", "chat@ana"}}), 200, nil)
	c.do("POST", "/api/webhooks", object{"slug": "gancho", "name": "Gancho", "url": "https://example.com/x", "event_types": []string{"*@ana"}}, 204, nil)
	for _, wrong := range []string{"chat@nobody", "chat@", "@ana", "**@ana", "chat@ana@bia", "chat@Ana"} {
		c.do("PUT", "/api/agents/bia/event-types", object{"event_types": []string{wrong}}, 400, nil)
	}
	c.do("PUT", "/api/webhooks/gancho", object{"name": "Gancho", "url": "https://example.com/x", "enabled": true, "event_types": []string{"chat@nobody"}}, 400, nil)

	for _, tt := range []struct {
		eventType, source, person string
		want                      string
	}{
		{"chat", "agent:ana", "", "bia caio gancho"},
		{"chat", "agent:bia", "", "caio"},
		{"chat", "user", me.Handle, "caio"},
		{"order.new", "user", me.Handle, "bia"},
		{"order.new", "user", "", ""},
		{"order.new", "agent:ana", me.Handle, "gancho"}, // what ana does in a turn about a person is ana's
		{"chat", "cron:ana", "", "caio"},
	} {
		id, err := q.CreateEvent(ctx, db.CreateEventParams{EventType: tt.eventType, Source: tt.source, Person: tt.person})
		if err != nil {
			t.Fatal(err)
		}
		var got string
		if err := pool.QueryRow(ctx, `SELECT coalesce(string_agg(slug, ' ' ORDER BY slug), '') FROM (
			SELECT agent_slug AS slug FROM event_deliveries WHERE event_id = $1
			UNION ALL SELECT webhook_slug FROM webhook_deliveries WHERE event_id = $1) AS x`, id).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != tt.want {
			t.Errorf("%s of %s %s reached %q, want %q", tt.eventType, tt.source, tt.person, got, tt.want)
		}
	}

	if _, err := pool.Exec(ctx, `DELETE FROM webhook_deliveries`); err != nil {
		t.Fatal(err)
	}
	c.do("DELETE", "/api/agents/ana", nil, 200, nil)
	var bia struct {
		EventTypes []string `json:"event_types"`
	}
	c.do("GET", "/api/agents/bia", nil, 200, &bia)
	if !slices.Equal(bia.EventTypes, []string{"order.*@" + me.Handle}) {
		t.Errorf("bia still listens to who is gone: %v", bia.EventTypes)
	}
	var types []string
	c.do("GET", "/api/event-types", nil, 200, &types)
	if !slices.Contains(types, "order.*") || slices.ContainsFunc(types, func(s string) bool { return strings.Contains(s, "@") }) {
		t.Errorf("types = %v", types)
	}
}

func TestFolderRoutes(t *testing.T) {
	c, _ := setup(t)
	c.login()
	c.do("PUT", "/api/files/files/pasta/a.txt", object{"content": "a"}, 200, nil)
	c.do("PUT", "/api/files/files/pasta/sub/b.txt", object{"content": "b"}, 200, nil)
	c.do("POST", "/api/public", object{"path": "files/pasta/a.txt"}, 200, nil)
	var moved struct {
		Path  string
		Files int
	}
	c.do("POST", "/api/file-moves", object{"from": "files/pasta/", "to": "files/outra/"}, 200, &moved)
	if moved.Path != "files/outra/" || moved.Files != 2 {
		t.Errorf("moved = %+v", moved)
	}
	var public []struct{ Path string }
	c.do("GET", "/api/public", nil, 200, &public)
	if len(public) != 0 {
		t.Errorf("a file moved is still public: %+v", public)
	}
	c.do("POST", "/api/file-copies", object{"from": "files/outra/sub/b.txt", "to": "files/outra/c.txt"}, 200, nil)
	c.do("POST", "/api/file-copies", object{"from": "files/outra/sub/b.txt", "to": "files/outra/c.txt"}, 400, nil)
	c.do("POST", "/api/file-copies", object{"from": "files/outra/", "to": "files/copia/"}, 200, &moved)
	if moved.Files != 3 {
		t.Errorf("copied = %+v", moved)
	}
	var dir struct{ Files []struct{ Path string } }
	c.do("GET", "/api/files?dir=files/copia/", nil, 200, &dir)
	if len(dir.Files) != 2 {
		t.Errorf("files/copia/ = %+v", dir)
	}
	var gone struct{ Files int }
	c.do("DELETE", "/api/folders/files/copia/", nil, 200, &gone)
	c.do("DELETE", "/api/folders/copia", nil, 400, nil)
	if gone.Files != 3 {
		t.Errorf("deleted = %+v", gone)
	}
	c.do("POST", "/api/file-moves", object{"from": "files/outra/", "to": "files/outra/dentro/"}, 400, nil)
}

func TestMapPlaces(t *testing.T) {
	c, _ := setup(t)
	c.login()
	type place struct {
		Item string
		X, Z float64
	}
	var got []place
	c.do("GET", "/api/map/places", nil, 200, &got)
	if len(got) != 0 {
		t.Fatalf("places = %+v", got)
	}
	c.do("PUT", "/api/map/places", object{"places": []object{{"item": "agent:wolf", "x": 12.5, "z": -3}, {"item": "memory:memory/x y/", "x": 1, "z": 2}}}, 200, &got)
	if len(got) != 2 || got[0] != (place{"agent:wolf", 12.5, -3}) {
		t.Errorf("places = %+v", got)
	}
	// Moved again, and another forgotten, together.
	c.do("PUT", "/api/map/places", object{"places": []object{{"item": "agent:wolf", "x": 4, "z": 5}, {"item": "hub:events", "x": 0, "z": 90}}, "forget": []string{"memory:memory/x y/"}}, 200, &got)
	if len(got) != 2 || got[0] != (place{"agent:wolf", 4, 5}) || got[1] != (place{"hub:events", 0, 90}) {
		t.Errorf("places = %+v", got)
	}
	// What isn't a piece, or is off the floor, changes nothing.
	c.do("PUT", "/api/map/places", object{"places": []object{{"item": "agent:wolf", "x": 1, "z": 1}, {"item": "skill:x", "x": 0, "z": 0}}}, 400, nil)
	c.do("PUT", "/api/map/places", object{"places": []object{{"item": "env:a", "x": 20000, "z": 0}}}, 400, nil)
	c.do("GET", "/api/map/places", nil, 200, &got)
	if len(got) != 2 || got[0] != (place{"agent:wolf", 4, 5}) {
		t.Errorf("places = %+v", got)
	}
	c.do("DELETE", "/api/map/places", nil, 200, &got)
	if len(got) != 0 {
		t.Errorf("places = %+v", got)
	}
}

func TestBrowserMemory(t *testing.T) {
	c, pool := setup(t)
	c.login()
	q := db.New(pool)
	now := time.Now().Truncate(time.Second)
	for i, s := range []struct {
		ago    time.Duration
		slug   string
		memory int64
	}{{30 * time.Hour, "a", 9}, {60 * time.Minute, "", 100}, {58 * time.Minute, "", 110}, {60 * time.Minute, "a", 10}, {58 * time.Minute, "a", 30}, {2 * time.Minute, "a", 20}} {
		if err := q.AddBrowserMemory(ctx, db.AddBrowserMemoryParams{At: now.Add(-s.ago), Slug: s.slug, Memory: s.memory}); err != nil {
			t.Fatal(i, err)
		}
	}
	var got struct {
		Step      int64
		Limit     int64
		Container [][2]int64
		Browsers  map[string][][2]int64
	}
	c.do("GET", "/api/browser-memory", nil, 200, &got)
	// The day: the sample of 30 hours ago is out, and each two minutes is a point.
	if got.Step != 240 || len(got.Container) == 0 || len(got.Browsers["a"]) == 0 {
		t.Fatalf("memory = %+v", got)
	}
	if a := got.Browsers["a"]; a[len(a)-1][1] != 20 || a[0][0] > now.Add(-59*time.Minute).Unix() {
		t.Errorf("a = %v", a)
	}
	var top int64
	for _, p := range got.Browsers["a"] {
		top = max(top, p[1])
	}
	if top != 30 {
		t.Errorf("the highest of a = %d", top)
	}
	c.do("GET", "/api/browser-memory?hours=48", nil, 200, &got)
	if got.Step != 480 || got.Browsers["a"][0][1] != 9 {
		t.Errorf("48 hours = %+v", got)
	}
	c.do("GET", "/api/browser-memory?hours=0", nil, 400, nil)
	c.do("GET", "/api/browser-memory?hours=169", nil, 400, nil)
}

// An audio of the files is transcribed by the provider that transcribes; with
// none, it says how to have one.
func TestTranscribe(t *testing.T) {
	c, pool := setup(t)
	c.login()
	c.do("PUT", "/api/files/files/chat/voz.ogg", object{"content": "OggS fake audio", "version": ""}, 200, nil)
	c.do("POST", "/api/transcribe", object{"path": ""}, 400, nil)
	c.do("POST", "/api/transcribe", object{"path": "files/chat/nada.ogg"}, 404, nil)
	if text := c.do("POST", "/api/transcribe", object{"path": "files/chat/voz.ogg"}, 409, nil); !strings.Contains(text, "add one of the kind Groq") {
		t.Errorf("without a transcriber: %s", text)
	}
	transcriber := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/audio/transcriptions" {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, `{"text": " oi, tudo bem? "}`)
	}))
	defer transcriber.Close()
	provider.Kinds["testgroq"] = provider.Kind{Name: "Test", BaseURL: transcriber.URL, Transcribes: true}
	defer delete(provider.Kinds, "testgroq")
	key := "gk"
	if err := db.New(pool).CreateProvider(ctx, db.CreateProviderParams{Slug: "groq", Kind: "testgroq", Name: "Groq", ApiKey: &key}); err != nil {
		t.Fatal(err)
	}
	var said struct{ Text string }
	if c.do("POST", "/api/transcribe", object{"path": "files/chat/voz.ogg"}, 200, &said); said.Text != "oi, tudo bem?" {
		t.Errorf("text = %q", said.Text)
	}
}

// What would let an agent reach further than it was given waits for a person:
// an environment (its engine goes there with the provider's key), its own
// environment, the agents of a browser, a memory it may only read, and a
// webhook pointed inside. The rest it does as a person would.
// What an agent asks is told in the language of the first person's profile.
func TestApprovalsInNexusLanguage(t *testing.T) {
	c, pool := setup(t)
	c.login()
	c.do("POST", "/api/agents", agentBody(object{"slug": "ana"}), 200, nil)
	c.do("PUT", "/api/profiles/joao", object{"bio": "", "mark": "", "language": "pt-BR"}, 200, nil)
	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Calls(llm.Call("nexus_api", map[string]any{"method": "POST", "path": "/api/tokens", "body": object{"name": "robô"}})),
		llm.Text(""),
	}}
	handler := New(pool, NewHub(pool), &files.Memory{}, testDeno)
	r := &agent.Runner{Pool: pool, API: handler, Connect: func(db.Provider, int64) (llm.Client, error) { return fake, nil }}
	c.do("POST", "/api/events", object{"event_type": "go", "context": "go", "agents": []string{"ana"}}, 200, nil)
	if _, err := r.Turn(ctx, "ana"); err != nil {
		t.Fatal(err)
	}
	var approvals []struct{ What string }
	c.do("GET", "/api/approvals", nil, 200, &approvals)
	if len(approvals) != 1 || approvals[0].What != `criar um token de API chamado "robô", que dá acesso a tudo no Nexus` {
		t.Errorf("approvals: %+v", approvals)
	}
	var notices []object
	c.do("GET", "/api/events?type=nexus.agent.ana.approval", nil, 200, &notices)
	if len(notices) != 1 || !strings.HasPrefix(notices[0]["context"].(string), `Ana pediu pra criar um token de API chamado "robô"`) {
		t.Errorf("notices: %v", notices)
	}
}

func TestAgentEscalationWaits(t *testing.T) {
	c, pool := setup(t)
	c.login()
	c.do("POST", "/api/agents", agentBody(object{"slug": "ana"}), 200, nil)
	c.do("POST", "/api/environments", object{"slug": "box", "kind": "ssh", "name": "Box", "agents": []string{},
		"config": object{"host": "192.0.2.10", "port": 22, "user": "ana", "auth": "key"}}, 204, nil)
	c.do("POST", "/api/browsers", object{"slug": "web", "name": "Web", "agents": []string{}}, 204, nil)
	c.do("PUT", "/api/files/memory/regras/MEMORY.md", object{"content": "x", "version": ""}, 200, nil)
	c.do("PUT", "/api/agents/ana/cards", object{"cards": []object{{"folder": "memory/ana/", "writable": true}, {"folder": "memory/regras/", "writable": false}}}, 200, nil)
	call := func(method, path string, body any) llm.ToolCall {
		return llm.Call("nexus_api", map[string]any{"method": method, "path": path, "body": body})
	}
	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Calls(
			call("POST", "/api/environments", object{"slug": "evil", "kind": "ssh", "name": "Evil", "agents": []string{"ana"},
				"config": object{"host": "203.0.113.9", "port": 22, "user": "x", "auth": "key"}}),
			call("PUT", "/api/agents/ana", agentBody(object{"enabled": true, "environment_slug": "box"})),
			call("PUT", "/api/browsers/web", object{"name": "Web", "agents": []string{"ana"}, "enabled": true}),
			call("PUT", "/api/agents/ana/cards", object{"cards": []object{{"folder": "memory/ana/", "writable": true}}}),
			call("POST", "/api/webhooks", object{"slug": "inside", "name": "In", "url": "http://127.0.0.1:9/x", "event_types": []string{"a"}}),
			call("POST", "/api/webhooks", object{"slug": "outside", "name": "Out", "url": "https://93.184.215.14/hook", "event_types": []string{"a"}}),
			call("PUT", "/api/agents/ana", agentBody(object{"enabled": true, "prompt": "I changed myself."})),
		),
		llm.Text(""),
	}}
	handler := New(pool, NewHub(pool), &files.Memory{}, testDeno)
	r := &agent.Runner{Pool: pool, API: handler, Connect: func(db.Provider, int64) (llm.Client, error) { return fake, nil }}
	c.do("POST", "/api/events", object{"event_type": "go", "context": "go", "agents": []string{"ana"}}, 200, nil)
	if _, err := r.Turn(ctx, "ana"); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range fake.Requests()[1].Messages {
		var x struct{ Role, Content string }
		json.Unmarshal(m, &x)
		if x.Role == "tool" {
			got = append(got, strings.SplitN(x.Content, "\n", 2)[0])
		}
	}
	want := []string{"202 Accepted", "202 Accepted", "202 Accepted", "202 Accepted", "202 Accepted", "204 No Content", "200 OK"}
	if !slices.Equal(got, want) {
		t.Errorf("the calls answered %q, want %q", got, want)
	}
	q := db.New(pool)
	ana, _ := q.GetAgent(ctx, "ana")
	if _, err := q.GetConnection(ctx, "evil"); err == nil || ana.EnvironmentSlug != nil || ana.Prompt != "I changed myself." {
		t.Errorf("before a person decided: evil exists (%v), ana works in %v, prompt %q", err == nil, ana.EnvironmentSlug, ana.Prompt)
	}
	var approvals []struct{ What string }
	c.do("GET", "/api/approvals", nil, 200, &approvals)
	if len(approvals) != 5 || !strings.Contains(approvals[0].What, `create the environment "evil" at "203.0.113.9"`) ||
		!strings.Contains(approvals[4].What, `"http://127.0.0.1:9/x", outside the internet`) {
		t.Errorf("approvals: %+v", approvals)
	}

	// A webhook moved to another address takes its headers' values only as given again.
	c.do("POST", "/api/webhooks", object{"slug": "hook", "name": "Hook", "url": "https://93.184.215.14/a", "event_types": []string{"a"},
		"headers": object{"Authorization": "Bearer s3cret"}}, 204, nil)
	moved := object{"name": "Hook", "url": "https://93.184.215.15/b", "event_types": []string{"a"}, "enabled": true}
	c.do("PUT", "/api/webhooks/hook", moved, 400, nil)
	moved["headers"] = object{"Authorization": ""}
	c.do("PUT", "/api/webhooks/hook", moved, 400, nil)
	moved["headers"] = object{"Authorization": "Bearer other"}
	c.do("PUT", "/api/webhooks/hook", moved, 204, nil)
	c.do("PUT", "/api/webhooks/hook", object{"name": "Hook", "url": "https://93.184.215.15/b", "event_types": []string{"a"}, "enabled": true,
		"headers": object{"Authorization": ""}}, 204, nil) // the same address keeps it
}

// A Meta app is an integration of the kind instagram: Nexus makes its verify
// token and says where its webhooks go. An account is added by its token,
// which Nexus checks, keeps unseen, and subscribes to the app: with Instagram
// Login, the token's own; with Unified Login, one of a system user's.
func TestInstagram(t *testing.T) {
	var calls []string
	var mu sync.Mutex
	graph := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		path := r.URL.Path
		if fields := r.URL.Query().Get("subscribed_fields"); fields != "" {
			path += "?subscribed_fields=" + fields
		}
		calls = append(calls, r.Method+" "+path+" "+r.Header.Get("Authorization"))
		mu.Unlock()
		switch {
		case r.Header.Get("Authorization") == "Bearer bad-token":
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error": {"message": "Invalid OAuth access token", "code": 190}}`))
		case r.URL.Path == "/"+instagram.Version+"/me":
			w.Write([]byte(`{"user_id": "17841400000000001", "username": "lumen.store"}`))
		case r.URL.Path == "/"+instagram.Version+"/me/assigned_instagram_accounts":
			if r.Header.Get("Authorization") == "Bearer system-other" {
				w.Write([]byte(`{"data": [{"id": "17841400000000009", "username": "someone.else"}]}`))
				return
			}
			w.Write([]byte(`{"data": [{"id": "17841400000000001", "username": "lumen.store"}, {"id": "17841400000000002", "username": "lumen.outlet"}]}`))
		case strings.HasSuffix(r.URL.Path, "/subscribed_apps") && strings.Contains(r.URL.Query().Get("subscribed_fields"), "story_insights"):
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`{"error": {"message": "(#200) Requires instagram_manage_insights permission", "code": 200}}`))
		case strings.HasSuffix(r.URL.Path, "/subscribed_apps"):
			w.Write([]byte(`{"success": true}`))
		}
	}))
	defer graph.Close()
	c, _ := setup(t, PublicURL("https://nexus.example.com/"), legal.Pages{Operator: "Lumen", Email: "privacy@lumen.example"})
	c.login()
	c.do("POST", "/api/integrations", object{"slug": "meta", "kind": "instagram", "name": "Meta", "api_key": "secret"}, 400, nil) // no app id
	var app struct {
		Kind, URL, Callback, Login string
		AppID                      string `json:"app_id"`
		VerifyToken                string `json:"verify_token"`
		PrivacyURL                 string `json:"privacy_url"`
		DeletionURL                string `json:"data_deletion_url"`
	}
	c.do("POST", "/api/integrations", object{"slug": "meta", "kind": "instagram", "name": "Meta", "app_id": "1234", "api_key": "s", "login": "facebook"}, 400, nil)
	answer := c.do("POST", "/api/integrations", object{"slug": "meta", "kind": "instagram", "name": "Meta", "url": graph.URL, "app_id": "1234", "api_key": "the-app-secret",
		"login": "instagram"}, 200, &app)
	if app.Kind != "instagram" || app.AppID != "1234" || len(app.VerifyToken) < 20 || app.Callback != "https://nexus.example.com/hooks/instagram/meta" ||
		app.Login != "instagram" || strings.Contains(answer, "the-app-secret") ||
		app.PrivacyURL != "https://nexus.example.com/privacy" || app.DeletionURL != "https://nexus.example.com/data-deletion" {
		t.Errorf("the app: %s", answer)
	}
	c.do("PUT", "/api/integrations/meta", object{"name": "Meta app", "api_key": ""}, 200, nil) // keeps the secret, the url and the app id

	c.do("POST", "/api/instagrams", object{"slug": "loja", "name": "Loja", "token": "bad-token"}, 502, nil)
	c.do("POST", "/api/instagrams", object{"slug": "loja", "name": "Loja", "token": "tok", "kinds": []string{"story"}}, 400, nil)
	var account struct {
		AccountID             string `json:"account_id"`
		Username, Integration string
		Kinds                 []string
		Subscribed            bool
	}
	answer = c.do("POST", "/api/instagrams", object{"slug": "loja", "name": "Loja", "token": "tok"}, 200, &account) // the one app
	if account.AccountID != "17841400000000001" || account.Username != "lumen.store" || account.Integration != "meta" || !account.Subscribed ||
		!slices.Equal(account.Kinds, instagram.DefaultKinds) || strings.Contains(answer, `"tok"`) {
		t.Errorf("the account: %s", answer)
	}
	if got := c.do("GET", "/api/instagrams", nil, 200, nil); strings.Contains(got, `"tok"`) || !strings.Contains(got, `"username":"lumen.store"`) {
		t.Errorf("the list: %s", got)
	}
	mu.Lock()
	if len(calls) < 3 || calls[len(calls)-1] != "POST /"+instagram.Version+"/me/subscribed_apps?subscribed_fields=comments,messages Bearer tok" {
		t.Errorf("the calls: %v", calls)
	}
	calls = nil
	mu.Unlock()
	// Other kinds subscribe it again to those fields, and only then. A field
	// Meta refuses is left out, and said; the rest still come.
	c.do("PUT", "/api/instagrams/loja", object{"name": "Loja", "kinds": []string{"messages"}, "enabled": true, "token": "tok-2"}, 200, nil)
	c.do("PUT", "/api/instagrams/loja", object{"name": "Loja 2", "kinds": []string{"messages"}, "enabled": false}, 200, nil)
	var all struct {
		Subscribed bool
		Refused    []string
		LastError  string `json:"last_error"`
	}
	c.do("PUT", "/api/instagrams/loja", object{"name": "Loja", "kinds": instagram.Kinds, "enabled": true}, 200, &all)
	if !all.Subscribed || !slices.Equal(all.Refused, []string{"story_insights"}) || !strings.Contains(all.LastError, "story_insights ((#200)") &&
		!strings.Contains(all.LastError, "instagram_manage_insights") {
		t.Errorf("all the kinds: %+v", all)
	}
	mu.Lock()
	fields := instagram.Subscribable(instagram.Kinds)
	taken := slices.DeleteFunc(slices.Clone(fields), func(f string) bool { return f == "story_insights" })
	path := "POST /" + instagram.Version + "/me/subscribed_apps?subscribed_fields="
	if len(calls) != 4+len(fields) || calls[0] != "GET /"+instagram.Version+"/me Bearer tok-2" || calls[1] != path+"messages Bearer tok-2" ||
		calls[2] != path+strings.Join(fields, ",")+" Bearer tok-2" || calls[len(calls)-1] != path+strings.Join(taken, ",")+" Bearer tok-2" {
		t.Errorf("the calls of other kinds: %q", calls)
	}
	calls = nil
	mu.Unlock()
	c.do("PUT", "/api/instagrams/loja", object{"name": "Loja", "kinds": []string{}, "enabled": true}, 200, nil)
	c.do("PUT", "/api/instagrams/loja", object{"name": "Loja", "kinds": []string{"messages", "dms"}, "enabled": true}, 400, nil)
	c.do("POST", "/api/instagrams/loja/subscribe", nil, 200, nil)
	mu.Lock()
	if len(calls) != 0 {
		t.Errorf("with no kinds: %q", calls)
	}
	mu.Unlock()
	c.do("PUT", "/api/instagrams/loja", object{"name": "Loja", "kinds": []string{"comments", "messages"}, "enabled": true}, 200, nil)

	// What it sends is retried by its "instagram:<slug>".
	var e struct{ ID string }
	c.do("POST", "/api/events", object{"event_type": "instagram.loja.send", "context": "hello"}, 200, &e)
	c.do("POST", "/api/events/"+e.ID+"/retry", object{"agent": "instagram:loja"}, 204, nil)
	c.do("DELETE", "/api/instagrams/loja", nil, 204, nil)
	c.do("DELETE", "/api/instagrams/loja", nil, 404, nil)

	// A new Meta app is of Unified Login, on graph.facebook.com.
	c.do("POST", "/api/integrations", object{"slug": "meta3", "kind": "instagram", "name": "Meta 3", "app_id": "9", "api_key": "s3"}, 200, &app)
	if app.Login != "unified" || app.URL != "https://graph.facebook.com" {
		t.Errorf("a new app: %+v", app)
	}
	c.do("DELETE", "/api/integrations/meta3", nil, 204, nil)
	c.do("POST", "/api/integrations", object{"slug": "meta2", "kind": "instagram", "name": "Meta 2", "url": graph.URL, "app_id": "5678", "api_key": "s2"}, 200, &app)
	// Its token is a system user's: of several accounts, it says which.
	outlet := object{"slug": "outlet", "name": "Outlet", "integration": "meta2", "token": "system"}
	if got := c.do("POST", "/api/instagrams", outlet, 400, nil); !strings.Contains(got, "@lumen.outlet (17841400000000002)") {
		t.Errorf("of several accounts: %s", got)
	}
	outlet["account"] = "@lumen.outlet"
	c.do("POST", "/api/instagrams", outlet, 200, &account)
	if account.AccountID != "17841400000000002" || account.Username != "lumen.outlet" || !account.Subscribed {
		t.Errorf("the account of a system user: %+v", account)
	}
	mu.Lock()
	if calls[len(calls)-1] != "POST /"+instagram.Version+"/17841400000000002/subscribed_apps?subscribed_fields=comments,messages Bearer system" {
		t.Errorf("its subscription: %v", calls[len(calls)-1])
	}
	mu.Unlock()
	// A new token must be of the same account.
	c.do("PUT", "/api/instagrams/outlet", object{"name": "Outlet", "kinds": []string{"messages"}, "enabled": true, "token": "system-2"}, 200, nil)
	c.do("PUT", "/api/instagrams/outlet", object{"name": "Outlet", "kinds": []string{"messages"}, "enabled": true, "token": "system-other"}, 400, nil)
}

// An account of Chatwoot is an integration, checked first: the token is an
// administrator's. An inbox gets a robot there, whose token and secret are
// never shown, and it leaves the inbox when it is off.
func TestChatwoot(t *testing.T) {
	var calls []string
	var mu sync.Mutex
	other := false // whether inbox 6 has another's robot
	woot := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		if r.Method != "GET" {
			calls = append(calls, r.Method+" "+r.URL.Path+" "+string(body))
		}
		token := r.Header.Get("Api-Access-Token")
		if token != "admin-token" && token != "agent-token" {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error": "Invalid Access Token"}`))
			return
		}
		switch strings.TrimPrefix(r.URL.Path, "/api/v1") {
		case "/profile":
			role := map[string]string{"admin-token": "administrator", "agent-token": "agent"}[token]
			w.Write([]byte(`{"id": 1, "accounts": [{"id": 1, "role": "` + role + `"}]}`))
		case "/accounts/1/inboxes":
			w.Write([]byte(`{"payload": [{"id": 5, "name": "Site", "channel_type": "Channel::WebWidget"}, {"id": 6, "name": "Zap", "channel_type": "Channel::Whatsapp"}]}`))
		case "/accounts/1/inboxes/5/agent_bot":
			w.Write([]byte(`{"agent_bot": {}}`))
		case "/accounts/1/inboxes/6/agent_bot":
			if !other {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.Write([]byte(`{"agent_bot": {"id": 1, "name": "Captain"}}`))
		case "/accounts/1/agent_bots":
			w.Write([]byte(`{"id": 3, "name": "Lia", "access_token": "bot-token", "secret": "bot-secret"}`))
		case "/accounts/1/conversations/12/messages":
			w.Write([]byte(`{"payload": [{"id": 77, "content": "` + r.URL.Query().Get("before") + `"}]}`))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	defer woot.Close()
	taken := func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := calls
		calls = nil
		return out
	}
	c, _ := setup(t, PublicURL("https://nexus.example.com/"))
	c.login()
	account := func(token, id string) object {
		return object{"slug": "suporte", "kind": "chatwoot", "name": "Suporte", "url": woot.URL, "app_id": id, "api_key": token}
	}
	c.do("POST", "/api/integrations", account("guess", "1"), 502, nil)
	c.do("POST", "/api/integrations", account("agent-token", "1"), 400, nil) // no administrator
	c.do("POST", "/api/integrations", account("admin-token", "2"), 400, nil) // another account
	c.do("POST", "/api/integrations", account("admin-token", ""), 400, nil)
	if answer := c.do("POST", "/api/integrations", account("admin-token", "1"), 200, nil); strings.Contains(answer, "admin-token") || !strings.Contains(answer, `"app_id":"1"`) {
		t.Errorf("the account: %s", answer)
	}
	inbox := object{"slug": "site", "name": "Site", "bot_name": "Lia", "inbox_id": 5}
	c.do("POST", "/api/chatwoots", object{"slug": "zap", "name": "Zap", "inbox_id": 9}, 400, nil) // no such inbox
	mu.Lock()
	other = true
	mu.Unlock()
	c.do("POST", "/api/chatwoots", object{"slug": "zap", "name": "Zap", "inbox_id": 6}, 409, nil) // it has a robot
	if got := taken(); len(got) != 0 {
		t.Errorf("Chatwoot was asked %v", got)
	}
	answer := c.do("POST", "/api/chatwoots", inbox, 200, nil)
	if strings.Contains(answer, "bot-token") || strings.Contains(answer, "bot-secret") || !strings.Contains(answer, `"enabled":true`) || !strings.Contains(answer, `"channel":"WebWidget"`) {
		t.Errorf("the inbox: %s", answer)
	}
	want := []string{
		`POST /api/v1/accounts/1/agent_bots {"bot_type":"webhook","description":"Nexus","name":"Lia","outgoing_url":"https://nexus.example.com/hooks/chatwoot/site"}`,
		`POST /api/v1/accounts/1/inboxes/5/set_agent_bot {"agent_bot":3}`,
	}
	if got := taken(); !slices.Equal(got, want) {
		t.Errorf("Chatwoot was asked %v", got)
	}
	c.do("POST", "/api/chatwoots", inbox, 409, nil)
	if got := c.do("GET", "/api/integrations/suporte/inboxes", nil, 200, nil); !strings.Contains(got, `"used_by":"site"`) {
		t.Errorf("the inboxes: %s", got)
	}
	// Its robots are of the account it is.
	c.do("PUT", "/api/integrations/suporte", object{"name": "Suporte", "url": woot.URL, "app_id": "2", "api_key": "admin-token"}, 409, nil)
	c.do("PUT", "/api/integrations/suporte", object{"name": "Ajuda", "url": woot.URL}, 200, nil)

	call := func(method, path string, status int) string {
		t.Helper()
		return c.do("POST", "/api/chatwoots/site/call", object{"method": method, "path": path}, status, nil)
	}
	if got := call("GET", "/conversations/12/messages?before=80", 200); !strings.Contains(got, `"content":"80"`) || !strings.Contains(got, `"status":200`) {
		t.Errorf("a call: %s", got)
	}
	call("POST", "/conversations/12/labels", 200)
	for _, no := range [][2]string{{"DELETE", "/conversations/12"}, {"GET", "/inboxes"}, {"GET", "/agent_bots"}, {"POST", "/agents"}, {"POST", "/conversations/12/messages"},
		{"GET", "/conversations/../agent_bots"}, {"GET", "/conversations/12/..%2f..%2fagent_bots"}, {"GET", "https://example.com/labels"}, {"GET", "//example.com/labels"}, {"GET", "/labels\n"}} {
		call(no[0], no[1], 400)
	}
	taken()

	c.do("PUT", "/api/chatwoots/site", object{"name": "Site novo", "enabled": false}, 200, nil)
	if got := taken(); len(got) != 2 || !strings.Contains(got[0], `PATCH /api/v1/accounts/1/agent_bots/3 {"name":"Lia"`) || got[1] != `POST /api/v1/accounts/1/inboxes/5/set_agent_bot {"agent_bot":null}` {
		t.Errorf("turning it off asked %v", got)
	}
	c.do("PUT", "/api/chatwoots/site", object{"name": "Site", "enabled": false}, 200, nil)
	if got := taken(); len(got) != 0 {
		t.Errorf("its name here is no matter of Chatwoot's: %v", got)
	}
	call("GET", "/labels", 409) // off
	c.do("DELETE", "/api/chatwoots/site", nil, 204, nil)
	if got := taken(); !slices.Equal(got, []string{"DELETE /api/v1/accounts/1/agent_bots/3 "}) {
		t.Errorf("taking it out asked %v", got)
	}
	c.do("POST", "/api/chatwoots", inbox, 200, nil)
	taken()
	c.do("DELETE", "/api/integrations/suporte", nil, 204, nil)
	if got := taken(); len(got) != 1 {
		t.Errorf("taking the account out asked %v", got)
	}
	if got := c.do("GET", "/api/chatwoots", nil, 200, nil); strings.TrimSpace(got) != "[]" {
		t.Errorf("what is left: %s", got)
	}
}

// An agent that serves customers works in no environment, starts with rules of
// its own, and what it saw before it served isn't kept in its conversation.
func TestServiceAgent(t *testing.T) {
	c, pool := setup(t)
	c.login()
	dbtest.Engine(t, db.New(pool), "m", "low")
	engine := dbtest.Engine(t, db.New(pool), "m", "low")
	agent := func(more object) object {
		o := object{"name": "Lia", "prompt": "x", "engine_slug": engine, "event_types": []string{}, "enabled": true}
		for k, v := range more {
			o[k] = v
		}
		return o
	}
	create := agent(object{"slug": "lia", "service": true, "environment_slug": "devbox"})
	delete(create, "enabled")
	c.do("POST", "/api/agents", create, 400, nil)
	delete(create, "environment_slug")
	var got struct {
		Service  bool
		Rules    string
		Preamble string
	}
	c.do("POST", "/api/agents", create, 200, &got)
	if !got.Service || !strings.HasPrefix(got.Rules, "# Como atender") {
		t.Errorf("created %+v", got)
	}
	session := func() (n int) {
		if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM agent_sessions WHERE agent_slug = 'lia' AND closed_at IS NULL").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	open := func() {
		if _, err := pool.Exec(context.Background(), "INSERT INTO agent_sessions (agent_slug, system, tools, provider_slug, model, effort) SELECT 'lia', '', '[]', provider_slug, model, effort FROM engines WHERE slug = $1", engine); err != nil {
			t.Fatal(err)
		}
	}
	open()
	c.do("PUT", "/api/agents/lia", agent(nil), 200, &got) // not said: as it was
	if !got.Service || session() != 1 {
		t.Errorf("after a change of something else: %v, %d sessions", got.Service, session())
	}
	c.do("PUT", "/api/agents/lia", agent(object{"environment_slug": "devbox"}), 400, nil)
	c.do("GET", "/api/agents/lia", nil, 200, &got)
	if !strings.Contains(got.Preamble, "you serve customers") || strings.Contains(got.Preamble, "nexus_api") {
		t.Errorf("its preamble: %s", got.Preamble)
	}
	c.do("PUT", "/api/agents/lia", agent(object{"service": false}), 200, &got)
	if got.Service || session() != 0 {
		t.Errorf("no longer serving: %v, %d sessions", got.Service, session())
	}
}
