package phone

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"nexus/internal/db"
	"nexus/internal/db/dbtest"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

// A phone is a person's while they use it. When they give it back, or are
// gone, who watches sees it and the agent that waits is told, once.
func TestHand(t *testing.T) {
	pool := dbtest.New(t)
	ctx, q := t.Context(), db.New(pool)
	if _, err := pool.Exec(ctx, `INSERT INTO connections (slug, kind, name, config, secret) VALUES ('box', 'ssh', 'Box', '{}', '');
		INSERT INTO phones (slug, name, environment, port, width, height, dpi) VALUES ('zap', 'Zap', 'box', 15600, 720, 1440, 320);
		INSERT INTO agents (slug, name, prompt) VALUES ('ana', 'Ana', '')`); err != nil {
		t.Fatal(err)
	}
	m := New(pool)
	p := m.get("zap")
	p.running, p.used = true, time.Now()
	v := watching("user:bia", false)
	p.viewers[v] = true
	seen := func() (s State) {
		t.Helper()
		_, raw, _ := v.Next()
		if raw == nil {
			t.Fatal("who watches wasn't told")
		}
		json.Unmarshal(raw, &s)
		return s
	}
	told := func() int {
		events, err := q.ListEvents(ctx, db.ListEventsParams{MaxEvents: 10})
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range events {
			if e.EventType != "phone.zap.returned" || e.Source != "phone:zap" || !strings.Contains(e.Context, " is done with the phone.") || strings.Contains(e.Context, "owner") {
				t.Fatalf("%+v", e)
			}
		}
		return len(events)
	}
	ready := func() error { _, _, _, err := m.ready(context.Background(), "zap", "agent:ana"); return err }

	if err := ready(); err != nil || seen().Driver != "agent:ana" {
		t.Fatalf("an agent takes a free phone: %v", err)
	}
	m.Take("user:bia", "zap")
	if s := seen(); s.Driver != "user:bia" {
		t.Fatalf("taken: %+v", s)
	}
	if err := ready(); err == nil || !strings.Contains(err.Error(), "phone.zap.returned") {
		t.Fatalf("an agent, while a person uses it: %v", err)
	}
	if s := seen(); s.Waiting != "ana" || told() != 0 {
		t.Fatalf("while the agent waits: %+v", s)
	}
	m.settle(time.Now().Add(driveTime / 2)) // they are still there
	m.Give("user:bia", "zap")
	m.Give("user:bia", "zap")
	if s := seen(); s.Driver != "" || s.Waiting != "" || told() != 1 {
		t.Fatalf("given back: %+v, %d events", s, told())
	}
	if err := ready(); err != nil {
		t.Fatal(err)
	}
	// They stop touching it.
	m.Take("user:bia", "zap")
	ready()
	seen()
	m.settle(time.Now().Add(driveTime))
	if s := seen(); s.Driver != "" || told() != 2 {
		t.Fatalf("idle: %+v, %d events", s, told())
	}
	// Another person takes it from them: it is hers then, to give back.
	m.Take("user:bia", "zap")
	ready()
	seen()
	m.Take("user:carla", "zap")
	if s := seen(); s.Driver != "user:carla" || s.Waiting != "ana" {
		t.Fatalf("another person took it: %+v", s)
	}
	m.Give("user:bia", "zap")
	if m.State("zap").Driver != "user:carla" || told() != 2 {
		t.Fatal("who no longer has it gave it back")
	}
	m.Give("user:carla", "zap")
	if s := seen(); s.Driver != "" || told() != 3 {
		t.Fatalf("given back by the other: %+v, %d events", s, told())
	}
	// They leave, and another person goes on watching.
	m.Take("user:bia", "zap")
	delete(p.viewers, v)
	p.viewers[watching("user:carla", false)] = true
	m.settle(time.Now().Add(leaveTime / 2))
	if m.State("zap").Driver != "user:bia" {
		t.Fatal("it was given back too soon")
	}
	m.settle(time.Now().Add(leaveTime))
	if s := m.State("zap"); s.Driver != "" || told() != 3 {
		t.Fatalf("left: %+v, %d events", s, told())
	}
}
