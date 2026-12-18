package db_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nexus/internal/db"
	"nexus/internal/db/dbtest"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

var ctx = context.Background()

func addAgent(t *testing.T, q *db.Queries, slug string, types ...string) {
	t.Helper()
	if _, err := q.CreateAgent(ctx, db.CreateAgentParams{Slug: slug, Name: slug, EngineSlug: dbtest.Engine(t, q, "m", "")}); err != nil {
		t.Fatal(err)
	}
	if err := q.AddSubscriptions(ctx, db.AddSubscriptionsParams{AgentSlug: slug, EventTypes: types}); err != nil {
		t.Fatal(err)
	}
}

func addEvent(t *testing.T, q *db.Queries, p db.CreateEventParams) db.EventFeed {
	t.Helper()
	if p.Source == "" {
		p.Source = "user"
	}
	id, err := q.CreateEvent(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	return get(t, q, id)
}

func get(t *testing.T, q *db.Queries, id string) db.EventFeed {
	t.Helper()
	e, err := q.GetEvent(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

type delivery struct {
	Status, Reason string
	Directed       bool
}

func deliveries(t *testing.T, e db.EventFeed) map[string]delivery {
	t.Helper()
	var all map[string]delivery
	if err := json.Unmarshal(e.Deliveries, &all); err != nil {
		t.Fatal(err)
	}
	return all
}

// deliver sets an agent's delivery and returns the event.
func deliver(t *testing.T, q *db.Queries, id, agent, status string) db.EventFeed {
	t.Helper()
	n, err := q.SetDelivery(ctx, db.SetDeliveryParams{EventID: id, Agent: agent, Status: status})
	if n != 1 || err != nil {
		t.Fatal(n, err)
	}
	return get(t, q, id)
}

func inbox(t *testing.T, q *db.Queries, agent string) (ids []string) {
	t.Helper()
	events, err := q.Inbox(ctx, db.InboxParams{Agent: agent, MaxEvents: 10})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		ids = append(ids, e.ID)
	}
	return ids
}

func TestRouting(t *testing.T) {
	pool := dbtest.New(t)
	q := db.New(pool)
	addAgent(t, q, "ana", "order.new")
	addAgent(t, q, "bia", "order.new")
	addAgent(t, q, "caio")
	addAgent(t, q, "off", "order.new")
	if _, err := pool.Exec(ctx, "UPDATE agents SET enabled = false WHERE slug = 'off'"); err != nil {
		t.Fatal(err)
	}

	// The receivers, and whether the event is directed to them.
	for _, tt := range []struct {
		name      string
		event     db.CreateEventParams
		receivers map[string]bool
	}{
		{"subscribers", db.CreateEventParams{EventType: "order.new"}, map[string]bool{"ana": false, "bia": false}},
		{"directed and subscribers", db.CreateEventParams{EventType: "order.new", Agents: []string{"caio"}},
			map[string]bool{"ana": false, "bia": false, "caio": true}},
		{"directed to several, one of them twice and subscribed",
			db.CreateEventParams{EventType: "order.new", Agents: []string{"caio", "ana", "ana"}},
			map[string]bool{"ana": true, "bia": false, "caio": true}},
		{"directed to a disabled agent too", db.CreateEventParams{EventType: "other", Agents: []string{"off", "caio"}},
			map[string]bool{"off": true, "caio": true}},
		{"not back to its author", db.CreateEventParams{EventType: "order.new", Source: "agent:ana"}, map[string]bool{"bia": false}},
		{"back to its author if directed", db.CreateEventParams{EventType: "other", Source: "agent:ana", Agents: []string{"ana"}},
			map[string]bool{"ana": true}},
		{"nobody", db.CreateEventParams{EventType: "other"}, map[string]bool{}},
	} {
		e := addEvent(t, q, tt.event)
		got := map[string]bool{}
		for slug, d := range deliveries(t, e) {
			got[slug] = d.Directed
			if d.Status != "new" {
				t.Errorf("%s: delivery to %s is %s, want new", tt.name, slug, d.Status)
			}
		}
		if !maps.Equal(got, tt.receivers) {
			t.Errorf("%s: receivers = %v, want %v", tt.name, got, tt.receivers)
		}
		if nobody := len(tt.receivers) == 0; nobody != (e.Status == "done") || nobody != (e.StatusContext != nil) {
			t.Errorf("%s: status = %s, context = %v", tt.name, e.Status, e.StatusContext)
		}
	}

	// Receivers are fixed: subscribing later doesn't bring old events.
	addAgent(t, q, "late", "order.new")
	if ids := inbox(t, q, "late"); len(ids) != 0 {
		t.Errorf("late subscriber got events %v", ids)
	}

	// One agent that doesn't exist, and nothing is created.
	before := count(t, pool, "events")
	_, err := q.CreateEvent(ctx, db.CreateEventParams{EventType: "x", Agents: []string{"ana", "nobody"}, Source: "user"})
	if err == nil || count(t, pool, "events") != before {
		t.Errorf("event to an agent that doesn't exist: %v, %d events", err, count(t, pool, "events"))
	}
	// Agents with deliveries stay, and with them the history.
	if _, err := pool.Exec(ctx, "DELETE FROM agents WHERE slug = 'caio'"); err == nil {
		t.Error("an agent with deliveries was deleted")
	}
}

func TestTypePatterns(t *testing.T) {
	pool := dbtest.New(t)
	for _, tt := range []struct {
		typ, pattern string
		want         bool
	}{
		{"order.new", "order.new", true},
		{"order.new", "order.*", true},
		{"order.new.urgent", "order.*", true},
		{"order", "order.*", false},
		{"orders.new", "order.*", false},
		{"my.order.new", "order.*", false},
		{"order.error", "*.error", true},
		{"order.error.old", "*.error", false},
		{"a.b.c", "a.*.c", true},
		{"anything", "*", true},
		{"orderxnew", "order_new", false},
		{"order_new", "order_new", true},
		{"order", "%", false},
		{"order", `order\`, false},
	} {
		var got bool
		if err := pool.QueryRow(ctx, "SELECT type_matches($1, $2)", tt.typ, tt.pattern).Scan(&got); err != nil || got != tt.want {
			t.Errorf("%s matches %s = %v, %v; want %v", tt.typ, tt.pattern, got, err, tt.want)
		}
	}

	q := db.New(pool)
	addAgent(t, q, "ana", "order.*", "*.new") // both match, but it is one delivery
	addAgent(t, q, "bia", "order_*")
	e := addEvent(t, q, db.CreateEventParams{EventType: "order.new"})
	if d := deliveries(t, e); len(d) != 1 || d["ana"].Status != "new" {
		t.Errorf("deliveries = %s, want only ana", e.Deliveries)
	}
}

func count(t *testing.T, pool *pgxpool.Pool, table string) (n int) {
	t.Helper()
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestDeliveries(t *testing.T) {
	q := db.New(dbtest.New(t))
	addAgent(t, q, "ana", "order.new")
	addAgent(t, q, "bia", "order.new")
	first := addEvent(t, q, db.CreateEventParams{EventType: "order.new"})
	second := addEvent(t, q, db.CreateEventParams{EventType: "order.new"})

	if ids := inbox(t, q, "ana"); !slices.Equal(ids, []string{first.ID, second.ID}) {
		t.Errorf("ana's inbox = %v, want both events, oldest first", ids)
	}
	if e := deliver(t, q, first.ID, "ana", "done"); e.Status != "pending" {
		t.Errorf("one of two done: status = %s, want pending", e.Status)
	}
	if e := get(t, q, second.ID); e.Status != "new" {
		t.Errorf("the other event became %s", e.Status)
	}
	if ids := inbox(t, q, "ana"); !slices.Equal(ids, []string{second.ID}) {
		t.Errorf("ana's inbox = %v, want only the second event", ids)
	}
	if ids := inbox(t, q, "bia"); !slices.Equal(ids, []string{first.ID, second.ID}) {
		t.Errorf("bia's inbox = %v, want both events", ids)
	}

	reason := "waiting for payment"
	if _, err := q.SetDelivery(ctx, db.SetDeliveryParams{EventID: first.ID, Agent: "bia", Status: "pending", Reason: &reason}); err != nil {
		t.Fatal(err)
	}
	e := get(t, q, first.ID)
	if d := deliveries(t, e); e.Status != "pending" || d["bia"].Reason != reason || d["ana"].Status != "done" {
		t.Errorf("status = %s, deliveries = %s", e.Status, e.Deliveries)
	}
	if e := deliver(t, q, first.ID, "bia", "done"); e.Status != "done" || deliveries(t, e)["bia"].Reason != "" {
		t.Errorf("all done: status = %s, deliveries = %s", e.Status, e.Deliveries)
	}

	if n, err := q.SetDelivery(ctx, db.SetDeliveryParams{EventID: first.ID, Agent: "caio", Status: "done"}); n != 0 || err != nil {
		t.Errorf("delivery to an agent that doesn't receive it: %d, %v", n, err)
	}
}

// Agents that finish the same event at the same time, in open transactions,
// must not leave it pending.
func TestConcurrentDeliveries(t *testing.T) {
	pool := dbtest.New(t)
	q := db.New(pool)
	const agents = 4 // at most the pool's connections
	var slugs []string
	for i := range agents {
		slugs = append(slugs, fmt.Sprintf("a%d", i))
		addAgent(t, q, slugs[i])
	}
	for range 25 {
		id := addEvent(t, q, db.CreateEventParams{EventType: "x", Agents: slugs}).ID
		var begun, finished sync.WaitGroup
		begun.Add(agents)
		for _, slug := range slugs {
			finished.Go(func() {
				err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
					_, err := tx.Exec(ctx, "SELECT 1")
					begun.Done()
					begun.Wait()
					if err != nil {
						return err
					}
					if _, err := db.New(tx).SetDelivery(ctx, db.SetDeliveryParams{EventID: id, Agent: slug, Status: "done"}); err != nil {
						return err
					}
					time.Sleep(time.Millisecond) // the others are waiting for this one
					return nil
				})
				if err != nil {
					t.Error(err)
				}
			})
		}
		finished.Wait()
		if e := get(t, q, id); e.Status != "done" {
			t.Fatalf("after every agent finished: status = %s (%s)", e.Status, e.Deliveries)
		}
	}
}

// Hops count how long a chain of events is, with no limit.
func TestHops(t *testing.T) {
	q := db.New(dbtest.New(t))
	e := addEvent(t, q, db.CreateEventParams{EventType: "x"})
	other := addEvent(t, q, db.CreateEventParams{EventType: "x"})
	for want := int32(1); want <= 20; want++ {
		e = addEvent(t, q, db.CreateEventParams{EventType: "x", ParentIds: []string{other.ID, e.ID}})
		if e.Hops != want {
			t.Fatalf("hops = %d, want %d", e.Hops, want)
		}
	}
}

func TestNotify(t *testing.T) {
	pool := dbtest.New(t)
	q := db.New(pool)
	addAgent(t, q, "ana", "x")
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "LISTEN events"); err != nil {
		t.Fatal(err)
	}

	e := addEvent(t, q, db.CreateEventParams{EventType: "x"})
	deliver(t, q, e.ID, "ana", "done")
	for _, change := range []string{"insert", "update"} {
		wait, cancel := context.WithTimeout(ctx, 5*time.Second)
		n, err := conn.Conn().WaitForNotification(wait)
		cancel()
		if err != nil || n.Payload != e.ID {
			t.Fatalf("%s: notification = %+v, %v; want event %s", change, n, err, e.ID)
		}
	}
}

func TestProviders(t *testing.T) {
	q := db.New(dbtest.New(t))
	key := "test-key"
	for _, slug := range []string{"go1", "go2"} {
		if err := q.CreateProvider(ctx, db.CreateProviderParams{Slug: slug, Kind: "opencode", Name: slug, ApiKey: &key}); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := q.UpdateProvider(ctx, db.UpdateProviderParams{Slug: "go1", Name: "Renamed"}); n != 1 || err != nil {
		t.Fatalf("UpdateProvider = %d, %v", n, err)
	}
	if p, err := q.GetProvider(ctx, "go1"); err != nil || p.Name != "Renamed" || p.ApiKey == nil || *p.ApiKey != key {
		t.Errorf("after renaming: %+v, %v; want the key kept", p, err)
	}
	providers, err := q.ListProviders(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range providers {
		got = append(got, fmt.Sprintf("%s:%s:%v", p.Slug, p.Kind, p.Connected))
	}
	if want := []string{"fake:fake:false", "go1:opencode:true", "go2:opencode:true"}; !slices.Equal(got, want) {
		t.Errorf("providers = %v, want %v", got, want)
	}
	_, err = q.CreateEngine(ctx, db.CreateEngineParams{Slug: "e", Kind: "nexus", Name: "E", ProviderSlug: "nope", Model: "m"})
	if err == nil {
		t.Error("engine with an unknown provider was accepted")
	}
	_, err = q.CreateAgent(ctx, db.CreateAgentParams{Slug: "ana", Name: "Ana", EngineSlug: "nope"})
	if err == nil {
		t.Error("agent with an unknown engine was accepted")
	}
}
