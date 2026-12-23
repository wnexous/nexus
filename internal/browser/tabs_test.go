package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"nexus/internal/db"
	"nexus/internal/db/dbtest"
)

const livelyPage = `<!doctype html><html lang=pt><meta charset=utf-8><title>%s</title><body>
<label>Nome <input name=nome></label>
<button onclick="const w = window.open('', '_blank'); w.document.title = 'Janela de %[1]s'; w.document.body.innerHTML = '<button onclick=window.close()>Fechar</button>'">Abrir janela</button>
<script>let drawn = 0; (function f() { drawn++; requestAnimationFrame(f) })()</script></body></html>`

// TestTabs is two agents and a person in one browser at once, each in a tab
// of theirs. It needs a real Chrome, as TestBrowser.
func TestTabs(t *testing.T) {
	where := os.Getenv("NEXUS_TEST_BROWSER_URL")
	if where == "" {
		t.Skip("NEXUS_TEST_BROWSER_URL is not set")
	}
	pool := dbtest.New(t)
	q := db.New(pool)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	for _, slug := range []string{"wolf", "ana"} {
		if _, err := q.CreateAgent(ctx, db.CreateAgentParams{Slug: slug, Name: slug, EngineSlug: dbtest.Engine(t, q, "m", "")}); err != nil {
			t.Fatal(err)
		}
	}
	if err := q.CreateBrowser(ctx, db.CreateBrowserParams{Slug: "abas", Name: "Abas", IdleMinutes: 15}); err != nil {
		t.Fatal(err)
	}
	m := New(pool, where, os.Getenv("NEXUS_TEST_BROWSER_TOKEN"))
	m.AllowLocal()
	m.Forget(ctx, "abas", User)
	defer func() { m.Forget(context.Background(), "abas", User) }()
	const wolf, ana = "agent:wolf", "agent:ana"
	act := func(who string, a Action) string {
		t.Helper()
		text, err := m.Act(ctx, who, "abas", a)
		if err != nil {
			t.Fatalf("%s %+v: %v", who, a, err)
		}
		return text
	}
	refused := func(who string, a Action, want string) {
		t.Helper()
		text, err := m.Act(ctx, who, "abas", a)
		var mistake Mistake
		if !errors.As(err, &mistake) || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s %+v wasn't refused with %q: %v %s", who, a, want, err, text)
		}
	}
	has := func(text string, wants ...string) {
		t.Helper()
		for _, want := range wants {
			if !strings.Contains(text, want) {
				t.Fatalf("it doesn't say %q:\n%s", want, text)
			}
		}
	}
	page := func(title string) string { return "data:text/html," + url.PathEscape(fmt.Sprintf(livelyPage, title)) }

	has(act(wolf, Action{Kind: "open", URL: page("Loja")}), "tabs: 1* Loja", `[1] textbox "Nome"`)
	b := m.Get("abas")
	eval := func(tab *Tab, js string) any {
		t.Helper()
		var out struct {
			Result struct {
				Value any `json:"value"`
			} `json:"result"`
		}
		if err := b.call(ctx, tab.session, "Runtime.evaluate", map[string]any{"expression": js, "returnByValue": true}, &out); err != nil {
			t.Fatal(err)
		}
		return out.Result.Value
	}
	// draws tells whether Chrome draws a tab: about 60 times a second, or once
	// in a while if it rests. A busy machine draws less: it has a few tries.
	draws := func(tab *Tab) bool {
		t.Helper()
		for range 5 {
			before, _ := eval(tab, "drawn").(float64)
			time.Sleep(500 * time.Millisecond)
			after, _ := eval(tab, "drawn").(float64)
			if after-before > 4 {
				return true
			}
		}
		return false
	}
	until := func(what string, ok func() bool) {
		t.Helper()
		for range 100 {
			if ok() {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		state, _ := json.Marshal(b.State())
		t.Fatalf("it didn't happen: %s\n%s", what, state)
	}

	// Another agent opens a page: in a tab of its own, and wolf's stays.
	has(act(ana, Action{Kind: "open", URL: page("Banco")}), "1 Loja (agent wolf is using it) | 2* Banco")
	refused(ana, Action{Kind: "read", Tab: 1}, `agent "wolf" is using tab 1`)
	refused(ana, Action{Kind: "close", Tab: 1}, "agent wolf is using it")
	refused(ana, Action{Kind: "close"}, "others are in this browser")
	// Both work at once, each in its own page, and both pages live.
	var wg sync.WaitGroup
	for who, name := range map[string]string{wolf: "lobo da loja", ana: "ana do banco"} {
		wg.Go(func() {
			text, err := m.Act(ctx, who, "abas", Action{Kind: "type", Ref: 1, Text: name})
			if err != nil || !strings.Contains(text, `"Nome" = "`+name+`"`) {
				t.Errorf("%s typing: %v\n%s", who, err, text)
			}
		})
	}
	wg.Wait()
	one, two := b.tab(1), b.tab(2)
	if d1, d2 := draws(one), draws(two); !d1 || !d2 {
		t.Fatalf("a tab that an agent uses isn't drawn: %v %v", d1, d2)
	}
	s := b.State()
	if s.Tabs[0].Driver != wolf || s.Tabs[1].Driver != ana || s.Tabs[0].Agent != "wolf" || s.Tabs[1].Agent != "ana" {
		t.Fatalf("who is in each tab: %+v", s.Tabs)
	}

	// A person watches one tab and then the other: it takes nothing from anyone.
	viewer := b.Watch(ctx, "user:bia", 1, false)
	other := b.Watch(ctx, "user:bia", 2, false)
	defer b.Unwatch(other)
	at := func(v *Viewer) int {
		b.mu.Lock()
		defer b.mu.Unlock()
		if v.tab == nil {
			return 0
		}
		return v.tab.n
	}
	picture := func(v *Viewer) func() bool {
		return func() bool { frames, _, _ := v.Next(); return frames != nil }
	}
	until("the pictures of two tabs", picture(viewer))
	until("the pictures of two tabs", picture(other))
	b.Input(ctx, viewer, Input{T: "tab", N: 2})
	until("the picture of the other tab", picture(viewer))
	b.Input(ctx, viewer, Input{T: "tab", N: 1})
	if s := b.State(); s.Tabs[0].Driver != wolf || s.Tabs[1].Driver != ana || at(viewer) != 1 || at(other) != 2 {
		t.Fatalf("watching took a tab: %+v", s.Tabs)
	}
	// They take wolf's: wolf waits, or goes on in another tab, and ana goes on.
	if err := b.Input(ctx, viewer, Input{T: "key", Type: "keyDown", Key: "Tab", Code: "Tab", VK: 9}); err != nil {
		t.Fatal(err)
	}
	refused(wolf, Action{Kind: "read"}, "bia is using tab 1")
	has(act(ana, Action{Kind: "type", Ref: 1, Text: "segue"}), `"Nome" = "segue"`)
	has(act(wolf, Action{Kind: "open", URL: page("Outra"), NewTab: true}), "1 Loja (bia is using it) | 2 Banco (agent ana is using it) | 3* Outra")
	if at(viewer) != 1 {
		t.Fatalf("who drives was taken to tab %d", at(viewer))
	}
	// Another person takes it from them, and it is hers; then they take it back.
	carla := b.Watch(ctx, "user:carla", 1, false)
	if err := b.Input(ctx, carla, Input{T: "key", Type: "keyDown", Key: "Tab", Code: "Tab", VK: 9}); err != nil {
		t.Fatal(err)
	}
	b.Give(ctx, "user:bia", 1, "")
	if s := b.State().Tabs[0]; s.Driver != "user:carla" || s.Waiting != "wolf" {
		t.Fatalf("another person took the tab: %+v", s)
	}
	refused(wolf, Action{Kind: "read", Tab: 1}, "carla is using tab 1")
	b.Unwatch(carla)
	b.Take(ctx, "user:bia", 1)
	b.Give(ctx, "user:bia", 1, "pronto")
	events, err := q.ListEvents(ctx, db.ListEventsParams{MaxEvents: 10})
	if err != nil || len(events) != 1 || events[0].EventType != "browser.abas.returned" || !strings.Contains(events[0].Context, `"tab":1`) || !strings.Contains(events[0].Context, "bia is done in the tab.") || !strings.Contains(events[0].Context, "Loja") {
		t.Fatalf("giving one tab back: %+v %v", events, err)
	}
	// wolf goes back to it, and who watched its other tab would go along.
	b.Input(ctx, viewer, Input{T: "tab", N: 3})
	has(act(wolf, Action{Kind: "read", Tab: 1}), "tabs: 1* Loja", "3 Outra (yours)")
	if at(viewer) != 1 || at(other) != 2 {
		t.Fatalf("watching wolf work: at %d and %d", at(viewer), at(other))
	}

	// A window that a page opens is where its agent goes on; closed, it is back.
	has(act(ana, Action{Kind: "click", Ref: 2}), "4* Janela de Banco", `button "Fechar"`)
	if s := b.State(); at(other) != 4 || s.Tabs[1].Driver != "" || s.Tabs[3].Driver != ana {
		t.Fatalf("the window a page opened: watched %d, %+v", at(other), s.Tabs)
	}
	act(ana, Action{Kind: "click", Ref: 1})
	until("back where the window came from", func() bool { return at(other) == 2 && b.State().Tabs[1].Driver == ana })
	has(act(ana, Action{Kind: "read"}), "2* Banco")

	// A picture of a tab that isn't in front comes at once, and it lives on.
	b.front(ctx, one)
	began := time.Now()
	if shot, err := b.Screenshot(ctx, ana, 0); err != nil || len(shot) < 1000 || time.Since(began) > 5*time.Second || !draws(two) {
		t.Fatalf("the picture of a tab behind: %d bytes in %s, %v", len(shot), time.Since(began), err)
	}

	// Both ask a person for something, each in its own tab, which waits.
	for _, slug := range []string{"wolf", "ana"} {
		if said, err := m.Ask(ctx, slug, "abas", "Entrar como "+slug, nil); err != nil || !strings.Contains(said, "asked.") {
			t.Fatalf("%s asking: %q %v", slug, said, err)
		}
	}
	refused(wolf, Action{Kind: "read", Tab: 2}, `agent "ana" asked the owner`)
	waits, err := m.Requests(ctx)
	if err != nil || len(waits["abas"]) != 2 || waits["abas"][0].Tab != 1 || waits["abas"][1].Tab != 2 {
		t.Fatalf("what waits: %+v %v", waits, err)
	}
	// Nexus restarts, and Chrome doesn't: what waits is still in its tab.
	b.Unwatch(viewer)
	b.Unwatch(other)
	again := New(pool, where, os.Getenv("NEXUS_TEST_BROWSER_TOKEN"))
	again.AllowLocal()
	again.reconnect(ctx)
	until("the conversation of before ending", func() bool { return m.Get("abas") == nil })
	m, b = again, again.Get("abas")
	// And each tab is still whose it was.
	mine := map[string]int{}
	for _, tab := range b.State().Tabs {
		mine[tab.Agent+" "+tab.Title]++
	}
	if len(mine) != 3 || mine["wolf Loja"] != 1 || mine["ana Banco"] != 1 || mine["wolf Outra"] != 1 {
		t.Fatalf("whose the tabs are after a restart: %v", mine)
	}
	has(act(wolf, Action{Kind: "read"}), "* Loja")
	waits, err = m.Requests(ctx)
	if err != nil || len(waits["abas"]) != 2 || waits["abas"][0].Tab == 0 || waits["abas"][1].Tab == 0 {
		t.Fatalf("what waits after a restart: %+v %v", waits, err)
	}
	if err := b.Take(ctx, "user:bia", waits["abas"][1].Tab); err != nil {
		t.Fatal(err)
	}
	b.Give(ctx, "user:bia", waits["abas"][1].Tab, "")
	left, err := m.Requests(ctx)
	if err != nil || len(left["abas"]) != 1 || left["abas"][0].AgentSlug != "wolf" {
		t.Fatalf("answering ana answered: %+v %v", left, err)
	}
	has(act(ana, Action{Kind: "read"}), "* Banco", `"Nome" = "segue"`)

	// A tab that nobody uses any more rests, and a picture of it still comes.
	banco := b.at[ana]
	b.mu.Lock()
	banco.drove = time.Now().Add(-time.Hour)
	b.mu.Unlock()
	loja := b.tab(waits["abas"][0].Tab)
	b.front(ctx, loja)
	b.tick(ctx)
	if draws(banco) {
		t.Fatal("a tab nobody uses is drawn")
	}
	if shot, err := b.Screenshot(ctx, User, banco.n); err != nil || len(shot) < 1000 {
		t.Fatalf("the picture of a tab at rest: %d bytes %v", len(shot), err)
	}
	// Who closes its only tab is left with none, and takes no other, even one
	// that is free; who has another of its own goes on in it.
	act(User, Action{Kind: "open", URL: page("Da pessoa"), NewTab: true})
	free := b.at[User].n
	b.Give(ctx, User, free, "")
	const bia = "agent:bia"
	act(bia, Action{Kind: "open", URL: page("Da bia"), NewTab: true})
	has(act(bia, Action{Kind: "close", Tab: b.at[bia].n}), "is closed, and you have none now", "Da pessoa")
	if t2 := b.tab(free); t2.driver != "" || t2.agent != "" || b.at[bia] != nil {
		t.Fatalf("closing a tab took another: %+v", b.State().Tabs)
	}
	act(ana, Action{Kind: "open", URL: page("Mais uma"), NewTab: true})
	has(act(ana, Action{Kind: "close", Tab: b.at[ana].n}), "* Banco")
	// Any number at once has an end.
	for n := len(b.State().Tabs); n < MaxTabs; n++ {
		act(ana, Action{Kind: "open", URL: page("Mais"), NewTab: true})
	}
	refused(ana, Action{Kind: "open", URL: page("Demais"), NewTab: true}, "this browser has 8 tabs")
	stored, _ := m.Stored(ctx)
	t.Logf("%d tabs: %d MB", len(b.State().Tabs), stored["abas"].Memory>>20)
}
