package browser

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"nexus/internal/db"
	"nexus/internal/db/dbtest"
)

// TestRename moves an open browser to another slug: what a site saved in it,
// as a login would be, is still there after, and the browser is open again.
// It needs a browsers' host that reaches the internet.
func TestRename(t *testing.T) {
	where := os.Getenv("NEXUS_TEST_BROWSER_URL")
	if where == "" {
		t.Skip("NEXUS_TEST_BROWSER_URL is not set")
	}
	pool := dbtest.New(t)
	q := db.New(pool)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	for _, slug := range []string{"antigo", "outro"} {
		if err := q.CreateBrowser(ctx, db.CreateBrowserParams{Slug: slug, Name: slug, IdleMinutes: 15}); err != nil {
			t.Fatal(err)
		}
	}
	m := New(pool, where, os.Getenv("NEXUS_TEST_BROWSER_TOKEN"))
	for _, slug := range []string{"antigo", "novo", "outro"} {
		m.Forget(ctx, slug, User)
		defer m.Forget(context.Background(), slug, User)
	}
	eval := func(slug, expression string) string {
		t.Helper()
		b := m.Get(slug)
		if b == nil {
			t.Fatalf("%s is closed", slug)
		}
		var out struct {
			Result struct {
				Value any `json:"value"`
			} `json:"result"`
		}
		if err := b.call(ctx, b.tab(0).session, "Runtime.evaluate", map[string]any{"expression": expression, "returnByValue": true, "awaitPromise": true}, &out); err != nil {
			t.Fatal(err)
		}
		v, _ := json.Marshal(out.Result.Value)
		return string(v)
	}
	if _, err := m.Act(ctx, User, "antigo", Action{Kind: "open", URL: "https://example.com/"}); err != nil {
		t.Fatal(err)
	}
	eval("antigo", `localStorage.setItem('login', 'ana'); document.cookie = 'sessao=ana; max-age=86400; secure'; 'ok'`)

	if err := m.Rename(ctx, "antigo", "outro", User); err == nil {
		t.Fatal("it renamed onto a browser that exists")
	}
	if err := m.Rename(ctx, "antigo", "Novo X", User); err == nil {
		t.Fatal("it renamed to a bad slug")
	}
	if err := m.Rename(ctx, "antigo", "novo", User); err != nil {
		t.Fatal(err)
	}
	if m.Get("antigo") != nil || m.Get("novo") == nil {
		t.Fatalf("after the rename: antigo %v, novo %v", m.Get("antigo") != nil, m.Get("novo") != nil)
	}
	if _, err := q.GetBrowser(ctx, "antigo"); err == nil {
		t.Fatal("the old slug is still there")
	}
	for range 100 { // the tabs it had come back
		if b := m.Get("novo"); b != nil && len(b.tabs) > 0 && b.tab(0).url == "https://example.com/" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if got := eval("novo", `localStorage.getItem('login') + ' ' + document.cookie`); got != `"ana sessao=ana"` {
		t.Fatalf("what the site saved: %s", got)
	}
	stored, err := m.Stored(ctx)
	if err != nil || !stored["novo"].Running || stored["antigo"].Slug != "" {
		t.Fatalf("the host has %+v, %v", stored, err)
	}
}
