package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/cookiejar"
	"testing"
	"time"

	"github.com/coder/websocket"

	"nexus/internal/api"
	"nexus/internal/db"
	"nexus/internal/db/dbtest"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

// The whole server: log in, create a subscribed agent, send an event and see
// the answer live. After a restart, the agent goes on in the same session.
func TestServe(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)
	if err := api.SaveUser(ctx, pool, "joao@example.com", "Joao", "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	t.Setenv("DATABASE_URL", pool.Config().ConnString())
	t.Setenv("NEXUS_ADDR", addr)
	url := "http://" + addr
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}

	start := func() (stop func()) {
		t.Helper()
		runCtx, cancel := context.WithCancel(ctx)
		stopped := make(chan error, 1)
		go func() { stopped <- serve(runCtx) }()
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			if resp, err := client.Get(url + "/api/me"); err == nil {
				resp.Body.Close()
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("the server didn't start")
			}
		}
		return func() {
			t.Helper()
			cancel()
			select {
			case err := <-stopped:
				if err != nil {
					t.Errorf("serve = %v after a stop", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the server didn't stop")
			}
		}
	}
	post := func(path string, in any) {
		t.Helper()
		body, _ := json.Marshal(in)
		resp, err := client.Post(url+path, "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("POST %s = %s", path, resp.Status)
		}
	}
	// ask sends an event and waits for its answer on the live connection,
	// which is left open: it must not hold up a stop.
	ask := func() {
		t.Helper()
		wait, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		conn, _, err := websocket.Dial(wait, url+"/ws", &websocket.DialOptions{HTTPClient: client})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.CloseNow() })
		post("/api/events", map[string]string{"event_type": "order.new", "context": "order 7"})
		for answered, done := false, false; !answered || !done; { // done: the turn was saved
			_, message, err := conn.Read(wait)
			if err != nil {
				t.Fatal(err)
			}
			var e db.EventFeed
			if err := json.Unmarshal(message, &e); err != nil {
				t.Fatal(err)
			}
			answered = answered || e.Source == "agent:ana" && e.EventType == "echo"
			done = done || e.EventType == "order.new" && e.Status == "done"
		}
	}

	stop := start()
	post("/api/login", map[string]string{"email": "joao@example.com", "password": "correct horse battery"})
	post("/api/engines", map[string]any{"slug": "eco", "kind": "nexus", "name": "Eco", "provider_slug": "fake", "model": "echo"})
	post("/api/agents", map[string]any{
		"slug": "ana", "name": "Ana", "prompt": "", "engine_slug": "eco",
		"event_types": []string{"order.new"},
	})
	ask()
	stop()

	stop = start()
	ask()
	stop()

	var sessions, messages int
	err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM agent_sessions), (SELECT count(*) FROM session_messages)`).
		Scan(&sessions, &messages)
	if err != nil || sessions != 1 || messages != 8 {
		t.Errorf("%d sessions with %d messages (%v), want one with both turns", sessions, messages, err)
	}
}
