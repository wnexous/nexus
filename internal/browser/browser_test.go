package browser

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"nexus/internal/db"
	"nexus/internal/db/dbtest"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

func node(id, parent, role, name string, backend int64, kids []string, props ...string) axNode {
	n := axNode{NodeID: id, ParentID: parent, ChildIDs: kids, Backend: backend}
	n.Role.Value, _ = json.Marshal(role)
	n.Name.Value, _ = json.Marshal(name)
	for i := 0; i+1 < len(props); i += 2 {
		if props[i] == "value" {
			n.Value.Value, _ = json.Marshal(props[i+1])
			continue
		}
		p := axProp{Name: props[i]}
		p.Value.Value, _ = json.Marshal(props[i+1])
		n.Properties = append(n.Properties, p)
	}
	return n
}

func TestRender(t *testing.T) {
	nodes := []axNode{
		node("1", "", "RootWebArea", "Loja", 1, []string{"2", "3", "20", "30", "40", "50"}),
		node("2", "1", "heading", "Entrar na sua conta", 2, []string{"2a"}),
		node("2a", "2", "StaticText", "Entrar na sua conta", 0, nil),
		node("3", "1", "form", "", 3, []string{"4", "7", "9", "12", "13", "14"}),
		node("4", "3", "LabelText", "", 4, []string{"5", "6"}),
		node("5", "4", "StaticText", "E-mail ", 0, nil),
		node("6", "4", "textbox", "E-mail", 6, nil, "value", "ana@example.com", "required", "true"),
		node("7", "3", "textbox", "Senha", 7, nil, "value", "••••"),
		node("9", "3", "combobox", "Estado", 9, []string{"10"}, "value", "São Paulo", "hasPopup", "menu"),
		node("10", "9", "MenuListPopup", "", 10, []string{"11a", "11b"}),
		node("11a", "10", "option", "Acre", 111, nil),
		node("11b", "10", "option", "São Paulo", 112, nil, "selected", "true"),
		node("12", "3", "checkbox", "Lembrar de mim", 12, nil, "checked", "true"),
		node("13", "3", "button", "Continuar", 13, []string{"13a"}, "disabled", "true"),
		node("13a", "13", "StaticText", "Continuar", 0, nil),
		node("14", "3", "button", "Entrar", 14, nil),
		node("20", "1", "paragraph", "", 20, []string{"21", "22", "23"}),
		node("21", "20", "StaticText", "Não tem conta? ", 0, nil),
		node("22", "20", "link", "Criar conta", 22, nil, "url", "https://loja.example/cadastro?x=1"),
		node("23", "20", "link", "ajuda", 23, nil, "url", "https://outra.example/ajuda"),
		node("30", "1", "list", "", 30, []string{"31", "32"}),
		node("31", "30", "listitem", "", 31, []string{"31m", "31a"}),
		node("31m", "31", "ListMarker", "• ", 0, nil),
		node("31a", "31", "StaticText", "Item um", 0, nil),
		node("32", "30", "listitem", "", 32, []string{"32a", "32b"}),
		node("32a", "32", "StaticText", "Item ", 0, nil),
		node("32b", "32", "StaticText", "dois", 0, nil),
		node("40", "1", "table", "", 40, []string{"41"}),
		node("41", "40", "row", "", 41, []string{"42", "43"}),
		node("42", "41", "cell", "Café", 42, nil),
		node("43", "41", "cell", "R$ 10", 43, nil),
		node("50", "1", "Iframe", "reCAPTCHA", 50, nil),
	}
	numbers := map[int64]int{}
	p := render(nodes, "https://loja.example/entrar", map[int64]bool{7: true}, func(backend int64) (int, bool) {
		if _, ok := numbers[backend]; !ok {
			numbers[backend] = len(numbers) + 1
		}
		return numbers[backend], backend == 14
	})
	got := strings.Join(p.lines, "\n")
	want := `heading "Entrar na sua conta"
[1] textbox "E-mail" = "ana@example.com" (required)
[2] textbox "Senha" (its value is never told: a password or a code. If the owner must type it, use browser_ask)
[3] combobox "Estado" = "São Paulo" (choices: "Acre", "São Paulo")
[4] checkbox "Lembrar de mim" (checked)
[5] button "Continuar" (disabled)
*[6] button "Entrar"
text: Não tem conta?
[7] link "Criar conta" -> /cadastro?x=1
[8] link "ajuda" -> https://outra.example/ajuda
- Item um
- Item dois
row: Café | R$ 10
frame "reCAPTCHA" (a captcha: you can't solve it, so ask the owner with browser_ask)`
	if got != want {
		t.Errorf("the page:\n%s\n\nwant:\n%s", got, want)
	}
	if e := p.elements[3]; !e.native || e.backend != 9 {
		t.Errorf("the select: %+v", e)
	}
	if e := p.elements[5]; !e.disabled {
		t.Errorf("the disabled button: %+v", e)
	}
}

