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

// TestCopy makes a new browser out of an open one: what a site saved in the
// first, as a login would be, is in the copy, and the first is open again.
// It needs a browsers' host that reaches the internet.
func TestCopy(t *testing.T) {
	where := os.Getenv("NEXUS_TEST_BROWSER_URL")
	if where == "" {
		t.Skip("NEXUS_TEST_BROWSER_URL is not set")
	}
	pool := dbtest.New(t)
	q := db.New(pool)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	for _, slug := range []string{"original", "copia"} {
		if err := q.CreateBrowser(ctx, db.CreateBrowserParams{Slug: slug, Name: slug, IdleMinutes: 15}); err != nil {
			t.Fatal(err)
		}
	}
	m := New(pool, where, os.Getenv("NEXUS_TEST_BROWSER_TOKEN"))
	for _, slug := range []string{"original", "copia"} {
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
	if _, err := m.Act(ctx, User, "original", Action{Kind: "open", URL: "https://example.com/"}); err != nil {
		t.Fatal(err)
	}
	eval("original", `localStorage.setItem('login', 'ana'); document.cookie = 'sessao=ana; max-age=86400; secure'; 'ok'`)

	if err := m.Copy(ctx, "original", "copia", User); err != nil {
		t.Fatal(err)
	}
	if m.Get("original") == nil || m.Get("copia") != nil {
		t.Fatalf("after the copy: original open %v, copia open %v", m.Get("original") != nil, m.Get("copia") != nil)
	}
	if _, err := m.Open(ctx, "copia", User); err != nil {
		t.Fatal(err)
	}
	for range 100 { // the tabs of the original come in the copy
		if b := m.Get("copia"); b != nil {
			if t := b.tab(0); t != nil {
				b.mu.Lock()
				at := t.url
				b.mu.Unlock()
				if at == "https://example.com/" {
					break
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	for _, slug := range []string{"original", "copia"} {
		if got := eval(slug, `localStorage.getItem('login') + ' ' + document.cookie`); got != `"ana sessao=ana"` {
			t.Fatalf("what the site saved, in %s: %s", slug, got)
		}
	}
	// Only into a new one: not into a browser that has something saved.
	if err := m.Copy(ctx, "original", "copia", User); err == nil {
		t.Fatal("it copied over a browser that is open")
	}
}
