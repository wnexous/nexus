package db_test

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"nexus/internal/db"
	"nexus/internal/db/dbtest"
)

var nanoid = regexp.MustCompile(`^[0-9A-Za-z_-]{21}$`)

// Events from before the NanoIDs keep their order, parents and deliveries,
// and open sessions go on.
func TestNanoIDMigration(t *testing.T) {
	pool := dbtest.New(t)
	conn := stdlib.OpenDBFromPool(pool)
	defer conn.Close()
	migrations, err := goose.NewProvider(goose.DialectPostgres, conn, os.DirFS("migrations"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrations.DownTo(ctx, 2); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO agents (slug, name, prompt, provider_slug, model) VALUES ('nexin', 'Nexin', '', 'fake', 'm');
		INSERT INTO events (event_type, context, targets, deliveries, source, parent_ids, hops) VALUES
			('a', 'first', '{nexin}', '{"nexin": {"status": "done"}}', 'user', '{}', 0),
			('b', 'second', '{}', '{}', 'agent:nexin', '{1}', 1),
			('a', 'third', '{nexin}', '{"nexin": {"status": "new"}}', 'user', '{}', 0),
			('b', 'fourth', '{}', '{}', 'agent:nexin', '{3,1}', 1);
		INSERT INTO agent_sessions (agent_slug, system, tools, provider_slug, model, effort, closed_at) VALUES
			('nexin', '', '{"event_id":{"type":"integer"}},{"event_id":{"type":"integer"}}', 'fake', 'm', '', now()),
			('nexin', '', '{"event_id":{"type":"integer"}},{"event_id":{"type":"integer"}}', 'fake', 'm', '', NULL);
		INSERT INTO session_messages (session_id, seq, body) VALUES (2, 0, '{ "id":1 }');`)
	if err != nil {
		t.Fatal(err)
	}

	check := func() {
		t.Helper()
		if _, err := migrations.Up(ctx); err != nil {
			t.Fatal(err)
		}
		q := db.New(pool)
		e, err := q.ListEvents(ctx, db.ListEventsParams{MaxEvents: 10})
		if err != nil {
			t.Fatal(err)
		}
		slices.Reverse(e)
		var contexts, ids []string
		for _, e := range e {
			contexts, ids = append(contexts, e.Context), append(ids, e.ID)
			if !nanoid.MatchString(e.ID) {
				t.Errorf("id = %q", e.ID)
			}
		}
		if strings.Join(contexts, " ") != "first second third fourth" || len(slices.Compact(slices.Sorted(slices.Values(ids)))) != 4 {
			t.Fatalf("events = %v %v", contexts, ids)
		}
		if len(e[0].ParentIds) != 0 || !slices.Equal(e[1].ParentIds, ids[:1]) || !slices.Equal(e[3].ParentIds, []string{ids[2], ids[0]}) {
			t.Errorf("parents = %v, %v, %v; ids = %v", e[0].ParentIds, e[1].ParentIds, e[3].ParentIds, ids)
		}
		if in := inbox(t, q, "nexin"); !slices.Equal(in, ids[2:3]) {
			t.Errorf("inbox = %v, want the third event", in)
		}
		session, err := q.OpenSession(ctx, "nexin")
		if err != nil || strings.Count(session.Tools, `"event_id":{"type":"string"}`) != 2 || strings.Contains(session.Tools, `"event_id":{"type":"integer"}`) {
			t.Errorf("open session = %+v, %v", session, err)
		}
		if m, err := q.SessionMessages(ctx, session.ID); err != nil || len(m) != 1 || m[0].Body != `{ "id":1 }` {
			t.Errorf("its messages = %v, %v", m, err)
		}
	}
	check()
	// Down keeps the order and parents too.
	if _, err := migrations.DownTo(ctx, 2); err != nil {
		t.Fatal(err)
	}
	var parents []int64
	if err := pool.QueryRow(ctx, "SELECT parent_ids FROM events WHERE id = 4").Scan(&parents); err != nil || !slices.Equal(parents, []int64{3, 1}) {
		t.Errorf("after down, parents = %v, %v", parents, err)
	}
	check()

	q := db.New(pool)
	if e := addEvent(t, q, db.CreateEventParams{EventType: "new"}); e.Seq != 5 {
		t.Errorf("next seq = %d, want 5", e.Seq)
	}
}

func TestNanoID(t *testing.T) {
	pool := dbtest.New(t)
	const n = 20000
	rows, err := pool.Query(ctx, "SELECT nanoid() FROM generate_series(1, $1)", n)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	var letters [21]map[byte]int
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		if !nanoid.MatchString(id) || seen[id] {
			t.Fatalf("id %q is invalid or repeated", id)
		}
		seen[id] = true
		for i := range letters {
			if letters[i] == nil {
				letters[i] = map[byte]int{}
			}
			letters[i][id[i]]++
		}
	}
	if rows.Err() != nil || len(seen) != n {
		t.Fatalf("%d ids, %v", len(seen), rows.Err())
	}
	// Every position uses all 64 characters about equally.
	for i, count := range letters {
		for c, times := range count {
			if times < n/64/2 || times > n/64*2 {
				t.Errorf("position %d: %q appears %d times", i, c, times)
			}
		}
		if len(count) != 64 {
			t.Errorf("position %d uses only %d characters", i, len(count))
		}
	}
}

// Open sessions get the new rules, and keep the rest of their prompt.
func TestSpeakByEmittingMigration(t *testing.T) {
	pool := dbtest.New(t)
	conn := stdlib.OpenDBFromPool(pool)
	defer conn.Close()
	migrations, err := goose.NewProvider(goose.DialectPostgres, conn, os.DirFS("migrations"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrations.DownTo(ctx, 3); err != nil {
		t.Fatal(err)
	}
	const oldSystem = `- Handle every new event.
- Your final text of the turn is recorded as an agent.reply event.
- To create an event, or to talk to another agent, use emit. Don't emit just to acknowledge or thank.
- Follow requests.`
	const oldTools = `"context":{"type":"string","description":"what happened or what you need, with everything the reader must know"}`
	for _, closed := range []bool{true, false} {
		_, err := pool.Exec(ctx, `
			INSERT INTO agents (slug, name, prompt, provider_slug, model) VALUES ('nexin', 'Nexin', '', 'fake', 'm')
			ON CONFLICT DO NOTHING`)
		if err != nil {
			t.Fatal(err)
		}
		_, err = pool.Exec(ctx, `
			INSERT INTO agent_sessions (agent_slug, system, tools, provider_slug, model, effort, closed_at)
			VALUES ('nexin', $1, $2, 'fake', 'm', '', CASE WHEN $3::boolean THEN now() END)`, oldSystem, oldTools, closed)
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := migrations.Up(ctx); err != nil {
		t.Fatal(err)
	}

	session, err := db.New(pool).OpenSession(ctx, "nexin")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(session.System, "- Handle every new event.\n- Nobody sees the text you write") ||
		!strings.HasSuffix(session.System, "acknowledge or thank.\n- Follow requests.") ||
		strings.Contains(session.System, "agent.reply") {
		t.Errorf("system = %s", session.System)
	}
	if session.Tools == oldTools || !strings.Contains(session.Tools, "only the message itself") {
		t.Errorf("tools = %s", session.Tools)
	}
	var closed string
	err = pool.QueryRow(ctx, "SELECT system FROM agent_sessions WHERE closed_at IS NOT NULL").Scan(&closed)
	if err != nil || closed != oldSystem {
		t.Errorf("closed session changed: %s, %v", closed, err)
	}
}

// Deliveries move to their table as they were, and the status follows them.
func TestDeliveriesMigration(t *testing.T) {
	pool := dbtest.New(t)
	conn := stdlib.OpenDBFromPool(pool)
	defer conn.Close()
	migrations, err := goose.NewProvider(goose.DialectPostgres, conn, os.DirFS("migrations"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrations.DownTo(ctx, 4); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO agents (slug, name, prompt, provider_slug, model) VALUES
			('ana', 'Ana', '', 'fake', 'm'), ('bia', 'Bia', '', 'fake', 'm');
		INSERT INTO events (id, event_type, agent, targets, deliveries, source) VALUES
			('mixed', 'x', 'bia', '{ana,bia}', '{"ana": {"status": "done"}, "bia": {"status": "pending", "reason": "waits"}}', 'user'),
			('failed', 'x', 'ana', '{ana}', '{"ana": {"status": "new", "attempts": 3, "reason": "down", "retry_at": 4102444800.5}}', 'user'),
			('fresh', 'x', NULL, '{ana}', '{"ana": {"status": "new"}}', 'user'),
			('nobody', 'x', NULL, '{}', '{}', 'user');
		INSERT INTO agent_sessions (agent_slug, system, tools, provider_slug, model, effort) VALUES ('ana', '',
			'... and, if you give one, to that agent. "agent":{"type":"string","description":"slug of the agent to direct it to (optional)"}',
			'fake', 'm', '');`)
	if err != nil {
		t.Fatal(err)
	}

	q := db.New(pool)
	check := func() {
		t.Helper()
		if _, err := migrations.Up(ctx); err != nil {
			t.Fatal(err)
		}
		for id, want := range map[string][2]string{
			"mixed":  {"pending", `{"ana": {"status": "done", "directed": false}, "bia": {"reason": "waits", "status": "pending", "directed": true}}`},
			"failed": {"new", `{"ana": {"reason": "down", "status": "new", "attempts": 3, "directed": true, "retry_at": 4102444800.500000}}`},
			"fresh":  {"new", `{"ana": {"status": "new", "directed": false}}`},
			"nobody": {"done", `{}`},
		} {
			if e := get(t, q, id); e.Status != want[0] || string(e.Deliveries) != want[1] {
				t.Errorf("%s: %s %s, want %v", id, e.Status, e.Deliveries, want)
			}
		}
		if in := inbox(t, q, "ana"); !slices.Equal(in, []string{"fresh"}) { // failed waits for its retry
			t.Errorf("inbox = %v", in)
		}
		session, err := q.OpenSession(ctx, "ana")
		if err != nil || !strings.Contains(session.Tools, `"agents":{"type":"array"`) || strings.Contains(session.Tools, `"agent":`) {
			t.Errorf("tools = %s, %v", session.Tools, err)
		}
	}
	check()
	if _, err := migrations.DownTo(ctx, 4); err != nil {
		t.Fatal(err)
	}
	check()
	if e := deliver(t, q, "mixed", "bia", "done"); e.Status != "done" {
		t.Errorf("after the last delivery: %s", e.Status)
	}
}

// Providers become accounts of a kind. Those connected or used stay, and
// removing one no longer touches the sessions that used it.
func TestProviderInstancesMigration(t *testing.T) {
	pool := dbtest.New(t)
	conn := stdlib.OpenDBFromPool(pool)
	defer conn.Close()
	migrations, err := goose.NewProvider(goose.DialectPostgres, conn, os.DirFS("migrations"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrations.DownTo(ctx, 9); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `
		UPDATE providers SET api_key = 'k' WHERE slug = 'opencode';
		INSERT INTO agents (slug, name, prompt, provider_slug, model) VALUES ('ana', 'Ana', '', 'deepseek', 'm');
		INSERT INTO agent_sessions (agent_slug, system, tools, provider_slug, model, effort, closed_at)
		VALUES ('ana', '', '[]', 'google', 'm', '', now());`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrations.Up(ctx); err != nil {
		t.Fatal(err)
	}
	providers, err := db.New(pool).ListProviders(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range providers {
		got = append(got, p.Slug+":"+p.Kind)
	}
	slices.Sort(got)
	if want := []string{"deepseek:deepseek", "fake:fake", "google:google", "opencode:opencode"}; !slices.Equal(got, want) {
		t.Errorf("providers = %v, want %v", got, want)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM providers WHERE slug = 'google'"); err != nil {
		t.Errorf("removing a provider of an old session: %v", err)
	}
	if _, err := migrations.DownTo(ctx, 9); err != nil {
		t.Fatal(err)
	}
}

// A cron that went to an agent creates events of its own type, and the agent
// is subscribed to them; going back, it goes to that agent again.
func TestCronEventTypesMigration(t *testing.T) {
	pool := dbtest.New(t)
	conn := stdlib.OpenDBFromPool(pool)
	defer conn.Close()
	migrations, err := goose.NewProvider(goose.DialectPostgres, conn, os.DirFS("migrations"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrations.DownTo(ctx, 12); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO agents (slug, name, prompt, provider_slug, model) VALUES ('ana', 'Ana', '', 'fake', 'm');
		INSERT INTO subscriptions (agent_slug, event_type) VALUES ('ana', 'cron.daily');
		INSERT INTO crons (slug, name, expression, agent_slug) VALUES ('daily', 'D', '0 9 * * *', 'ana'), ('weekly', 'W', '0 9 * * 1', 'ana');`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrations.Up(ctx); err != nil {
		t.Fatal(err)
	}
	q := db.New(pool)
	crons, err := q.ListCrons(ctx)
	if err != nil || len(crons) != 2 || crons[0].EventType != "cron.daily" || crons[1].EventType != "cron.weekly" {
		t.Fatalf("crons = %+v, %v", crons, err)
	}
	var subscribed []string
	if err := pool.QueryRow(ctx, "SELECT array_agg(event_type ORDER BY event_type) FROM subscriptions WHERE agent_slug = 'ana'").Scan(&subscribed); err != nil ||
		!slices.Equal(subscribed, []string{"cron.daily", "cron.weekly"}) {
		t.Errorf("subscribed to %v, %v", subscribed, err)
	}

	if _, err := migrations.DownTo(ctx, 12); err != nil {
		t.Fatal(err)
	}
	var agents []string
	if err := pool.QueryRow(ctx, "SELECT array_agg(agent_slug ORDER BY slug) FROM crons").Scan(&agents); err != nil ||
		!slices.Equal(agents, []string{"ana", "ana"}) {
		t.Errorf("after going back, crons go to %v, %v", agents, err)
	}
	if _, err := migrations.Up(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestSentinelScriptsMigration(t *testing.T) {
	pool := dbtest.New(t)
	conn := stdlib.OpenDBFromPool(pool)
	defer conn.Close()
	migrations, err := goose.NewProvider(goose.DialectPostgres, conn, os.DirFS("migrations"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrations.DownTo(ctx, 14); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO sentinels (slug, name, description, enabled) VALUES ('opencode-modelos', 'Modelos do OpenCode Go', 'Avisa.', true)`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrations.Up(ctx); err != nil {
		t.Fatal(err)
	}
	q := db.New(pool)
	sentinels, err := q.ListSentinels(ctx)
	if err != nil || len(sentinels) != 1 || !sentinels[0].Enabled || !strings.Contains(sentinels[0].Code, "https://opencode.ai/inference/go/v1/models") ||
		sentinels[0].Fires != "change" || !slices.Equal(sentinels[0].EventTypes, []string{"cron.opencode-modelos"}) {
		t.Fatalf("sentinels = %+v, %v", sentinels, err)
	}
	if sentinels[0].EventType != "sentinel.opencode-modelos" {
		t.Errorf("event type %q", sentinels[0].EventType)
	}
	c, err := q.GetCron(ctx, "opencode-modelos")
	if err != nil || !c.Enabled || c.Expression != "0 * * * *" || c.EventType != "cron.opencode-modelos" {
		t.Errorf("cron = %+v, %v", c, err)
	}
	id, err := q.CreateEvent(ctx, db.CreateEventParams{EventType: "cron.opencode-modelos", Source: "cron:opencode-modelos"})
	if err != nil {
		t.Fatal(err)
	}
	if e, err := q.GetEvent(ctx, id); err != nil || e.Status != "new" || !strings.Contains(string(e.Deliveries), "sentinel:opencode-modelos") {
		t.Errorf("event = %+v, %v", e, err)
	}

	if _, err := migrations.DownTo(ctx, 14); err != nil {
		t.Fatal(err)
	}
	var crons int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM crons").Scan(&crons); err != nil || crons != 0 {
		t.Errorf("after going back, %d crons, %v", crons, err)
	}
	if _, err := migrations.Up(ctx); err != nil {
		t.Fatal(err)
	}
}

// Each way the agents were set up becomes an engine, named after its model,
// and each agent is on the one that is as it was; going back, each agent has
// its provider and model again.
func TestEnginesMigration(t *testing.T) {
	pool := dbtest.New(t)
	conn := stdlib.OpenDBFromPool(pool)
	defer conn.Close()
	migrations, err := goose.NewProvider(goose.DialectPostgres, conn, os.DirFS("migrations"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrations.DownTo(ctx, 46); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO providers (slug, kind, name, api_key) VALUES ('go', 'opencode', 'Go', 'k'), ('deep', 'deepseek', 'Deep', 'k');
		INSERT INTO agents (slug, name, prompt, provider_slug, model, effort, summary_at) VALUES
			('ana', 'Ana', '', 'go', 'Big Model/5.5', 'high', 0),
			('bia', 'Bia', '', 'go', 'Big Model/5.5', 'high', 0),
			('caio', 'Caio', '', 'go', 'Big Model/5.5', '', 0),
			('duda', 'Duda', '', 'deep', 'Big Model/5.5', 'high', 0),
			('edu', 'Edu', '', 'go', 'Big Model/5.5', 'high', 300000),
			('fe', 'Fe', '', 'fake', '!!!', '', 0);`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrations.Up(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `
		SELECT a.slug || ' on ' || e.slug || ' (' || e.name || '): ' || e.kind || ' ' || e.provider_slug || ' ' || e.model || ' ' || e.effort || ' ' || e.summary_at
		FROM agents a JOIN engines e ON e.slug = a.engine_slug ORDER BY a.slug`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"ana on big-model-5-5-high-2 (Big Model/5.5 · high (go)): nexus go Big Model/5.5 high 0",
		"bia on big-model-5-5-high-2 (Big Model/5.5 · high (go)): nexus go Big Model/5.5 high 0",
		"caio on big-model-5-5 (Big Model/5.5): nexus go Big Model/5.5  0",
		"duda on big-model-5-5-high (Big Model/5.5 · high): nexus deep Big Model/5.5 high 0",
		"edu on big-model-5-5-high-3 (Big Model/5.5 · high (go)): nexus go Big Model/5.5 high 300000",
		"fe on motor (!!!): nexus fake !!!  0",
	}
	if !slices.Equal(got, want) {
		t.Errorf("agents and their engines:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	var engines int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM engines").Scan(&engines); err != nil || engines != 5 {
		t.Errorf("%d engines, %v; want 5", engines, err)
	}

	if _, err := migrations.DownTo(ctx, 46); err != nil {
		t.Fatal(err)
	}
	rows, err = pool.Query(ctx, "SELECT slug || ' ' || provider_slug || ' ' || model || ' ' || effort || ' ' || summary_at FROM agents ORDER BY slug")
	if err != nil {
		t.Fatal(err)
	}
	back, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"ana go Big Model/5.5 high 0", "bia go Big Model/5.5 high 0", "caio go Big Model/5.5  0", "duda deep Big Model/5.5 high 0", "edu go Big Model/5.5 high 300000", "fe fake !!!  0"}; !slices.Equal(back, want) {
		t.Errorf("back: %q", back)
	}
	if _, err := migrations.Up(ctx); err != nil {
		t.Fatal(err)
	}
}

// The one Evolution Go server becomes the first integration, with every
// number on it, and its sends keep their server; going back, the first
// server is the one again, and only its numbers stay.
func TestIntegrationsMigration(t *testing.T) {
	pool := dbtest.New(t)
	conn := stdlib.OpenDBFromPool(pool)
	defer conn.Close()
	migrations, err := goose.NewProvider(goose.DialectPostgres, conn, os.DirFS("migrations"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrations.DownTo(ctx, 63); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO evolution_server (url, api_key) VALUES ('https://evo.example.com', 'global');
		INSERT INTO whatsapps (slug, name, instance_id, token, kinds) VALUES ('zap', 'Zap', 'i1', 't1', '{mensagem}'), ('loja', 'Loja', 'i2', 't2', '{mensagem}');`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrations.Up(ctx); err != nil {
		t.Fatal(err)
	}
	var got string
	err = pool.QueryRow(ctx, `
		SELECT string_agg(w.slug || ' on ' || i.slug || ' ' || i.kind || ' ' || i.name || ' ' || i.url || ' ' || i.api_key, ', ' ORDER BY w.slug)
		FROM whatsapps w JOIN integrations i ON i.slug = w.integration`).Scan(&got)
	if want := "loja on evolution evolution Evolution Go https://evo.example.com global, zap on evolution evolution Evolution Go https://evo.example.com global"; err != nil || got != want {
		t.Errorf("numbers = %q, %v; want %q", got, err, want)
	}
	// Another server, with the same instance as another number.
	_, err = pool.Exec(ctx, `
		INSERT INTO integrations (slug, kind, name, url, api_key) VALUES ('outra', 'evolution', 'Outra', 'https://outra.example.com', 'k2');
		INSERT INTO whatsapps (slug, name, integration, instance_id, token, kinds) VALUES ('dois', 'Dois', 'outra', 'i1', 't3', '{mensagem}');`)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := migrations.DownTo(ctx, 63); err != nil {
		t.Fatal(err)
	}
	err = pool.QueryRow(ctx, `SELECT (SELECT url || ' ' || api_key FROM evolution_server) || ': ' || string_agg(slug, ', ' ORDER BY slug) FROM whatsapps`).Scan(&got)
	if want := "https://evo.example.com global: loja, zap"; err != nil || got != want {
		t.Errorf("back = %q, %v; want %q", got, err, want)
	}
}

// An agent without an engine and an engine without a provider are allowed;
// going back, each gets the first there is.
func TestUnpluggedMigration(t *testing.T) {
	pool := dbtest.New(t)
	conn := stdlib.OpenDBFromPool(pool)
	defer conn.Close()
	migrations, err := goose.NewProvider(goose.DialectPostgres, conn, os.DirFS("migrations"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO engines (slug, kind, name, provider_slug, model) VALUES ('loose', 'nexus', 'Loose', NULL, 'm');
		INSERT INTO agents (slug, name, prompt, engine_slug) VALUES ('ana', 'Ana', '', NULL), ('bia', 'Bia', '', 'loose');`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrations.DownTo(ctx, 65); err != nil {
		t.Fatal(err)
	}
	var got string
	err = pool.QueryRow(ctx, `SELECT string_agg(a.slug || ' ' || a.engine_slug || ' ' || e.provider_slug, ', ' ORDER BY a.slug)
		FROM agents a JOIN engines e ON e.slug = a.engine_slug WHERE a.slug IN ('ana', 'bia')`).Scan(&got)
	if err != nil || !strings.Contains(got, "ana ") || !strings.Contains(got, "bia loose ") {
		t.Errorf("back = %q, %v", got, err)
	}
	if _, err := migrations.Up(ctx); err != nil {
		t.Fatal(err)
	}
}

// The old Portuguese event types become English wherever something points
// at them, whole or inside a text; other types and words stay.
func TestEnglishTypesMigration(t *testing.T) {
	pool := dbtest.New(t)
	conn := stdlib.OpenDBFromPool(pool)
	defer conn.Close()
	migrations, err := goose.NewProvider(goose.DialectPostgres, conn, os.DirFS("migrations"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrations.DownTo(ctx, 72); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO agents (slug, name, prompt, rules) VALUES ('ana', 'Ana',
			'Responda com whatsapp.zap.enviar. Se vier whatsapp.zap.nao-enviada, tente de novo; a mensagem chega como whatsapp.<slug>.mensagem.',
			'Ouça browser.<slug>.vigia.<vigia>, task.ana.nova e ssh.box.resultado; a conversa.enviar fica.');
		INSERT INTO subscriptions (agent_slug, event_type) VALUES ('ana', 'whatsapp.zap.mensagem'), ('ana', 'whatsapp.zap.message'),
			('ana', 'whatsapp.zap.conexao'), ('ana', 'browser.web.vigia.*'), ('ana', 'ana.checagem'), ('ana', 'whatsapp.zap.*');
		INSERT INTO crons (slug, name, description, expression, event_type) VALUES
			('fechamento', 'Fechamento', 'Mande o resumo por whatsapp.zap.enviar.', '0 22 * * *', 'ana.fechamento');
		INSERT INTO integrations (slug, kind, name, url, api_key) VALUES ('evo', 'evolution', 'Evo', 'https://evo.example.com', 'k');
		INSERT INTO whatsapps (slug, name, integration, instance_id, token, kinds) VALUES ('zap', 'Zap', 'evo', 'i1', 't1', '{mensagem,enviada,conexao,conversa}');`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrations.Up(ctx); err != nil {
		t.Fatal(err)
	}
	var prompt, rules, subs, description, cronType, kinds string
	err = pool.QueryRow(ctx, `SELECT prompt, rules,
		(SELECT string_agg(event_type, ' ' ORDER BY event_type) FROM subscriptions WHERE agent_slug = 'ana'),
		(SELECT description || ' ' FROM crons WHERE slug = 'fechamento'), (SELECT event_type FROM crons WHERE slug = 'fechamento'),
		(SELECT array_to_string(kinds, ' ') FROM whatsapps WHERE slug = 'zap')
		FROM agents WHERE slug = 'ana'`).Scan(&prompt, &rules, &subs, &description, &cronType, &kinds)
	if err != nil {
		t.Fatal(err)
	}
	if want := "Responda com whatsapp.zap.send. Se vier whatsapp.zap.send_failed, tente de novo; a mensagem chega como whatsapp.<slug>.message."; prompt != want {
		t.Errorf("prompt = %q, want %q", prompt, want)
	}
	if want := "Ouça browser.<slug>.watch.<vigia>, task.ana.new e ssh.box.result; a conversa.enviar fica."; rules != want {
		t.Errorf("rules = %q, want %q", rules, want)
	}
	if want := "ana.checagem browser.web.watch.* whatsapp.zap.* whatsapp.zap.connection whatsapp.zap.message"; subs != want {
		t.Errorf("subscriptions = %q, want %q", subs, want)
	}
	if description != "Mande o resumo por whatsapp.zap.send. " || cronType != "ana.fechamento" {
		t.Errorf("cron = %q %q", description, cronType)
	}
	if kinds != "message sent connection archive" {
		t.Errorf("kinds = %q", kinds)
	}
}

// The page goes from the events that gave a browser's tab back, and nothing
// else does, in them or in the others.
func TestReturnedPagesMigration(t *testing.T) {
	pool := dbtest.New(t)
	conn := stdlib.OpenDBFromPool(pool)
	defer conn.Close()
	migrations, err := goose.NewProvider(goose.DialectPostgres, conn, os.DirFS("migrations"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrations.DownTo(ctx, 89); err != nil {
		t.Fatal(err)
	}
	const rest = `{"tab": 2, "note": "the \"page\" is open", "what": "Ana is done", "browser": "loja", "the_owner": {"typed": 1}}`
	cases := []struct{ kind, before, after string }{
		{"browser.loja.returned", `{"browser":"loja","note":"the \"page\" is open","page":"Name\n[1] field \"123\"","tab":2,"the_owner":{"typed":1},"what":"Ana is done"}`, rest},
		{"browser.loja.returned", `{"browser":"loja","page":"a \u0000 and \\u0000 123"}`, `{"browser": "loja"}`},
		{"browser.loja.returned", `{"browser":"loja","note":"the \"page\" is open"}`, `{"browser":"loja","note":"the \"page\" is open"}`},
		{"browser.loja.returned", `{"browser":"loja","tab":3}`, `{"browser":"loja","tab":3}`},
		{"browser.loja.returned", `not JSON "page"`, `not JSON "page"`},
		{"browser.loja.returned", `"page"`, `"page"`},
		{"browser.loja.declined", `{"page":"123"}`, `{"page":"123"}`},
		{"chat", `{"page":"123"}`, `{"page":"123"}`},
	}
	for _, c := range cases {
		if _, err := pool.Exec(ctx, "INSERT INTO events (event_type, context, source, status) VALUES ($1, $2, 'user', 'done')", c.kind, c.before); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := migrations.Up(ctx); err != nil {
		t.Fatal(err)
	}
	rows, _ := pool.Query(ctx, "SELECT context FROM events ORDER BY seq")
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(got) != len(cases) {
		t.Fatalf("%d events, %v", len(got), err)
	}
	for i, c := range cases {
		if got[i] != c.after {
			t.Errorf("%s %s\n got %s\nwant %s", c.kind, c.before, got[i], c.after)
		}
	}
}
