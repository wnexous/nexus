package browser

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"nexus/internal/db"
	"nexus/internal/db/dbtest"
)

// A page with a button, a field, and frames whose clicks it isn't told of:
// one of another origin, and one inside a closed shadow root.
const reachPage = `<!doctype html><title>0</title><body style="margin:0">
<button onclick="document.title = +document.title + 1">Contar</button><input aria-label=Nome>
<p id=identity></p><div id=closed style="position:absolute;top:300px"></div>
<iframe style="position:absolute;top:100px;left:0;width:200px;height:100px;border:0" src="data:text/html,<body>outra"></iframe>
<script>
identity.textContent = 'identity: ' + ('IdentityCredential' in window);
closed.attachShadow({mode: 'closed'}).innerHTML = '<iframe style="width:200px;height:100px;border:0" src="data:text/html,<body>fechada"></iframe>';
</script>`

// TestReach tells whoever acts when the page didn't get it, and only then.
// It needs a browsers' host.
func TestReach(t *testing.T) {
	where := os.Getenv("NEXUS_TEST_BROWSER_URL")
	if where == "" {
		t.Skip("NEXUS_TEST_BROWSER_URL is not set")
	}
	pool := dbtest.New(t)
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Second)
	defer cancel()
	if err := db.New(pool).CreateBrowser(ctx, db.CreateBrowserParams{Slug: "alcance", Name: "Alcance", IdleMinutes: 15}); err != nil {
		t.Fatal(err)
	}
	m := New(pool, where, os.Getenv("NEXUS_TEST_BROWSER_TOKEN"))
	m.AllowLocal()
	m.Forget(ctx, "alcance", User)
	defer m.Forget(context.Background(), "alcance", User)
	// Each act is in a tab of its own, which nobody has used yet.
	fresh := func() (*Browser, *Tab, string) {
		t.Helper()
		text, err := m.Act(ctx, User, "alcance", Action{Kind: "open", URL: "data:text/html," + url.PathEscape(reachPage), NewTab: true})
		if err != nil {
			t.Fatal(err)
		}
		b := m.Get("alcance")
		b.mu.Lock()
		defer b.mu.Unlock()
		return b, b.at[User], text
	}
	for name, a := range map[string]Action{
		"click":                      {Kind: "click", Ref: 1},
		"type":                       {Kind: "type", Ref: 2, Text: "Ana"},
		"key":                        {Kind: "key", Key: "Tab"},
		"escape":                     {Kind: "key", Key: "Escape"},
		"mouse on the page":          {Kind: "mouse", Strokes: [][]float64{{600, 500}}},
		"mouse in a frame":           {Kind: "mouse", Strokes: [][]float64{{100, 150}}},
		"mouse in a closed frame":    {Kind: "mouse", Strokes: [][]float64{{100, 350}}},
		"right button in a frame":    {Kind: "mouse", Strokes: [][]float64{{100, 150}}, Button: "right"},
		"right button in the closed": {Kind: "mouse", Strokes: [][]float64{{100, 350}}, Button: "right"},
	} {
		b, tab, text := fresh()
		if !strings.Contains(text, "identity: false") {
			t.Fatalf("Chrome's own window to sign in is on:\n%s", text)
		}
		if _, err := m.Act(ctx, User, "alcance", a); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		m.Act(ctx, User, "alcance", Action{Kind: "close", Tab: tab.n})
		if name == "escape" || strings.Contains(name, " in ") { // of the first nothing is told, and the others are one with the mouse on the page
			continue
		}
		b, tab, _ = fresh()
		if err := b.call(ctx, tab.session, "Input.setIgnoreInputEvents", map[string]bool{"ignore": true}, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := m.Act(ctx, User, "alcance", a); !errors.Is(err, lost) {
			t.Errorf("%s, ignored: %v", name, err)
		}
		if name == "click" {
			v := b.Watch(ctx, User, tab.n, false)
			in := Input{T: "mouse", Type: "mousePressed", X: 600, Y: 500, Button: "left", Buttons: 1, Clicks: 1}
			if err := b.Input(ctx, v, in); !errors.Is(err, lost) {
				t.Errorf("a person's click, ignored: %v", err)
			}
			b.Unwatch(v)
		}
		m.Act(ctx, User, "alcance", Action{Kind: "close", Tab: tab.n})
	}
}