func TestParseKey(t *testing.T) {
	for in, want := range map[string]struct {
		key  string
		mods int
		ok   bool
	}{
		"Enter": {"Enter", 0, true}, "escape": {"Escape", 0, true}, "Control+a": {"a", 2, true}, "Shift+a": {"A", 8, true},
		"Control+Shift+Tab": {"Tab", 10, true}, "5": {"5", 0, true}, "Hyper+a": {"", 0, false}, "ab": {"", 0, false}, "": {"", 0, false},
	} {
		k, mods, ok := parseKey(in)
		if k.key != want.key || mods != want.mods || ok != want.ok {
			t.Errorf("parseKey(%q) = %q %d %v, want %+v", in, k.key, mods, ok, want)
		}
	}
}

const formPage = `<!doctype html><html lang=pt><meta charset=utf-8><title>Loja - Entrar</title><body>
<h1>Entrar</h1>
<form onsubmit="event.preventDefault();document.querySelector('#out').textContent='Bem-vinda, '+this.email.value+' de '+this.uf.value+(this.lembrar.checked?' (lembrada)':'')">
<label>E-mail <input type=email name=email></label>
<label>Senha <input type=password name=senha value=segredo123></label>
<label>Estado <select name=uf><option>Acre</option><option>São Paulo</option></select></label>
<label><input type=checkbox name=lembrar style="opacity:0;position:absolute"><span>Lembrar de mim</span></label>
<button>Entrar</button>
</form>
<p id=out></p>
<button onclick="confirm('Excluir o pedido?') ? document.title='excluido' : document.title='mantido'">Excluir</button>
<a href="#outra" onclick="document.title='Outra';document.querySelector('#out').textContent='Segunda parte'">Ir para outra</a>
</body></html>`

