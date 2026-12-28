package whatsapp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"nexus/internal/db"
	"nexus/internal/db/dbtest"
)

// A file that Evolution Go doesn't answer about holds what comes after it in
// its chat and the other files of its number: not the texts to other chats,
// nor another number's messages, nor those that come while it waits.
func TestStuckFile(t *testing.T) {
	pool := dbtest.New(t)
	q := db.New(pool)
	var mu sync.Mutex
	var got []string
	free := make(chan struct{})
	release := sync.OnceFunc(func() { close(free) })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var m struct{ Number, URL, Text string }
		json.Unmarshal(body, &m)
		mu.Lock()
		got = append(got, m.URL+m.Text)
		mu.Unlock()
		if strings.HasSuffix(m.URL, "stuck.mp4") {
			<-free
		}
		io.WriteString(w, `{"data":{"Info":{"ID":"X"}}}`)
	}))
	defer server.Close()
	defer release()
	if _, err := q.CreateIntegration(ctx, db.CreateIntegrationParams{Slug: "evo", Kind: "evolution", Name: "Evo", Url: server.URL, ApiKey: "k"}); err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"zap", "other"} {
		if _, err := q.CreateWhatsapp(ctx, db.CreateWhatsappParams{Slug: slug, Name: slug, Integration: "evo", InstanceID: slug, Token: slug, Kinds: []string{"message"}}); err != nil {
			t.Fatal(err)
		}
	}
	send := func(slug, context string) {
		t.Helper()
		if _, err := q.CreateEvent(ctx, db.CreateEventParams{EventType: "whatsapp." + slug + ".send", Source: "user", Context: context}); err != nil {
			t.Fatal(err)
		}
	}
	// arrived waits until the server got those, in any order, and no others.
	arrived := func(want ...string) {
		t.Helper()
		slices.Sort(want)
		var have []string
		for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			mu.Lock()
			have = slices.Sorted(slices.Values(got))
			mu.Unlock()
			if slices.Equal(have, want) {
				return
			}
		}
		t.Fatalf("got %q, want %q", have, want)
	}

	run, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	r := &Runner{Pool: pool}
	defer func() { stop(); <-done }()
	send("zap", `{"to": "+55 11 1111", "url": "https://x/stuck.mp4"}`)
	go func() { defer close(done); r.sendAll(run) }()
	arrived("https://x/stuck.mp4")

	send("zap", `{"to": "55111111@s.whatsapp.net", "text": "after it"}`)
	send("zap", `{"to": "552222", "url": "https://x/second.mp4"}`)
	send("zap", `{"to": "553333", "text": "elsewhere"}`)
	send("other", `{"to": "55111111", "text": "another number"}`)
	send("other", `{"to": "554444", "url": "https://x/its.mp4"}`)
	arrived("https://x/stuck.mp4", "elsewhere", "another number", "https://x/its.mp4")
	time.Sleep(sendEvery + 500*time.Millisecond) // it looks again, and still holds them
	arrived("https://x/stuck.mp4", "elsewhere", "another number", "https://x/its.mp4")

	release()
	arrived("https://x/stuck.mp4", "elsewhere", "another number", "https://x/its.mp4", "after it", "https://x/second.mp4")
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		due, err := q.DueWhatsappSends(ctx)
		if err != nil {
			t.Fatal(err)
		} else if len(due) == 0 {
			break
		} else if time.Now().After(end) {
			t.Fatalf("%d still due", len(due))
		}
	}
	arrived("https://x/stuck.mp4", "elsewhere", "another number", "https://x/its.mp4", "after it", "https://x/second.mp4") // each once
}

func TestReady(t *testing.T) {
	lanes := map[string][]string{
		"a1": {"chat a", "texts"}, "a2": {"chat a", "texts"}, "b1": {"chat b", "texts"},
		"A": {"chat a", "files"}, "B": {"chat b", "files"},
	}
	for _, c := range []struct{ going, due, want string }{
		{"", "a1 a2 b1", "a1"},   // a text at a time
		{"", "A a1 b1", "A b1"},  // a file, and a text of another chat
		{"A", "A a1 b1 B", "b1"}, // what is going isn't sent again
		{"A", "B b1", ""},        // b1 is after B, which waits for A
		{"b1", "a1 A", ""},       // A is after a1, in its chat
		{"a1", "a1 B", "B"},
	} {
		going := map[string][]string{}
		for _, id := range strings.Fields(c.going) {
			going[id] = lanes[id]
		}
		var due []db.DueWhatsappSendsRow
		for _, id := range strings.Fields(c.due) {
			due = append(due, db.DueWhatsappSendsRow{EventID: id})
		}
		var got []string
		for _, d := range ready(due, going, func(d db.DueWhatsappSendsRow) []string { return lanes[d.EventID] }) {
			got = append(got, d.EventID)
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("going %q, due %q: %q, want %q", c.going, c.due, got, c.want)
		}
	}
}

func TestChatKey(t *testing.T) {
	for to, want := range map[string]string{
		"+55 (41) 9999-0000": "554199990000", "554199990000@s.whatsapp.net": "554199990000",
		"120363000000000001@g.us": "120363000000000001@g.us", "77@lid": "77@lid",
	} {
		if got := chatKey(to); got != want {
			t.Errorf("%s: %s, want %s", to, got, want)
		}
	}
}
