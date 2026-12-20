package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"nexus/internal/agent"
	"nexus/internal/browser"
	"nexus/internal/db"
	"nexus/internal/files"
	"nexus/internal/llm"
)

type browserList struct {
	Browsers []struct {
		Slug    string
		Agents  []string
		Enabled bool
		State   *browser.State
		Request *struct {
			ID        string `json:"id"`
			AgentSlug string `json:"agent_slug"`
			Reason    string `json:"reason"`
		}
	}
	Setup bool
	Host  *browser.Health
}

// Without a browsers' container, browsers are kept and nothing opens.
func TestBrowsersNotSetUp(t *testing.T) {
	c, _ := setup(t)
	c.login()
	c.do("POST", "/api/agents", agentBody(object{"slug": "ana"}), 200, nil)
	c.do("POST", "/api/browsers", object{"slug": "Compras", "name": "Compras"}, 400, nil)
	c.do("POST", "/api/browsers", object{"slug": "compras", "name": "Compras", "description": "a loja", "agents": []string{"ana"}}, 204, nil)
	c.do("POST", "/api/browsers", object{"slug": "compras", "name": "Outra"}, 409, nil)
	c.do("POST", "/api/browsers", object{"slug": "banco", "name": "Banco", "agents": []string{"ninguem"}}, 400, nil)
	var list browserList
	c.do("GET", "/api/browsers", nil, 200, &list)
	if len(list.Browsers) != 1 || list.Setup || list.Host != nil || list.Browsers[0].State != nil || !list.Browsers[0].Enabled ||
		len(list.Browsers[0].Agents) != 1 {
		t.Fatalf("list: %+v", list)
	}
	c.do("PUT", "/api/browsers/compras", object{"name": "Compras", "agents": []string{}, "all_agents": true, "idle_minutes": 5, "enabled": false}, 204, nil)
	c.do("PUT", "/api/browsers/nada", object{"name": "x", "enabled": true}, 404, nil)
	c.do("PUT", "/api/browsers/compras", object{"name": "Compras", "idle_minutes": 5000, "enabled": true}, 400, nil)
	for _, path := range []string{"start", "stop", "act", "take", "give", "go"} {
		c.do("POST", "/api/browsers/compras/"+path, object{}, 503, nil)
	}
	// A watcher: a script that tells what happens on a page. It is kept, and waits for a browser.
	watcher := object{"slug": "avisos", "name": "Avisos", "url": "https://example.com/feed", "script": "setInterval(() => nexus.emit(document.title), 5000)", "agents": []string{"ana"}}
	c.do("POST", "/api/browsers/compras/watchers", watcher, 204, nil)
	c.do("POST", "/api/browsers/compras/watchers", watcher, 409, nil)
	c.do("POST", "/api/browsers/nada/watchers", watcher, 404, nil)
	for field, bad := range map[string]any{"url": "ftp://example.com", "script": " ", "agents": []string{"ninguem"}, "max_per_hour": 5000, "slug": "Com Espaço"} {
		wrong := object{}
		for k, v := range watcher {
			wrong[k] = v
		}
		wrong["slug"], wrong[field] = "outro", bad
		if field == "slug" {
			wrong["slug"] = bad
		}
		c.do("POST", "/api/browsers/compras/watchers", wrong, 400, nil)
	}
	c.do("PUT", "/api/browsers/compras/watchers/avisos", object{"name": "Avisos", "url": "https://example.com/feed", "script": "nexus.emit(1)", "max_per_hour": 3, "enabled": false}, 204, nil)
	c.do("PUT", "/api/browsers/compras/watchers/nada", object{"name": "x", "url": "https://example.com/", "script": "nexus.emit(1)"}, 404, nil)
	c.do("PUT", "/api/browsers/compras", object{"name": "Compras", "all_agents": true, "keep_open": true, "enabled": true}, 204, nil)
	var kept struct {
		Browsers []struct {
			KeepOpen bool `json:"keep_open"`
			Watchers []struct {
				Slug       string
				Enabled    bool
				MaxPerHour int `json:"max_per_hour"`
				Agents     []string
			}
		}
	}
	c.do("GET", "/api/browsers", nil, 200, &kept)
	if b := kept.Browsers[0]; !b.KeepOpen || len(b.Watchers) != 1 || b.Watchers[0].Enabled || b.Watchers[0].MaxPerHour != 3 || len(b.Watchers[0].Agents) != 0 {
		t.Fatalf("the browser and its watcher: %+v", b)
	}
	// Another slug: the browser moves, with its watcher and the subscriptions
	// to its events; not onto a browser that exists, nor to a bad slug.
	c.do("POST", "/api/agents", agentBody(object{"slug": "bia", "event_types": []string{"browser.compras.*", "browser.comprasx.help"}}), 200, nil)
	c.do("POST", "/api/browsers", object{"slug": "banco", "name": "Banco"}, 204, nil)
	moved := object{"name": "Compras", "all_agents": true, "keep_open": true, "enabled": true}
	moved["slug"] = "banco"
	c.do("PUT", "/api/browsers/compras", moved, 409, nil)
	moved["slug"] = "Loja X"
	c.do("PUT", "/api/browsers/compras", moved, 400, nil)
	moved["slug"] = "loja"
	c.do("PUT", "/api/browsers/compras", moved, 204, nil)
	var renamed struct {
		Browsers []struct {
			Slug     string
			Watchers []struct{ Slug string }
		}
	}
	c.do("GET", "/api/browsers", nil, 200, &renamed)
	got := map[string]int{}
	for _, b := range renamed.Browsers {
		got[b.Slug] = len(b.Watchers)
	}
	if len(got) != 2 || got["loja"] != 1 || got["banco"] != 0 {
		t.Fatalf("after the rename: %+v", renamed)
	}
	var agents []struct {
		Slug       string
		EventTypes []string `json:"event_types"`
	}
	c.do("GET", "/api/agents", nil, 200, &agents)
	for _, a := range agents {
		if a.Slug == "bia" && !slices.Equal(a.EventTypes, []string{"browser.comprasx.help", "browser.loja.*"}) {
			t.Fatalf("bia listens to %v", a.EventTypes)
		}
	}
	moved["slug"] = "compras"
	c.do("PUT", "/api/browsers/loja", moved, 204, nil)
	c.do("DELETE", "/api/browsers/banco", nil, 204, nil)
	c.do("DELETE", "/api/browsers/compras/watchers/avisos", nil, 204, nil)
	c.do("DELETE", "/api/browsers/compras/watchers/avisos", nil, 404, nil)
	c.do("GET", "/api/browsers/compras/actions", nil, 200, nil)
	c.do("GET", "/api/browser-requests?status=open", nil, 200, nil)
	c.do("DELETE", "/api/browsers/compras", nil, 204, nil)
	c.do("DELETE", "/api/browsers/compras", nil, 404, nil)
}