// TestBrowser drives a real Chrome, where a browsers' host is running:
// NEXUS_TEST_BROWSER_URL and NEXUS_TEST_BROWSER_TOKEN say where.
func TestBrowser(t *testing.T) {
	where := os.Getenv("NEXUS_TEST_BROWSER_URL")
	if where == "" {
		t.Skip("NEXUS_TEST_BROWSER_URL is not set")
	}
	pool := dbtest.New(t)
	q := db.New(pool)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	for _, slug := range []string{"wolf", "ana"} {
		if _, err := q.CreateAgent(ctx, db.CreateAgentParams{Slug: slug, Name: slug, EngineSlug: dbtest.Engine(t, q, "m", "")}); err != nil {
			t.Fatal(err)
		}
	}
	if err := q.CreateBrowser(ctx, db.CreateBrowserParams{Slug: "teste", Name: "Teste", IdleMinutes: 15}); err != nil {
		t.Fatal(err)
	}
	m := New(pool, where, os.Getenv("NEXUS_TEST_BROWSER_TOKEN"))
	m.AllowLocal()
	m.Forget(ctx, "teste", User) // what an earlier run left
	defer m.Forget(context.Background(), "teste", User)
	wolf := "agent:wolf"
	act := func(who string, a Action) string {
		t.Helper()
		text, err := m.Act(ctx, who, "teste", a)
		if err != nil {
			t.Fatalf("%+v: %v", a, err)
		}
		return text
	}
	has := func(text string, wants ...string) {
		t.Helper()
		for _, want := range wants {
			if !strings.Contains(text, want) {
				t.Fatalf("the page doesn't say %q:\n%s", want, text)
			}
		}
	}
	number := func(text, of string) int {
		t.Helper()
		for line := range strings.SplitSeq(text, "\n") {
			if strings.Contains(line, of) && strings.Contains(line, "[") {
				var n int
				for _, c := range line[strings.Index(line, "[")+1:] {
					if c < '0' || c > '9' {
						break
					}
					n = n*10 + int(c-'0')
				}
				return n
			}
		}
		t.Fatalf("no element %q in:\n%s", of, text)
		return 0
	}

	text := act(wolf, Action{Kind: "open", URL: "data:text/html," + url.PathEscape(formPage)})
	t.Log(text)
	has(text, "browser: teste (you are driving)", "tabs: 1* Loja - Entrar", `heading "Entrar"`, `textbox "E-mail"`, "its value is never told",
		`combobox "Estado" = "Acre" (choices: "Acre", "São Paulo")`, `checkbox "Lembrar de mim"`, `button "Entrar"`)
	if strings.Contains(text, "segredo") {
		t.Fatal("the page tells a password")
	}
	text = act(wolf, Action{Kind: "type", Ref: number(text, `textbox "E-mail"`), Text: "ana@example.com"})
	has(text, `textbox "E-mail" = "ana@example.com"`)
	text = act(wolf, Action{Kind: "type", Ref: number(text, "combobox"), Text: "são paulo"})
	has(text, `combobox "Estado" = "São Paulo"`)
	// The checkbox is under its label, as styled ones are: it is clicked all the same.
	text = act(wolf, Action{Kind: "click", Ref: number(text, "checkbox")})
	has(text, `checkbox "Lembrar de mim" (checked)`)
	text = act(wolf, Action{Kind: "click", Ref: number(text, `button "Entrar"`)})
	has(text, "Bem-vinda, ana@example.com de São Paulo (lembrada)")

	// A number that the page doesn't have comes back with the page.
	if _, err := m.Act(ctx, wolf, "teste", Action{Kind: "click", Ref: 99}); err == nil || !strings.Contains(err.Error(), "there is no element 99") || !strings.Contains(err.Error(), `button "Entrar"`) {
		t.Fatalf("a number that isn't there: %v", err)
	}
	// A dialog stops the page until a key answers it.
	text = act(wolf, Action{Kind: "click", Ref: number(text, `button "Excluir"`)})
	has(text, `dialog (confirm): "Excluir o pedido?"`)
	if _, err := m.Act(ctx, wolf, "teste", Action{Kind: "click", Ref: 1}); err == nil || !strings.Contains(err.Error(), "dialog") {
		t.Fatalf("a click under a dialog: %v", err)
	}
	text = act(wolf, Action{Kind: "key", Key: "Escape"})
	has(text, "tabs: 1* mantido")

	// Another agent doesn't get that tab; a person does, and the agent is told when they are done.
	if _, err := m.Act(ctx, "agent:ana", "teste", Action{Kind: "read"}); err == nil || !strings.Contains(err.Error(), "you have no tab") || !strings.Contains(err.Error(), "agent wolf is using it") {
		t.Fatalf("a second agent: %v", err)
	}
	b := m.Get("teste")
	viewer := b.Watch(ctx, User, 0, false)
	var frame []byte
	for range 100 {
		if f, _, _ := viewer.Next(); f != nil {
			frame = f[0]
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(frame) < 1000 || frame[0] != 0xff || frame[1] != 0xd8 {
		t.Fatalf("no picture came: %d bytes", len(frame))
	}
	if err := b.Input(ctx, viewer, Input{T: "mouse", Type: "mouseMoved", X: 10, Y: 10}); err != nil || b.State().Tabs[0].Driver != wolf {
		t.Fatalf("moving the mouse took the browser: %v %+v", err, b.State())
	}
	if err := b.Input(ctx, viewer, Input{T: "key", Type: "keyDown", Key: "Tab", Code: "Tab", VK: 9}); err != nil || b.State().Tabs[0].Driver != User {
		t.Fatalf("a key didn't take the browser: %v %+v", err, b.State())
	}
	if _, err := m.Act(ctx, wolf, "teste", Action{Kind: "read"}); err == nil || !strings.Contains(err.Error(), "the owner is using tab 1") {
		t.Fatalf("an agent while the owner drives: %v", err)
	}
	b.Give(ctx, User, 0, "pode continuar")
	b.Unwatch(viewer)
	events, err := q.ListEvents(ctx, db.ListEventsParams{MaxEvents: 10})
	if err != nil || len(events) != 1 || events[0].EventType != "browser.teste.returned" || !strings.Contains(events[0].Context, "pode continuar") ||
		!strings.Contains(events[0].Context, "typed (what they typed is never recorded)") {
		t.Fatalf("the event of the handover: %+v %v", events, err)
	}

	// A link, a second tab, back, and the screenshot.
	text = act(wolf, Action{Kind: "read"})
	text = act(wolf, Action{Kind: "click", Ref: number(text, "Ir para outra")})
	has(text, "tabs: 1* Outra", "Segunda parte")
	text = act(wolf, Action{Kind: "open", URL: "data:text/html,<title>Depois</title><p>pagina seguinte</p>"})
	has(text, "tabs: 1* Depois", "pagina seguinte")
	text = act(wolf, Action{Kind: "open", URL: "back"})
	has(text, `heading "Entrar"`)
	text = act(wolf, Action{Kind: "open", URL: "data:text/html,<title>Nova</title><p>aba nova</p>", NewTab: true})
	has(text, "| 2* Nova", "aba nova")
	shot, err := b.Screenshot(ctx, wolf, 0)
	if err != nil || len(shot) < 1000 {
		t.Fatalf("screenshot: %d bytes, %v", len(shot), err)
	}
	// Nexus restarts and Chrome doesn't: the tabs are found again as they were.
	again := New(pool, where, os.Getenv("NEXUS_TEST_BROWSER_TOKEN"))
	again.AllowLocal()
	again.reconnect(ctx)
	found := again.Get("teste")
	if found == nil {
		t.Fatal("after a restart of Nexus, the browser isn't found")
	}
	// Chrome lists its tabs in the order it likes: what holds is that both are
	// there, and that the one that was seen still is.
	tabs := found.State().Tabs
	current := ""
	for _, tab := range tabs {
		if tab.Current {
			current += tab.Title
		}
	}
	if len(tabs) != 2 || current != "Nova" {
		t.Fatalf("after a restart of Nexus: %+v", tabs)
	}
	newest := tabs[0].N
	if tabs[1].Title == "Nova" {
		newest = tabs[1].N
	}
	for range 100 { // the conversation of before ended when the new one began
		if m.Get("teste") == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	m, b = again, found
	text = act(wolf, Action{Kind: "read"})
	has(text, "aba nova")
	text = act(wolf, Action{Kind: "close", Tab: newest})
	has(text, "* Loja - Entrar")
	if _, err := m.Act(ctx, wolf, "teste", Action{Kind: "open", URL: "http://127.0.0.1:9/"}); err == nil && !m.local {
		t.Fatal("the local network opened")
	}

	// Closed, it keeps its tabs for the next time.
	has(act(wolf, Action{Kind: "close"}), "closed")
	if m.Get("teste") != nil {
		t.Fatal("it is still open")
	}
	actions, err := q.BrowserActions(ctx, db.BrowserActionsParams{Browser: "teste", MaxActions: 100})
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, a := range actions {
		kinds = append(kinds, a.Kind)
		if strings.Contains(a.Detail, "ana@example.com") {
			t.Errorf("the history keeps what was typed: %+v", a)
		}
	}
	t.Log("history:", strings.Join(kinds, " "))
}

const watchedPage = `<!doctype html><html><meta charset=utf-8><meta name=viewport content="width=device-width"><title>0 avisos</title><body>
<button onclick="document.title = (parseInt(document.title) + 1) + ' avisos'">Chegou</button>
<p id=size></p><script>const say = () => document.querySelector('#size').textContent = innerWidth + 'x' + innerHeight + (navigator.userAgent.includes('Mobile') ? ' celular' : ' computador'); say(); onresize = say
globalThis.__nexusEmit && document.body.append('a pagina ve o vigia')</script>
</body></html>`

// TestWatcher is a script in a page that tells Nexus when the page changes,
// and a page shown as on a phone. It needs a real Chrome, as TestBrowser.
func TestWatcher(t *testing.T) {
	where := os.Getenv("NEXUS_TEST_BROWSER_URL")
	if where == "" {
		t.Skip("NEXUS_TEST_BROWSER_URL is not set")
	}
	pool := dbtest.New(t)
	q := db.New(pool)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if _, err := q.CreateAgent(ctx, db.CreateAgentParams{Slug: "wolf", Name: "wolf", EngineSlug: dbtest.Engine(t, q, "m", "")}); err != nil {
		t.Fatal(err)
	}
	if err := q.CreateBrowser(ctx, db.CreateBrowserParams{Slug: "vigiado", Name: "Vigiado", IdleMinutes: 15, KeepOpen: true}); err != nil {
		t.Fatal(err)
	}
	page := "data:text/html," + url.PathEscape(watchedPage)
	script := `let last = ""
setInterval(() => { if (document.title !== last) { last = document.title; nexus.emit({ titulo: document.title }) } }, 100)`
	watcher := db.CreateBrowserWatcherParams{Browser: "vigiado", Slug: "avisos", Name: "Avisos", Url: page, Script: script, Agents: []string{"wolf"}, OnlyChanges: true, MaxPerHour: 2}
	if err := q.CreateBrowserWatcher(ctx, watcher); err != nil {
		t.Fatal(err)
	}
	if err := q.CreateBrowserWatcher(ctx, db.CreateBrowserWatcherParams{Browser: "vigiado", Slug: "quebrado", Name: "Quebrado", Url: page, Script: "isto nao e javascript (", MaxPerHour: 5}); err != nil {
		t.Fatal(err)
	}
	m := New(pool, where, os.Getenv("NEXUS_TEST_BROWSER_TOKEN"))
	m.AllowLocal()
	m.Forget(ctx, "vigiado", User)
	defer m.Forget(context.Background(), "vigiado", User)

	// It stays open: Nexus opens it, and opens the page its watcher watches.
	m.keepOpen(ctx)
	b := m.Get("vigiado")
	if b == nil {
		t.Fatal("a browser that stays open wasn't opened")
	}
	b.keepWatched(ctx)
	b.keepWatched(ctx)
	if n := len(b.State().Tabs); n != 2 {
		t.Fatalf("the watched page was opened in %d tabs", n-1)
	}
	if wrong := m.Check(ctx, "isto nao e javascript ("); !strings.Contains(wrong, "SyntaxError") {
		t.Fatalf("a script that isn't JavaScript: %q", wrong)
	}
	if wrong := m.Check(ctx, script+"\nthrow new Error('it must not run')"); wrong != "" {
		t.Fatalf("a script that is JavaScript: %q", wrong)
	}
	events := func() []db.EventFeed {
		t.Helper()
		list, err := q.ListEvents(ctx, db.ListEventsParams{MaxEvents: 20})
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	wait := func(what string, until func() bool) {
		t.Helper()
		for range 100 {
			if until() {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("it didn't happen: %s", what)
	}
	watchers := func() map[string]db.BrowserWatcher {
		t.Helper()
		list, err := q.ListBrowserWatchers(ctx)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]db.BrowserWatcher{}
		for _, w := range list {
			out[w.Slug] = w
		}
		return out
	}
	// What it tells first is where it starts from: no event. A script that
	// isn't JavaScript says so on its watcher.
	defer func() {
		if t.Failed() {
			for slug, w := range watchers() {
				t.Logf("watcher %s: error %q, told %v", slug, w.LastError, w.LastPayload)
			}
			t.Logf("tabs: %+v", b.State().Tabs)
		}
	}()
	wait("the watcher's first word", func() bool { return watchers()["avisos"].LastPayload != nil })
	if got := *watchers()["avisos"].LastPayload; got != `{"titulo":"0 avisos"}` {
		t.Fatalf("what it told first: %s", got)
	}
	wait("the broken script's error", func() bool { return strings.Contains(watchers()["quebrado"].LastError, "the script doesn't run") })
	if list := events(); len(list) != 0 {
		t.Fatalf("events before anything changed: %+v", list)
	}
	// The page changes: an event, directed to the watcher's agent. The page
	// itself doesn't see what the watcher tells with.
	var tab *Tab
	wait("the watched tab", func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		for _, other := range b.tabs {
			if strings.HasPrefix(other.url, "data:") {
				tab = other
			}
		}
		return tab != nil
	})
	wolf := "agent:wolf"
	text, err := m.Act(ctx, wolf, "vigiado", Action{Kind: "read", Tab: tab.n})
	if err != nil || strings.Contains(text, "a pagina ve o vigia") || !strings.Contains(text, "1280x800 computador") {
		t.Fatalf("the page: %s %v", text, err)
	}
	click := func() {
		t.Helper()
		if _, err := m.Act(ctx, wolf, "vigiado", Action{Kind: "click", Ref: 1}); err != nil {
			t.Fatal(err)
		}
	}
	click()
	wait("the event", func() bool { return len(events()) == 1 })
	e := events()[0]
	if e.EventType != "browser.vigiado.watch.avisos" || e.Source != "browser:vigiado" || !strings.Contains(e.Context, `"data":{"titulo":"1 avisos"}`) || !strings.Contains(e.Context, `"watcher":"avisos"`) {
		t.Fatalf("the event: %+v", e)
	}
	// Its limit is two an hour: the third change makes no event, and says why.
	click()
	wait("the second event", func() bool { return len(events()) == 2 })
	click()
	wait("the limit", func() bool { return strings.Contains(watchers()["avisos"].LastError, "more than 2 things in an hour") })
	if len(events()) != 2 {
		t.Fatalf("events past the limit: %d", len(events()))
	}
	// As on a phone: the page is another size, and the site is told so.
	text, err = m.Act(ctx, wolf, "vigiado", Action{Kind: "size", Width: 390, Height: 844, Mobile: true})
	if err != nil || !strings.Contains(text, "390x844 celular") {
		t.Fatalf("as on a phone: %s %v", text, err)
	}
	if s := b.State().Tabs; !s[len(s)-1].Mobile && !s[0].Mobile {
		t.Fatalf("the state doesn't say it is as on a phone: %+v", s)
	}
	if _, err := m.Act(ctx, wolf, "vigiado", Action{Kind: "size", Width: 10, Height: 10}); err == nil {
		t.Fatal("a page of 10 pixels")
	}
	// Its script changes: the page is loaded again and the new one runs.
	if _, err := q.UpdateBrowserWatcher(ctx, db.UpdateBrowserWatcherParams{Browser: "vigiado", Slug: "avisos", Name: "Avisos", Url: page,
		Script: `nexus.emit("novo script")`, OnlyChanges: false, MaxPerHour: 5, Enabled: new(true)}); err != nil {
		t.Fatal(err)
	}
	m.Rewatch(ctx, "vigiado")
	wait("the new script", func() bool {
		w := watchers()["avisos"]
		return w.LastPayload != nil && *w.LastPayload == `"novo script"`
	})
	// It never closes by itself.
	b.mu.Lock()
	b.used = time.Now().Add(-time.Hour)
	b.mu.Unlock()
	b.tick(ctx)
	if m.Get("vigiado") == nil {
		t.Fatal("a browser that stays open closed by itself")
	}
}

const drawPage = `<!doctype html><html><meta charset=utf-8><meta name=viewport content="width=device-width"><title>Desenho</title>
<body style="margin:0"><div id=pad style="width:100vw;height:70vh;background:#eee;touch-action:none"></div><p id=out></p><script>
const pad = document.querySelector('#pad'), log = []; let moves = 0, over = 0
const say = () => document.querySelector('#out').textContent = log.join(' ') + ' moves=' + moves + ' over=' + over
const at = (e) => Math.round(e.clientX) + ',' + Math.round(e.clientY)
pad.onmousedown = (e) => { log.push('down@' + at(e) + 'b' + e.button); say() }
pad.onmousemove = (e) => { e.buttons ? moves++ : over++; say() }
pad.onmouseup = (e) => { log.push('up@' + at(e)); say() }
pad.ondblclick = (e) => { log.push('dbl@' + at(e)); say() }
pad.oncontextmenu = (e) => { e.preventDefault(); log.push('menu@' + at(e)); say() }
pad.ontouchstart = (e) => { log.push('tstart@' + at(e.touches[0])); say() }
pad.ontouchmove = () => { moves++; say() }
pad.ontouchend = () => { log.push('tend'); say() }
</script></body></html>`

// TestMouse is the mouse at points of a page, for what has no number: a
// line drawn, a click, a right click, going over, and a finger on a page
// sized as a phone. It needs a real Chrome, as TestBrowser.
func TestMouse(t *testing.T) {
	where := os.Getenv("NEXUS_TEST_BROWSER_URL")
	if where == "" {
		t.Skip("NEXUS_TEST_BROWSER_URL is not set")
	}
	pool := dbtest.New(t)
	q := db.New(pool)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if _, err := q.CreateAgent(ctx, db.CreateAgentParams{Slug: "wolf", Name: "wolf", EngineSlug: dbtest.Engine(t, q, "m", "")}); err != nil {
		t.Fatal(err)
	}
	if err := q.CreateBrowser(ctx, db.CreateBrowserParams{Slug: "desenho", Name: "Desenho", IdleMinutes: 15}); err != nil {
		t.Fatal(err)
	}
	m := New(pool, where, os.Getenv("NEXUS_TEST_BROWSER_TOKEN"))
	m.AllowLocal()
	m.Forget(ctx, "desenho", User)
	defer m.Forget(context.Background(), "desenho", User)
	wolf := "agent:wolf"
	said := func(a Action) string {
		t.Helper()
		text, err := m.Act(ctx, wolf, "desenho", a)
		if err != nil {
			t.Fatalf("%+v: %v", a, err)
		}
		_, after, _ := strings.Cut(text, "text: ")
		return strings.TrimSpace(after)
	}
	count := func(text, name string) int {
		t.Helper()
		_, after, ok := strings.Cut(text, name+"=")
		if !ok {
			t.Fatalf("no %s in %q", name, text)
		}
		n := 0
		for _, c := range after {
			if c < '0' || c > '9' {
				break
			}
			n = n*10 + int(c-'0')
		}
		return n
	}
	said(Action{Kind: "open", URL: "data:text/html," + url.PathEscape(drawPage)})

	// A line of two parts: the button goes down once, and the page follows the way, 300 pixels in steps of 10.
	got := said(Action{Kind: "mouse", Strokes: [][]float64{{100, 100, 300, 100, 300, 200}}})
	if !strings.HasPrefix(got, "down@100,100b0 up@300,200 moves=") || count(got, "moves") < 30 {
		t.Fatalf("a line: %q", got)
	}
	drawn := count(got, "moves")
	// Two strokes in a call are two lines; a point alone is a click, or two.
	got = said(Action{Kind: "mouse", Strokes: [][]float64{{10, 10, 60, 10}, {10, 40, 60, 40}}})
	if !strings.Contains(got, "down@10,10b0 up@60,10 down@10,40b0 up@60,40") {
		t.Fatalf("two lines: %q", got)
	}
	got = said(Action{Kind: "mouse", Strokes: [][]float64{{50, 60}}, Double: true})
	if !strings.Contains(got, "down@50,60b0 up@50,60 down@50,60b0 up@50,60 dbl@50,60") {
		t.Fatalf("a double click: %q", got)
	}
	got = said(Action{Kind: "mouse", Strokes: [][]float64{{70, 80}}, Button: "right"})
	if !strings.Contains(got, "down@70,80b2") || !strings.Contains(got, "menu@70,80") {
		t.Fatalf("a right click: %q", got)
	}
	// With no button, it only goes over.
	before := got
	got = said(Action{Kind: "mouse", Strokes: [][]float64{{20, 300, 220, 300}}, Button: "none"})
	if count(got, "over") < count(before, "over")+20 || count(got, "moves") != count(before, "moves") || strings.Count(got, "down@") != strings.Count(before, "down@") {
		t.Fatalf("going over: %q after %q", got, before)
	}
	if drawn >= count(got, "moves") {
		t.Fatalf("the moves went back: %q", got)
	}
	for what, a := range map[string]Action{
		"outside the page's picture": {Kind: "mouse", Strokes: [][]float64{{100, 100, 1281, 100}}},
		"is a list of numbers":       {Kind: "mouse", Strokes: [][]float64{{100, 100, 200}}},
		"from 1 to 60 strokes":       {Kind: "mouse"},
		"left, right or none":        {Kind: "mouse", Strokes: [][]float64{{1, 1}}, Button: "middle"},
		"up to 4000 points":          {Kind: "mouse", Strokes: [][]float64{make([]float64, 8002)}},
	} {
		if _, err := m.Act(ctx, wolf, "desenho", a); err == nil || !strings.Contains(err.Error(), what) {
			t.Fatalf("%s: %v", what, err)
		}
	}
	if after := said(Action{Kind: "read"}); after != got {
		t.Fatalf("what was refused did something: %q after %q", after, got)
	}

	// Sized as a phone, the page gets a finger.
	said(Action{Kind: "size", Width: 390, Height: 844, Mobile: true})
	got = said(Action{Kind: "mouse", Strokes: [][]float64{{100, 100, 200, 200}}})
	if !strings.HasPrefix(got, "tstart@100,100 tend moves=") || count(got, "moves") < 10 {
		t.Fatalf("a finger: %q", got)
	}
	actions, err := q.BrowserActions(ctx, db.BrowserActionsParams{Browser: "desenho", MaxActions: 100})
	if err != nil {
		t.Fatal(err)
	}
	mouse := 0
	for _, a := range actions {
		if a.Kind == "mouse" {
			mouse++
		}
	}
	if mouse != 6 {
		t.Fatalf("the history has %d uses of the mouse", mouse)
	}
}
