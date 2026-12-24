package browser

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"nexus/internal/db"
	"nexus/internal/db/dbtest"
)

// TestNotifications needs a browsers' host that reaches the internet: a
// notification needs a page of a secure origin, and the host's way out
// reaches no address of this machine.
func TestNotifications(t *testing.T) {
	where := os.Getenv("NEXUS_TEST_BROWSER_URL")
	if where == "" {
		t.Skip("NEXUS_TEST_BROWSER_URL is not set")
	}
	pool := dbtest.New(t)
	q := db.New(pool)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if err := q.CreateBrowser(ctx, db.CreateBrowserParams{Slug: "avisos", Name: "Avisos", IdleMinutes: 15}); err != nil {
		t.Fatal(err)
	}
	m := New(pool, where, os.Getenv("NEXUS_TEST_BROWSER_TOKEN"))
	m.Forget(ctx, "avisos", User)
	defer m.Forget(context.Background(), "avisos", User)
	const page = "https://example.com/"
	if _, err := m.Act(ctx, User, "avisos", Action{Kind: "open", URL: page}); err != nil {
		t.Fatal(err)
	}
	eval := func(expression string) string {
		t.Helper()
		b := m.Get("avisos")
		if b == nil {
			t.Fatal("the browser is closed")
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
	notices := func() []db.EventFeed {
		t.Helper()
		list, err := q.ListEvents(ctx, db.ListEventsParams{EventTypes: []string{"browser.avisos.notification"}, MaxEvents: 20})
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	wait := func(what string, until func() bool) {
		t.Helper()
		for range 150 {
			if until() {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("it didn't happen: %s", what)
	}

	// Off, which is how a browser starts: no site may show one, and nothing
	// of Nexus is in the page.
	if got := eval("Notification.permission"); got != `"denied"` {
		t.Fatalf("off, the permission is %s", got)
	}
	if got := eval("typeof " + noticeBinding); got != `"undefined"` {
		t.Fatalf("off, the page has Nexus's binding: %s", got)
	}

	// On: the browser opens again by itself, with its tab, and every site may.
	if _, err := q.UpdateBrowser(ctx, db.UpdateBrowserParams{Slug: "avisos", Name: "Avisos", Enabled: new(true), IdleMinutes: 15, Notifications: new(true)}); err != nil {
		t.Fatal(err)
	}
	old := m.Get("avisos")
	m.Refresh(ctx, "avisos")
	wait("the browser opened again", func() bool {
		b := m.Get("avisos")
		return b != nil && b != old && b.tab(0) != nil && strings.HasPrefix(b.tab(0).url, page)
	})
	wait("the page loaded with the setting", func() bool { return eval("Notification.permission") == `"granted"` })
	if got := eval("typeof " + noticeBinding); got != `"undefined"` {
		t.Fatalf("the page can see Nexus's binding: %s", got)
	}

	// A page shows one: it becomes an event, with what it showed and where.
	eval(`new Notification("Nova mensagem", { body: "Oi, tudo bem?", tag: "conversa-1" }) instanceof Notification`)
	wait("the notification's event", func() bool { return len(notices()) == 1 })
	e := notices()[0]
	var told map[string]string
	if err := json.Unmarshal([]byte(e.Context), &told); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"browser": "avisos", "from": "page", "site": "example.com", "title": "Nova mensagem", "body": "Oi, tudo bem?", "tag": "conversa-1"}
	for k, v := range want {
		if told[k] != v {
			t.Errorf("%s = %q, want %q (%s)", k, told[k], v, e.Context)
		}
	}
	if e.Source != "browser:avisos" {
		t.Errorf("source %q", e.Source)
	}
	// What the page gets is a Notification as any, and calling it without new
	// fails as it did.
	if got := eval(`(() => { try { Notification("x"); return "called" } catch (e) { return e.constructor.name } })()`); got != `"TypeError"` {
		t.Errorf("Notification called without new: %s", got)
	}
}