const loginPage = `<!doctype html><html lang=pt><meta charset=utf-8><title>Loja - Entrar</title><body>
<h1>Entrar</h1><label>E-mail <input type=email name=email></label><label>Senha <input type=password name=senha></label><button>Entrar</button>
</body></html>`

// TestBrowsers is an agent that opens a page, fills what it can and asks a
// person for the rest; the person watches the browser live, takes it and
// says it is done; the agent is told. It needs a real Chrome:
// NEXUS_TEST_BROWSER_URL and NEXUS_TEST_BROWSER_TOKEN say where its host is.
func TestBrowsers(t *testing.T) {
	where := os.Getenv("NEXUS_TEST_BROWSER_URL")
	if where == "" {
		t.Skip("NEXUS_TEST_BROWSER_URL is not set")
	}
	_, pool := setup(t)
	manager := browser.New(pool, where, os.Getenv("NEXUS_TEST_BROWSER_TOKEN"))
	manager.AllowLocal()
	// A server of its own, which knows the browsers.
	store := &files.Memory{}
	handler := New(pool, NewHub(pool), store, testDeno, manager)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	srv := server.URL
	c := &client{t: t, url: srv}
	c.login()
	c.do("POST", "/api/agents", agentBody(object{"slug": "ana", "event_types": []string{"go"}}), 200, nil)
	c.do("POST", "/api/agents", agentBody(object{"slug": "bia"}), 200, nil)
	c.do("POST", "/api/browsers", object{"slug": "apiteste", "name": "Teste", "agents": []string{"ana"}}, 204, nil)
	manager.Forget(ctx, "apiteste", browser.User)
	t.Cleanup(func() { manager.Forget(ctx, "apiteste", browser.User) })

	var list browserList
	c.do("GET", "/api/browsers", nil, 200, &list)
	if !list.Setup || list.Host == nil || list.Host.Chrome == "" {
		t.Fatalf("list: %+v", list)
	}
	var e struct{ ID string }
	c.do("POST", "/api/events", object{"event_type": "go", "context": "entra na loja"}, 200, &e)
	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Calls(llm.Call("browser_list", object{}), llm.Call("browser_open", object{"browser": "apiteste", "url": "data:text/html," + url.PathEscape(loginPage)})),
		llm.Calls(llm.Call("browser_type", object{"browser": "apiteste", "ref": 1, "text": "ana@example.com"}),
			llm.Call("browser_click", object{"browser": "outro", "ref": 1})),
		llm.Calls(llm.Call("browser_ask", object{"browser": "apiteste", "reason": "Digitar a senha da loja", "event_id": e.ID})),
		llm.Text(""),
	}}
	r := &agent.Runner{Pool: pool, Files: store, API: handler, Browsers: manager,
		Connect: func(db.Provider, int64) (llm.Client, error) { return fake, nil }}
	if again, err := r.Turn(ctx, "ana"); !again || err != nil {
		t.Fatalf("Turn = %v, %v", again, err)
	}
	said := ""
	for _, m := range fake.Requests()[len(fake.Requests())-1].Messages {
		said += string(m) + "\n"
	}
	for _, want := range []string{"apiteste: Teste", "browser: apiteste (you are driving)", `[1] textbox \"E-mail\" = \"ana@example.com\"`, "its value is never told",
		`there is no browser \"outro\" that you may use`, "asked. The owner was told. End your turn now", "browser_open", "browser_ask"} {
		if !strings.Contains(said, want) {
			t.Errorf("the agent wasn't told %q", want)
		}
	}
	c.do("GET", "/api/browsers", nil, 200, &list)
	b := list.Browsers[0]
	if b.State == nil || b.Request == nil || b.Request.AgentSlug != "ana" || b.Request.Reason != "Digitar a senha da loja" || b.State.Driver != "" {
		t.Fatalf("after the agent asked: %+v %+v", b.State, b.Request)
	}

	// The person watches: the state and a picture come.
	conn, _, err := websocket.Dial(ctx, srv+"/ws/browsers/apiteste", &websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {c.cookie}, "Origin": {srv}}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	conn.SetReadLimit(1 << 22)
	var state browser.State
	next := func(until func() bool) {
		t.Helper()
		deadline := time.Now().Add(20 * time.Second)
		for !until() {
			if time.Now().After(deadline) {
				t.Fatalf("it didn't come: %+v", state)
			}
			kind, data, err := conn.Read(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if kind == websocket.MessageBinary {
				if len(data) < 500 || data[0] != 0xff || data[1] != 0xd8 {
					t.Fatalf("a picture that isn't a JPEG: %d bytes", len(data))
				}
				state.Viewers = -1 // seen
				continue
			}
			var s browser.State
			if json.Unmarshal(data, &s) != nil {
				t.Fatalf("state: %s", data)
			}
			seen := state.Viewers == -1
			state = s
			if seen {
				state.Viewers = -1
			}
		}
	}
	next(func() bool { return state.Viewers == -1 && len(state.Tabs) == 1 })
	// Typing takes the browser, and what is typed goes to the page and nowhere else.
	conn.Write(ctx, websocket.MessageText, []byte(`{"t":"mouse","type":"mousePressed","x":300,"y":95,"button":"left","buttons":1,"clicks":1}`))
	conn.Write(ctx, websocket.MessageText, []byte(`{"t":"mouse","type":"mouseReleased","x":300,"y":95,"button":"left","clicks":1}`))
	conn.Write(ctx, websocket.MessageText, []byte(`{"t":"text","text":"senha-do-joao"}`))
	next(func() bool { return state.Driver == "user" })
	// An agent can't act while the person drives, and never answers its own request.
	var answer struct{ Text, Error string }
	c.do("POST", "/api/browsers/apiteste/act", object{"action": "read"}, 200, &answer)
	if !strings.Contains(answer.Text, `textbox "E-mail" = "ana@example.com"`) || strings.Contains(answer.Text, "senha-do-joao") {
		t.Fatalf("the page, read by the person: %s", answer.Text)
	}
	c.do("POST", "/api/browser-requests/"+b.Request.ID+"/done", object{"note": "entrei"}, 200, nil)
	c.do("POST", "/api/browser-requests/"+b.Request.ID+"/done", object{}, 404, nil)
	var events []struct {
		EventType string `json:"event_type"`
		Context   string
		Source    string
	}
	c.do("GET", "/api/events?agent=ana", nil, 200, &events)
	var told string
	for _, ev := range events {
		told += ev.EventType + " "
		if ev.EventType == "browser.apiteste.returned" {
			if ev.Source != "browser:apiteste" || !strings.Contains(ev.Context, "entrei") || !strings.Contains(ev.Context, "Digitar a senha da loja") ||
				!strings.Contains(ev.Context, "typed (what they typed is never recorded)") || strings.Contains(ev.Context, "senha-do-joao") {
				t.Errorf("the event: %+v", ev)
			}
		}
	}
	if !strings.Contains(told, "browser.apiteste.returned") || !strings.Contains(told, "browser.apiteste.help") {
		t.Fatalf("the events: %s", told)
	}
	var actions []struct{ Actor, Kind, Detail string }
	c.do("GET", "/api/browsers/apiteste/actions", nil, 200, &actions)
	var kinds string
	for _, a := range actions {
		kinds += a.Actor + ":" + a.Kind + " "
		if strings.Contains(a.Detail, "senha") && a.Kind != "ask" {
			t.Errorf("the history keeps what was typed: %+v", a)
		}
	}
	for _, want := range []string{"agent:ana:open", "agent:ana:type", "agent:ana:ask", "user:take", "user:give"} {
		if !strings.Contains(kinds, want) {
			t.Errorf("the history lacks %s: %s", want, kinds)
		}
	}
	// Off, it closes; and a picture of a closed browser is refused.
	c.do("GET", "/api/browsers/apiteste/screenshot", nil, 200, nil)
	c.do("PUT", "/api/browsers/apiteste", object{"name": "Teste", "agents": []string{"ana"}, "enabled": false}, 204, nil)
	c.do("GET", "/api/browsers/apiteste/screenshot", nil, 409, nil)
	c.do("POST", "/api/browsers/apiteste/start", object{}, 409, nil)
}
