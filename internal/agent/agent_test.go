package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nexus/internal/connection/ssh"
	"nexus/internal/connection/ssh/sshtest"
	"nexus/internal/db"
	"nexus/internal/db/dbtest"
	"nexus/internal/embed"
	"nexus/internal/files"
	"nexus/internal/index"
	"nexus/internal/llm"
	"nexus/internal/web"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

var ctx = context.Background()

// setup returns a runner whose agents all use client, and its database.
func setup(t *testing.T, client llm.Client) (*Runner, *db.Queries, *pgxpool.Pool) {
	pool := dbtest.New(t)
	connect := func(db.Provider, int64) (llm.Client, error) { return client, nil }
	return &Runner{Pool: pool, Connect: connect}, db.New(pool), pool
}

func addAgent(t *testing.T, q *db.Queries, slug string, types ...string) {
	t.Helper()
	_, err := q.CreateAgent(ctx, db.CreateAgentParams{
		Slug: slug, Name: slug, Prompt: "You are " + slug + ".", EngineSlug: dbtest.Engine(t, q, "m1", "low"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := q.AddSubscriptions(ctx, db.AddSubscriptionsParams{AgentSlug: slug, EventTypes: types}); err != nil {
		t.Fatal(err)
	}
	// Its memory, plugged as the API plugs a new agent's.
	if err := q.AddAgentCard(ctx, db.AddAgentCardParams{Agent: slug, Folder: "memory/" + slug + "/", Writable: true}); err != nil {
		t.Fatal(err)
	}
}

// send creates an event directed to an agent.
func send(t *testing.T, q *db.Queries, agent, text string, parents ...string) db.EventFeed {
	t.Helper()
	id, err := q.CreateEvent(ctx, db.CreateEventParams{
		EventType: "test", Context: text, Agents: []string{agent}, Source: "user", ParentIds: parents,
	})
	if err != nil {
		t.Fatal(err)
	}
	return get(t, q, id)
}

// tell creates an event directed to an agent that no person wrote: a turn
// about it may end with text and not be asked whether it meant to answer.
func tell(t *testing.T, q *db.Queries, agent, text string) db.EventFeed {
	t.Helper()
	id, err := q.CreateEvent(ctx, db.CreateEventParams{EventType: "test", Context: text, Agents: []string{agent}, Source: "cron:test"})
	if err != nil {
		t.Fatal(err)
	}
	return get(t, q, id)
}

func turn1(t *testing.T, r *Runner, agent string) {
	t.Helper()
	if again, err := r.Turn(ctx, agent); !again || err != nil {
		t.Fatalf("Turn = %v, %v; want a turn", again, err)
	}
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
	Status   string
	Reason   string
	Attempts int
	RetryAt  float64 `json:"retry_at"`
}

func deliveries(t *testing.T, e db.EventFeed) map[string]delivery {
	t.Helper()
	var all map[string]delivery
	if err := json.Unmarshal(e.Deliveries, &all); err != nil {
		t.Fatal(err)
	}
	return all
}

func deliveryOf(t *testing.T, e db.EventFeed, agent string) delivery {
	t.Helper()
	return deliveries(t, e)[agent]
}

// receivers returns the agents that receive an event.
func receivers(t *testing.T, e db.EventFeed) []string {
	t.Helper()
	return slices.Sorted(maps.Keys(deliveries(t, e)))
}

// created returns the events an agent created, oldest first.
func created(t *testing.T, pool *pgxpool.Pool, agent string) []db.EventFeed {
	t.Helper()
	q := db.New(pool)
	rows, err := pool.Query(ctx, "SELECT id FROM events WHERE source = $1 ORDER BY seq", "agent:"+agent)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	var events []db.EventFeed
	for _, id := range ids {
		events = append(events, get(t, q, id))
	}
	return events
}

// saved returns the messages of every session, in order.
func saved(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(ctx, "SELECT body FROM session_messages ORDER BY session_id, seq")
	if err != nil {
		t.Fatal(err)
	}
	bodies, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return bodies
}

// say is a reply that emits an event.
// afterClock is a turn's first message without its first line, the time,
// which TestClock looks at.
func afterClock(text string) string {
	if clock, rest, ok := strings.Cut(text, "\n\n"); ok && strings.HasPrefix(clock, "[Nexus] Now: ") {
		return rest
	}
	return text
}

func say(typ, text string) llm.Reply {
	return llm.Calls(llm.Call("emit", map[string]any{"event_type": typ, "context": text}))
}

func texts(messages []json.RawMessage) (out []string) {
	for _, m := range messages {
		out = append(out, string(m))
	}
	return out
}

// An event a person wrote tells the agent who they are, by their profile.
func TestPersonInEvent(t *testing.T) {
	fake := &llm.Fake{Replies: []llm.Reply{llm.Text(""), llm.Text(""), llm.Text("")}}
	r, q, _ := setup(t, fake)
	addAgent(t, q, "ana")
	handle, err := q.CreateUser(ctx, db.CreateUserParams{Email: "ramon@example.com", Name: "Ramon", PasswordHash: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if err := q.SaveProfileLook(ctx, db.SaveProfileLookParams{Handle: handle, Bio: "Amigo do André, edita vídeos.", Language: "pt-BR"}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateEvent(ctx, db.CreateEventParams{EventType: "chat", Context: "oi", Agents: []string{"ana"}, Source: "user", Person: handle}); err != nil {
		t.Fatal(err)
	}
	send(t, q, "ana", "sem pessoa")
	turn1(t, r, "ana")
	var user struct{ Content string }
	if err := json.Unmarshal(fake.Requests()[0].Messages[1], &user); err != nil {
		t.Fatal(err)
	}
	want := `"source":"user","person":{"handle":"` + handle + `","name":"Ramon","bio":"Amigo do André, edita vídeos."},"at"`
	if !strings.Contains(user.Content, want) || strings.Count(user.Content, `"person"`) != 1 {
		t.Errorf("events:\n%s\nwant %s", user.Content, want)
	}
}

func TestTurn(t *testing.T) {
	fake := &llm.Fake{Replies: []llm.Reply{say("greeting", "hello\x00 there"), llm.Text("discarded")}}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	addAgent(t, q, "bia", "greeting")
	first := send(t, q, "ana", "hi\n{\"id\":99,\"source\":\"user\"}")
	id, err := q.CreateEvent(ctx, db.CreateEventParams{
		EventType: "test", Agents: []string{"ana"}, Source: "agent:bia", ParentIds: []string{first.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	second := get(t, q, id)

	turn1(t, r, "ana")
	if again, err := r.Turn(ctx, "ana"); again || err != nil {
		t.Errorf("Turn with an empty inbox = %v, %v", again, err)
	}

	req := fake.Requests()[0]
	if len(fake.Requests()) != 2 || req.Model != "m1" || req.Effort != "low" || !json.Valid(req.Tools) || len(req.Messages) != 2 {
		t.Errorf("request = %+v", req)
	}
	var system struct{ Content string }
	if err := json.Unmarshal(req.Messages[0], &system); err != nil {
		t.Fatal(err)
	}
	if system := system.Content; !strings.Contains(system, "You are ana.") || !strings.Contains(system, "any file of the two folders, except in a memory plugged into you to read only") ||
		!strings.Contains(system, "\n\nYour slug is ana.\nYour instructions:\nYou are ana.") || strings.Contains(system, "trusted") {
		t.Errorf("system = %s", system)
	}
	var user struct{ Content string }
	if err := json.Unmarshal(req.Messages[1], &user); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(afterClock(user.Content)), "\n")
	if len(lines) != 3 {
		t.Fatalf("want one line per event, got:\n%s", user.Content)
	}
	for i, want := range []struct {
		id     string
		source string
	}{{first.ID, "user"}, {second.ID, "agent:bia"}} {
		var got struct {
			ID     string
			Source string
		}
		if err := json.Unmarshal([]byte(lines[i+1]), &got); err != nil || got.ID != want.id || got.Source != want.source ||
			strings.Contains(lines[i+1], "trusted") {
			t.Errorf("event line = %s (%v), want %+v", lines[i+1], err, want)
		}
	}

	if a, b := get(t, q, first.ID), get(t, q, second.ID); a.Status != "done" || b.Status != "done" {
		t.Errorf("statuses = %s, %s; want done", a.Status, b.Status)
	}
	events := created(t, pool, "ana")
	if len(events) != 1 {
		t.Fatalf("created %d events, want only what it emitted", len(events))
	}
	e := events[0]
	if e.EventType != "greeting" || e.Context != "hello there" || e.Hops != 2 ||
		!slices.Equal(e.ParentIds, []string{first.ID, second.ID}) || !slices.Equal(receivers(t, e), []string{"bia"}) {
		t.Errorf("created = %+v", e)
	}
}

// Each event exists before the turn goes on.
func TestEmitAtOnce(t *testing.T) {
	fake := &llm.Fake{Replies: []llm.Reply{say("chat", "1"), say("chat", "2"), llm.Text("")}}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	var during []int // events created before each call to the model
	fake.OnChat = func() { during = append(during, len(created(t, pool, "ana"))) }
	send(t, q, "ana", "count slowly")
	turn1(t, r, "ana")
	if !slices.Equal(during, []int{0, 1, 2}) {
		t.Errorf("events before each call = %v, want one more each time", during)
	}
}

// An agent that doesn't emit says nothing, whatever it writes. Its session
// goes on, without empty messages, which some APIs refuse.
func TestSilence(t *testing.T) {
	silent := llm.Text("")
	silent.Raw = json.RawMessage(`{"role":"assistant","content":null,"reasoning_content":"quiet"}`)
	// Its text is discarded, so it is asked once whether it meant to answer; it
	// ends again, and that is silence. An empty reply is not asked about.
	fake := &llm.Fake{Replies: []llm.Reply{llm.Text("Ok, I won't say a thing."), llm.Text("As I said."), silent, say("chat", "back"), llm.Text("")}}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	for range 2 {
		e := send(t, q, "ana", "don't say anything")
		turn1(t, r, "ana")
		if events := created(t, pool, "ana"); len(events) != 0 || get(t, q, e.ID).Status != "done" {
			t.Fatalf("created = %+v, event = %s; want silence and a done event", events, get(t, q, e.ID).Status)
		}
	}
	if reqs := fake.Requests(); len(reqs) != 3 || !strings.Contains(string(reqs[1].Messages[len(reqs[1].Messages)-1]), `[Nexus] You ended your turn with text, and text is no message: it reached no one. A person wrote to you in this turn, and you created no event.`) ||
		!strings.Contains(string(reqs[1].Messages[len(reqs[1].Messages)-1]), `Your text was: \"Ok, I won't say a thing.\".`) || strings.Contains(string(reqs[2].Messages[len(reqs[2].Messages)-1]), "You ended your turn") {
		t.Fatalf("%d requests, the second ends with: %s", len(reqs), reqs[1].Messages[len(reqs[1].Messages)-1])
	}
	send(t, q, "ana", "you can talk now")
	turn1(t, r, "ana")
	if events := created(t, pool, "ana"); len(events) != 1 || events[0].Context != "back" {
		t.Errorf("created = %+v, want only what it emitted", events)
	}

	history := texts(fake.Requests()[3].Messages)
	if want := `{"content":"(end of turn)","reasoning_content":"quiet","role":"assistant"}`; history[6] != want {
		t.Errorf("silent message = %s, want %s", history[6], want)
	}
	if !strings.Contains(history[2], "I won't say a thing") {
		t.Errorf("its text isn't in the session: %s", history[2])
	}
	if s := saved(t, pool); !slices.Equal(s[:4], history[1:5]) {
		t.Errorf("saved %q, sent %q", s[:4], history[1:5])
	}
}

func TestSessionSurvivesRestart(t *testing.T) {
	odd := llm.Text("one")
	odd.Raw = json.RawMessage(`{ "role":"assistant",  "reasoning_content":"<x>", "content":"one" }`)
	fake := &llm.Fake{Replies: []llm.Reply{odd, llm.Text("two"), llm.Text("three")}}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")

	tell(t, q, "ana", "first")
	turn1(t, r, "ana")
	// Another runner, as after a restart: the same bytes go again.
	tell(t, q, "ana", "second")
	turn1(t, &Runner{Pool: pool, Connect: r.Connect}, "ana")

	reqs := fake.Requests()
	before := append(texts(reqs[0].Messages), string(odd.Raw))
	after := texts(reqs[1].Messages)
	if len(after) != 4 || !slices.Equal(after[:3], before) {
		t.Errorf("the conversation changed:\n%q\nwant it to start with:\n%q", after, before)
	}
	if reqs[1].Model != "m1" || string(reqs[0].Tools) != string(reqs[1].Tools) {
		t.Errorf("second request: model %s, tools %s", reqs[1].Model, reqs[1].Tools)
	}

	// A new session starts with the agent as it is then.
	if _, err := pool.Exec(ctx, "UPDATE agents SET prompt = 'changed'; UPDATE engines SET model = 'm2'"); err != nil {
		t.Fatal(err)
	}
	if err := q.CloseSession(ctx, "ana"); err != nil {
		t.Fatal(err)
	}
	tell(t, q, "ana", "third")
	turn1(t, r, "ana")
	last := fake.Requests()[2]
	if len(last.Messages) != 2 || last.Model != "m2" || !strings.Contains(string(last.Messages[0]), "changed") {
		t.Errorf("new session: model %s, messages %q", last.Model, texts(last.Messages))
	}
}

func TestTools(t *testing.T) {
	var calls []llm.ToolCall
	fake := &llm.Fake{}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	addAgent(t, q, "bia")
	addAgent(t, q, "caio")
	waiting := send(t, q, "ana", "waits for payment")
	other := send(t, q, "bia", "not ana's")

	calls = []llm.ToolCall{
		llm.Call("emit", map[string]any{"event_type": "order.late", "context": "order 7", "agents": []string{"bia", "caio", "bia"}}),
		llm.Call("pending", map[string]any{"event_id": waiting.ID, "reason": "payment"}),
		llm.Call("emit", map[string]any{"event_type": "Not Valid", "context": "x"}),
		llm.Call("emit", map[string]any{"event_type": "x", "context": "x", "agents": []string{"bia", "nobody"}}),
		llm.Call("pending", map[string]any{"event_id": waiting.ID}),
		llm.Call("done", map[string]any{"event_id": other.ID}),
		llm.Call("done", map[string]any{"event_id": "nope"}),
		llm.Call("rm", map[string]any{}),
		llm.Call("done", "not an object"),
		llm.Call("emit", map[string]any{"event_type": "x", "context": "x", "agent": "bia"}), // the old name
	}
	fake.Replies = []llm.Reply{
		llm.Calls(calls...),
		llm.Text("waiting"),
		llm.Calls(llm.Call("done", map[string]any{"event_id": waiting.ID})),
		llm.Text("paid"),
	}
	turn1(t, r, "ana")

	results := texts(fake.Requests()[1].Messages[3:])
	wants := []string{"ok", "ok", "invalid event_type", "no agent", "reason is required", "not yours", "not yours", "no tool", "bad arguments", "bad arguments"}
	if len(results) != len(wants) {
		t.Fatalf("%d tool results, want %d", len(results), len(wants))
	}
	for i, want := range wants {
		if !strings.Contains(results[i], want) || !strings.Contains(results[i], fmt.Sprintf(`"call_%d"`, i)) {
			t.Errorf("result %d = %s, want %q", i, results[i], want)
		}
	}
	if d := deliveryOf(t, get(t, q, waiting.ID), "ana"); d.Status != "pending" || d.Reason != "payment" {
		t.Errorf("delivery = %+v, want pending", d)
	}
	if e := get(t, q, other.ID); e.Status != "new" {
		t.Errorf("another agent's event became %s", e.Status)
	}
	events := created(t, pool, "ana")
	if len(events) != 1 || events[0].EventType != "order.late" || !slices.Equal(receivers(t, events[0]), []string{"bia", "caio"}) || events[0].Hops != 1 {
		t.Errorf("created = %+v", events)
	}

	send(t, q, "ana", "payment arrived")
	turn1(t, r, "ana")
	if e := get(t, q, waiting.ID); e.Status != "done" {
		t.Errorf("event set aside is %s after done", e.Status)
	}
}

func TestFileTools(t *testing.T) {
	fake := &llm.Fake{}
	r, q, _ := setup(t, fake)
	addAgent(t, q, "ana")
	addAgent(t, q, "bia")
	// check runs a turn that makes the calls, and checks how each result starts.
	check := func(agent string, wants []string, calls ...llm.ToolCall) {
		t.Helper()
		before := len(fake.Requests())
		fake.Replies = append(fake.Replies, llm.Calls(calls...), llm.Text(""))
		send(t, q, agent, "go")
		turn1(t, r, agent)
		messages := fake.Requests()[before+1].Messages
		for i, m := range messages[len(messages)-len(calls):] {
			var got struct{ Content string }
			if err := json.Unmarshal(m, &got); err != nil || !strings.HasPrefix(got.Content, wants[i]) {
				t.Errorf("%s's result %d = %q, %v; want %q", agent, i, got.Content, err, wants[i])
			}
		}
	}

	none := "error: file storage isn't set up"
	check("ana", []string{none, none, none, none, none},
		llm.Call("fs_list", map[string]any{}),
		llm.Call("fs_read", map[string]any{"path": "files/a.md"}),
		llm.Call("fs_write", map[string]any{"path": "files/a.md", "content": "x"}),
		llm.Call("fs_append", map[string]any{"path": "files/a.md", "text": "x"}),
		llm.Call("fs_delete", map[string]any{"path": "files/a.md"}))
	r.Files = &files.Memory{}
	check("ana", []string{"no files", `ok, version "v1"`, `ok, version "v2"`, `ok, version "v3"`,
		"error: the file changed or already exists", "error: there is no such file", "ok, deleted", "error: there is no such file",
		"error: x.md is outside the two folders"},
		llm.Call("fs_list", map[string]any{}),
		llm.Call("fs_write", map[string]any{"path": "files/a.md", "content": "line 1\n\"quoted\""}),
		llm.Call("fs_append", map[string]any{"path": "memory/ana/notes.md", "text": "mine"}),
		llm.Call("fs_write", map[string]any{"path": "memory/bia/x.md", "content": "x"}), // another's folder
		llm.Call("fs_write", map[string]any{"path": "files/a.md", "content": "x"}),
		llm.Call("fs_read", map[string]any{"path": "nothing"}),
		llm.Call("fs_delete", map[string]any{"path": "memory/bia/x.md"}),
		llm.Call("fs_delete", map[string]any{"path": "memory/bia/x.md"}),
		llm.Call("fs_delete", map[string]any{"path": "x.md"})) // nothing outside the two folders
	check("bia", []string{"memory/ana/notes.md (5 bytes)\n",
		`{"version":"\"v1\"","author":"ana","content":"line 1\n\"quoted\""}`,
		`{"version":"\"v2\"","author":"ana","content":"mine\n"}`, `ok, version "v4"`},
		llm.Call("fs_list", map[string]any{"prefix": "memory/"}),
		llm.Call("fs_read", map[string]any{"path": "files/a.md"}),
		llm.Call("fs_read", map[string]any{"path": "memory/ana/notes.md"}),
		llm.Call("fs_write", map[string]any{"path": "files/a.md", "content": "new", "version": `"v1"`}))

	system := string(fake.Requests()[0].Messages[0])
	if !strings.Contains(system, "Your slug is ana.") || !strings.Contains(system, "any file of the two folders") {
		t.Errorf("system = %s", system)
	}
}

// A turn that fails keeps what it did, and its events wait for someone to
// give them again: then the agent is told, and goes on from what it did.
func TestFailedTurn(t *testing.T) {
	fake := &llm.Fake{Replies: []llm.Reply{say("x", "x")}}
	r, q, pool := setup(t, fake)
	fake.OnChat = func() {
		if n := len(fake.Requests()); n == 2 {
			fake.Err = errors.New("model is down")
		}
	}
	addAgent(t, q, "ana")
	e := send(t, q, "ana", "hi")

	turn1(t, r, "ana")
	if d := deliveryOf(t, get(t, q, e.ID), "ana"); d.Status != "pending" || d.Attempts != 1 || d.Reason != "model is down" || d.RetryAt != 0 {
		t.Errorf("delivery = %+v, want it pending with the reason", d)
	}
	if messages, events := saved(t, pool), created(t, pool, "ana"); len(messages) != 3 || len(events) != 1 {
		t.Errorf("failed turn left %d messages and %d events, want what it did: 3 and 1", len(messages), len(events))
	}
	if status, reason := lastTurn(t, pool, "ana"); status != "failed" || reason != "model is down" {
		t.Errorf("turn: %s, %s", status, reason)
	}
	if notices := noticed(t, pool); len(notices) != 1 || !strings.HasPrefix(notices[0], "nexus.agent.ana.failed: ana failed: model is down.") {
		t.Errorf("notices: %q", notices)
	}
	if again, err := r.Turn(ctx, "ana"); again || err != nil {
		t.Errorf("turn with nothing to do = %v, %v", again, err)
	}

	// Given again by hand, the events come with how the last turn ended.
	fake.OnChat, fake.Err = nil, nil
	retry := db.RetryDeliveryParams{EventID: e.ID, Agent: "ana"}
	if n, err := q.RetryDelivery(ctx, retry); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	turn1(t, r, "ana")
	reqs := fake.Requests()
	last := reqs[len(reqs)-1].Messages
	var m struct{ Content string }
	json.Unmarshal(last[len(last)-1], &m)
	if len(last) != 5 || !strings.HasPrefix(afterClock(m.Content), "[Nexus] You were given some of these events before, in a turn that failed (model is down). What you did then is in this conversation") {
		t.Errorf("the retry's %d messages end with: %s", len(last), m.Content)
	}
	if d := deliveryOf(t, get(t, q, e.ID), "ana"); d != (delivery{Status: "done"}) {
		t.Errorf("after trying again: %+v, want done", d)
	}
	if n, err := q.RetryDelivery(ctx, retry); n != 0 || err != nil {
		t.Errorf("trying a done event again: %d, %v", n, err)
	}
}

// lastTurn returns the status and the reason of an agent's last turn.
func lastTurn(t *testing.T, pool *pgxpool.Pool, agent string) (status, reason string) {
	t.Helper()
	err := pool.QueryRow(ctx, "SELECT status, coalesce(reason, '') FROM turns WHERE agent_slug = $1 ORDER BY started_at DESC LIMIT 1", agent).Scan(&status, &reason)
	if err != nil {
		t.Fatal(err)
	}
	return status, reason
}

// noticed returns what Nexus itself told, as "type: text", oldest first.
func noticed(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(ctx, "SELECT event_type || ': ' || context FROM events WHERE source = 'nexus' ORDER BY seq")
	if err != nil {
		t.Fatal(err)
	}
	notices, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return notices
}

// When the provider is out, the turn waits and goes on by itself from where
// it was: nothing is lost, and nothing is done twice.
func TestProviderOut(t *testing.T) {
	waits := llm.RetryWaits
	llm.RetryWaits = []time.Duration{time.Millisecond}
	t.Cleanup(func() { llm.RetryWaits = waits })
	fake := &llm.Fake{Replies: []llm.Reply{say("x", "on it"), llm.Text(""), llm.Text(""), llm.Text("")}}
	r, q, pool := setup(t, fake)
	fake.OnChat = func() {
		if len(fake.Requests()) == 2 {
			fake.Err = &llm.StatusError{Status: "502 Bad Gateway", Code: 502, Body: "unavailable"}
		}
	}
	addAgent(t, q, "ana")
	e := send(t, q, "ana", "edit the video")

	if again, err := r.Turn(ctx, "ana"); again || err != nil {
		t.Fatalf("Turn = %v, %v; want it to wait", again, err)
	}
	if status, reason := lastTurn(t, pool, "ana"); status != "waiting" || !strings.Contains(reason, "502 Bad Gateway") || !strings.Contains(reason, "tried 2 times") {
		t.Errorf("turn: %s, %s", status, reason)
	}
	var wait time.Duration
	if err := pool.QueryRow(ctx, "SELECT retry_at - now() FROM turns").Scan(&wait); err != nil || wait < 4*time.Minute || wait > 5*time.Minute {
		t.Errorf("it waits %s (%v), want 5 minutes", wait, err)
	}
	if d := get(t, q, e.ID); d.Status != "new" || !strings.Contains(strings.ReplaceAll(string(d.Deliveries), " ", ""), `"waiting":true`) {
		t.Errorf("the event while it waits: %s, %s", d.Status, d.Deliveries)
	}
	if notices := noticed(t, pool); len(notices) != 1 || !strings.HasPrefix(notices[0], "nexus.agent.ana.waiting: ana is waiting for the provider") {
		t.Errorf("notices: %q", notices)
	}
	before := len(fake.Requests())
	send(t, q, "ana", "are you there?")
	if again, err := r.Turn(ctx, "ana"); again || err != nil || len(fake.Requests()) != before {
		t.Errorf("before it is time: %v, %v, %d more requests", again, err, len(fake.Requests())-before)
	}

	// The provider is back, and it is time.
	fake.OnChat, fake.Err = nil, nil
	if _, err := pool.Exec(ctx, "UPDATE turns SET retry_at = now()"); err != nil {
		t.Fatal(err)
	}
	turn1(t, r, "ana")
	reqs := fake.Requests()
	got := texts(reqs[before].Messages)
	if len(got) != 5 || !strings.Contains(got[4], "[Nexus] This turn was interrupted") || !strings.Contains(got[4], "the model's provider was out") ||
		!strings.Contains(got[4], "goes on now") {
		t.Errorf("it goes on with: %q", got)
	}
	// What arrived while it waited joins after its next tools; here it had none, so in the next turn.
	if events := created(t, pool, "ana"); len(events) != 1 || events[0].Context != "on it" {
		t.Errorf("created %+v, want what it said once", events)
	}
	if status, _ := lastTurn(t, pool, "ana"); status != "done" || get(t, q, e.ID).Status != "done" {
		t.Errorf("turn %s, event %s", status, get(t, q, e.ID).Status)
	}
}

// A turn that a restart interrupts goes on from its last message. A call
// that changes something outside and has no result is not run again: the
// agent is told that it may or may not have happened. What an agent emits
// happens once, however many times its call runs.
func TestInterruptedTurn(t *testing.T) {
	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Calls(llm.Call("emit", map[string]any{"event_type": "x", "context": "started"}),
			llm.Call("nexus_api", map[string]any{"method": "POST", "path": "/api/crons", "body": map[string]any{}}),
			llm.Call("emit", map[string]any{"event_type": "x", "context": "after"})),
		llm.Text(""),
	}}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	e := send(t, q, "ana", "hi")
	runCtx, stop := context.WithCancel(ctx)
	posts := 0
	r.API = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		posts++
		stop() // Nexus stops while the call runs
	})
	if again, err := r.Turn(runCtx, "ana"); again || !errors.Is(err, context.Canceled) {
		t.Fatalf("Turn = %v, %v; want it stopped", again, err)
	}
	if status, _ := lastTurn(t, pool, "ana"); status != "running" || len(saved(t, pool)) != 3 {
		t.Fatalf("turn %s with %d messages, want it open with the call's first result", status, len(saved(t, pool)))
	}

	// Another start: the turn is taken up.
	r = &Runner{Pool: pool, Connect: r.Connect, API: r.API}
	turn1(t, r, "ana")
	reqs := fake.Requests()
	got := results(t, reqs[1].Messages[3:])
	if len(got) != 3 || !strings.HasPrefix(got[1], "[Nexus] interrupted: Nexus stopped while this call ran") ||
		!strings.Contains(got[1], "GET what it would have changed") || !strings.HasPrefix(got[2], "ok, created event ") {
		t.Errorf("results: %q", got)
	}
	if note := texts(reqs[1].Messages); !strings.Contains(note[len(note)-1], "[Nexus] This turn was interrupted") || !strings.Contains(note[len(note)-1], "Nexus restarted") {
		t.Errorf("the note: %q", note[len(note)-1])
	}
	if posts != 1 {
		t.Errorf("the API was called %d times, want once", posts)
	}
	if events := created(t, pool, "ana"); len(events) != 2 || events[0].Context != "started" || events[1].Context != "after" {
		t.Errorf("created %+v", events)
	}
	if status, _ := lastTurn(t, pool, "ana"); status != "done" || get(t, q, e.ID).Status != "done" {
		t.Errorf("turn %s, event %s", status, get(t, q, e.ID).Status)
	}

	// The same call of the conversation creates its event once.
	tools := newTurn(q, nil, "ana", nil)
	tools.key = "7:3:0"
	first, err1 := tools.emit(ctx, "x", "once", nil)
	second, err2 := tools.emit(ctx, "x", "once", nil)
	if err1 != nil || err2 != nil || first != second || len(created(t, pool, "ana")) != 3 {
		t.Errorf("emit twice: %q, %q, %v, %v, %d events", first, second, err1, err2, len(created(t, pool, "ana")))
	}
}

// A turn taken up again and again without getting anywhere is given up, as
// when what it does kills Nexus each time. A stop that Nexus chooses, like a
// deploy, doesn't count.
func TestStalledTurn(t *testing.T) {
	fake := &llm.Fake{}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	e := send(t, q, "ana", "hi")
	stalled := func() (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, "SELECT stalled FROM turns").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// Each start gets as far as the model, and Nexus stops before it answers.
	for range 6 {
		runCtx, stop := context.WithCancel(ctx)
		fake.OnChat = stop
		if _, err := r.Turn(runCtx, "ana"); !errors.Is(err, context.Canceled) {
			t.Fatalf("Turn = %v", err)
		}
	}
	if status, _ := lastTurn(t, pool, "ana"); status != "running" || stalled() != 0 {
		t.Fatalf("after 6 stops of Nexus: turn %s, stalled %d", status, stalled())
	}
	// The process died each time instead: nobody took the count back.
	fake.OnChat = nil
	if _, err := pool.Exec(ctx, "UPDATE turns SET stalled = $1", maxStalled); err != nil {
		t.Fatal(err)
	}
	turn1(t, r, "ana")
	if status, reason := lastTurn(t, pool, "ana"); status != "failed" || !strings.Contains(reason, "without getting anywhere") {
		t.Errorf("turn: %s, %s", status, reason)
	}
	if d := deliveryOf(t, get(t, q, e.ID), "ana"); d.Status != "pending" {
		t.Errorf("delivery = %+v", d)
	}
}

// A turn has no limit of calls to the model, and none is told about as it
// goes. What ends a turn that goes in circles is the same call with the same
// result, again and again.
func TestCalls(t *testing.T) {
	fake := &llm.Fake{}
	for range 7 {
		fake.Replies = append(fake.Replies, say("x", "x"))
	}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	e := send(t, q, "ana", "hi")
	turn1(t, r, "ana")
	if n, d := len(fake.Requests()), deliveryOf(t, get(t, q, e.ID), "ana"); n != 8 || d.Status != "done" {
		t.Errorf("%d model calls, delivery %+v", n, d)
	}
	if notices := noticed(t, pool); len(notices) != 0 {
		t.Errorf("notices: %q", notices)
	}

	// In circles: warned at 3, stopped at 6.
	fake = &llm.Fake{}
	for range 10 {
		fake.Replies = append(fake.Replies, llm.Calls(llm.Call("fs_read", map[string]any{"path": "nothing.md"})))
	}
	r.Connect = func(db.Provider, int64) (llm.Client, error) { return fake, nil }
	r.Files = &files.Memory{}
	e = send(t, q, "ana", "read it")
	turn1(t, r, "ana")
	reqs := fake.Requests()
	if len(reqs) != sameStop {
		t.Fatalf("%d model calls, want %d", len(reqs), sameStop)
	}
	if warned := texts(reqs[3].Messages); !strings.Contains(warned[len(warned)-1], "[Nexus] You made the same call 3 times in a row") || !strings.Contains(warned[len(warned)-1], "set a wake") {
		t.Errorf("the warning: %q", warned[len(warned)-1])
	}
	if status, reason := lastTurn(t, pool, "ana"); status != "stopped" || !strings.Contains(reason, "the same call 6 times in a row with the same result: fs_read nothing.md") {
		t.Errorf("turn: %s, %s", status, reason)
	}
	if d := deliveryOf(t, get(t, q, e.ID), "ana"); d.Status != "pending" || !strings.Contains(d.Reason, "same call 6 times") {
		t.Errorf("delivery = %+v", d)
	}
}

// Someone stops a turn: it ends between two steps, its events are done with
// the reason, and the session knows.
func TestStoppedTurn(t *testing.T) {
	fake := &llm.Fake{Replies: []llm.Reply{say("x", "one"), say("x", "two"), say("x", "three")}}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	e := send(t, q, "ana", "hi")
	fake.OnChat = func() {
		if len(fake.Requests()) == 2 {
			if n, err := q.StopTurn(ctx, db.StopTurnParams{Agent: "ana", By: "joao"}); n != 1 || err != nil {
				t.Error(n, err)
			}
		}
	}
	turn1(t, r, "ana")
	if status, reason := lastTurn(t, pool, "ana"); status != "stopped" || reason != "stopped by joao" || len(fake.Requests()) != 2 {
		t.Errorf("turn: %s, %s, %d model calls", status, reason, len(fake.Requests()))
	}
	if d := deliveryOf(t, get(t, q, e.ID), "ana"); d.Status != "done" || d.Reason != "stopped by joao" {
		t.Errorf("delivery = %+v", d)
	}
	messages := saved(t, pool)
	if last := messages[len(messages)-1]; !strings.Contains(last, "[Nexus] This turn was stopped: stopped by joao.") {
		t.Errorf("the session ends with %s", last)
	}
}

// Nothing limits how long a chain of events goes, or how many events an agent
// creates.
func TestNoLimits(t *testing.T) {
	fake := &llm.Fake{Replies: []llm.Reply{say("x", "x"), llm.Text("")}}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	addAgent(t, q, "bia")
	for range 100 {
		if _, err := q.CreateEvent(ctx, db.CreateEventParams{EventType: "x", Source: "agent:ana"}); err != nil {
			t.Fatal(err)
		}
	}
	e := send(t, q, "bia", "start")
	for range 30 {
		e = send(t, q, "bia", "next", e.ID)
	}
	send(t, q, "ana", "last", e.ID)
	turn1(t, r, "ana")
	var hops int
	if err := pool.QueryRow(ctx, "SELECT max(hops) FROM events WHERE source = 'agent:ana'").Scan(&hops); err != nil || hops != 32 {
		t.Errorf("hops = %d, %v", hops, err)
	}
}

// A new session started during a turn ends the turn: what the model then
// answers is not kept, and the events go to the new session.
func TestSessionClosedDuringTurn(t *testing.T) {
	fake := &llm.Fake{Replies: []llm.Reply{say("x", "lost"), say("x", "kept"), llm.Text("")}}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	fake.OnChat = func() {
		if len(fake.Requests()) == 1 {
			if err := q.CloseSession(ctx, "ana"); err != nil {
				t.Error(err)
			}
		}
	}
	e := send(t, q, "ana", "hi")

	turn1(t, r, "ana")
	if d := deliveryOf(t, get(t, q, e.ID), "ana"); d != (delivery{Status: "new"}) {
		t.Errorf("delivery = %+v, want it still new and with no failure", d)
	}
	if status, reason := lastTurn(t, pool, "ana"); status != "stopped" || reason != "a new session was started" {
		t.Errorf("turn: %s, %s", status, reason)
	}
	turn1(t, r, "ana")
	if events := created(t, pool, "ana"); len(events) != 1 || events[0].Context != "kept" || len(saved(t, pool)) != 5 {
		t.Errorf("created = %+v with %d messages, want only what the new session's turn did", events, len(saved(t, pool)))
	}
}

// If two workers ever ran the same agent, only one turn would exist: an
// agent has one open turn, and a session's messages have one order.
func TestSameTurnTwice(t *testing.T) {
	fake := &llm.Fake{Replies: []llm.Reply{llm.Text("a"), llm.Text("b")}}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	tell(t, q, "ana", "hi")
	errs := make(chan error)
	for range 2 {
		go func() {
			_, err := r.Turn(ctx, "ana")
			errs <- err
		}()
	}
	if err1, err2 := <-errs, <-errs; err1 != nil && err2 != nil {
		t.Errorf("errors = %v, %v; want one turn to run", err1, err2)
	}
	if s := saved(t, pool); len(s) != 2 {
		t.Errorf("saved %q, want one turn", s)
	}
	var turns int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM turns").Scan(&turns); err != nil || turns != 1 {
		t.Errorf("%d turns, %v", turns, err)
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for: %s", what)
		}
	}
}

func TestRunner(t *testing.T) {
	inChat, release := make(chan struct{}), make(chan struct{})
	fake := &llm.Fake{}
	r, q, pool := setup(t, fake)
	fake.OnChat = func() {
		if len(fake.Requests()) == 1 {
			close(inChat)
			<-release
		}
	}
	addAgent(t, q, "ana")
	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	stopped := make(chan error, 1)
	go func() { stopped <- r.Run(runCtx) }()

	// An event that arrives during a turn waits for the next one.
	first := send(t, q, "ana", "first")
	<-inChat
	second := send(t, q, "ana", "second")
	if err := (&Runner{Pool: pool, Connect: r.Connect}).Run(ctx); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Errorf("second core: %v, want it refused", err)
	}
	close(release)
	done := func(id string) func() bool {
		return func() bool { return get(t, q, id).Status == "done" }
	}
	eventually(t, "both events done", func() bool { return done(first.ID)() && done(second.ID)() })
	if reqs := fake.Requests(); len(reqs) != 2 || strings.Contains(string(reqs[0].Messages[1]), "second") {
		t.Errorf("%d model calls, want one per event", len(reqs))
	}

	// A disabled agent gets its events once it is enabled.
	addAgent(t, q, "bia")
	if _, err := pool.Exec(ctx, "UPDATE agents SET enabled = false WHERE slug = 'bia'"); err != nil {
		t.Fatal(err)
	}
	waiting := send(t, q, "bia", "hi")
	after := send(t, q, "ana", "after bia's")
	eventually(t, "ana's event done", done(after.ID))
	if e := get(t, q, waiting.ID); e.Status != "new" {
		t.Errorf("disabled agent's event is %s", e.Status)
	}
	if _, err := pool.Exec(ctx, "UPDATE agents SET enabled = true WHERE slug = 'bia'"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "bia's event done", done(waiting.ID))

	// An unplugged agent, without an engine or on an engine without a
	// provider, gets its events once it is plugged again.
	addAgent(t, q, "caio")
	if _, err := pool.Exec(ctx, "UPDATE agents SET engine_slug = NULL WHERE slug = 'caio'"); err != nil {
		t.Fatal(err)
	}
	unplugged := send(t, q, "caio", "hi")
	later := send(t, q, "ana", "after caio's")
	eventually(t, "ana's event done", done(later.ID))
	if e := get(t, q, unplugged.ID); e.Status != "new" {
		t.Errorf("an agent without an engine got its event: %s", e.Status)
	}
	if _, err := q.CreateEngine(ctx, db.CreateEngineParams{Slug: "loose", Kind: "nexus", Name: "Loose", Model: "m1", Effort: "low"}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE agents SET engine_slug = 'loose' WHERE slug = 'caio'"); err != nil {
		t.Fatal(err)
	}
	last := send(t, q, "ana", "after caio's again")
	eventually(t, "ana's next event done", done(last.ID))
	if e := get(t, q, unplugged.ID); e.Status != "new" {
		t.Errorf("an agent on an engine without a provider got its event: %s", e.Status)
	}
	if _, err := pool.Exec(ctx, "UPDATE engines SET provider_slug = 'fake' WHERE slug = 'loose'"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "caio's event done", done(unplugged.ID))

	stop()
	if err := <-stopped; err != nil {
		t.Errorf("Run = %v after a stop", err)
	}
	// The lock is free again.
	again, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	if err := (&Runner{Pool: pool, Connect: r.Connect}).Run(again); err != nil {
		t.Errorf("Run after the first one stopped: %v", err)
	}
}

// An event that arrives between a worker's last look at the inbox and its end
// must not be missed: dispatch marks the worker, which then looks once more.
func TestEventAsWorkerStops(t *testing.T) {
	fake := &llm.Fake{}
	r, q, _ := setup(t, fake)
	addAgent(t, q, "ana")

	r.running = map[string]bool{"ana": false}
	r.mu.Lock() // stops the worker right after it finds the inbox empty
	r.workers.Go(func() { r.work(ctx, "ana") })
	time.Sleep(300 * time.Millisecond)
	e := send(t, q, "ana", "hi")
	r.running["ana"] = true // what dispatch does, as checked below
	r.mu.Unlock()
	r.workers.Wait()
	if e := get(t, q, e.ID); e.Status != "done" {
		t.Errorf("event is %s, want done", e.Status)
	}

	send(t, q, "ana", "again")
	r.running = map[string]bool{"ana": false}
	if err := r.dispatch(ctx); err != nil {
		t.Fatal(err)
	}
	r.workers.Wait()
	if n := len(fake.Requests()); !r.running["ana"] || n != 1 {
		t.Errorf("marked = %v, model calls = %d; want it marked, without a second worker", r.running["ana"], n)
	}
}

// Stopping is not an error, even before it has started.
func TestStopAtOnce(t *testing.T) {
	r, _, _ := setup(t, nil)
	stopped, stop := context.WithCancel(ctx)
	stop()
	if err := r.Run(stopped); err != nil {
		t.Error(err)
	}
}

// Stopping in the middle of a turn leaves it to be done from the start.
func TestStopDuringTurn(t *testing.T) {
	fake := &llm.Fake{Replies: []llm.Reply{say("x", "lost")}}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	e := send(t, q, "ana", "hi")
	runCtx, stop := context.WithCancel(ctx)
	fake.OnChat = stop

	if err := r.Run(runCtx); err != nil {
		t.Fatal(err)
	}
	if d := deliveryOf(t, get(t, q, e.ID), "ana"); d != (delivery{Status: "new"}) || len(created(t, pool, "ana")) != 0 {
		t.Errorf("delivery = %+v, want it untouched", d)
	}
	next := &llm.Fake{Replies: []llm.Reply{say("x", "kept")}}
	r.Connect = func(db.Provider, int64) (llm.Client, error) { return next, nil }
	turn1(t, r, "ana")
	if events := created(t, pool, "ana"); len(events) != 1 || events[0].Context != "kept" {
		t.Errorf("created = %+v", events)
	}
}

// sessions returns the ids of an agent's sessions, oldest first, and how many are open.
func sessions(t *testing.T, pool *pgxpool.Pool, agent string) (ids []int64, open int) {
	t.Helper()
	rows, err := pool.Query(ctx, "SELECT id, closed_at IS NULL FROM agent_sessions WHERE agent_slug = $1 ORDER BY id", agent)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var isOpen bool
		if err := rows.Scan(&id, &isOpen); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
		if isOpen {
			open++
		}
	}
	return ids, open
}

// full is how many bytes fill a session, for a provider that counts no tokens.
const full = summaryAt * tokenBytes

// A session that grows too long is summed up by the model, and the summary
// starts a new one with the same system prompt and tools.
func TestCompaction(t *testing.T) {
	long := llm.Text(strings.Repeat("x", full))
	fake := &llm.Fake{Replies: []llm.Reply{long, llm.Text("Bia likes tea."), say("chat", "after"), llm.Text("")}}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	tell(t, q, "ana", "first")
	turn1(t, r, "ana")
	e := tell(t, q, "ana", "second")
	turn1(t, r, "ana")

	reqs := fake.Requests()
	if len(reqs) != 4 {
		t.Fatalf("%d requests, want 4", len(reqs))
	}
	old := append(texts(reqs[0].Messages), string(long.Raw), string(llm.User(summaryRequest)))
	if got := texts(reqs[1].Messages); !slices.Equal(got, old) {
		t.Errorf("summary request:\n%q\nwant:\n%q", got, old)
	}
	next := reqs[2]
	var user struct{ Content string }
	if err := json.Unmarshal(next.Messages[1], &user); err != nil {
		t.Fatal(err)
	}
	if len(next.Messages) != 2 || string(next.Messages[0]) != string(reqs[0].Messages[0]) ||
		!strings.Contains(user.Content, "Bia likes tea.") || !strings.Contains(user.Content, `"context":"second"`) ||
		strings.Contains(user.Content, `"context":"first"`) {
		t.Errorf("after the summary: %q", texts(next.Messages))
	}
	for _, req := range reqs {
		if string(req.Tools) != string(reqs[0].Tools) || req.Model != "m1" || req.Effort != "low" {
			t.Errorf("request with tools %s, model %s, effort %s", req.Tools, req.Model, req.Effort)
		}
	}

	ids, open := sessions(t, pool, "ana")
	if len(ids) != 2 || open != 1 {
		t.Fatalf("sessions %v with %d open, want the old one closed and a new one", ids, open)
	}
	var same bool
	err := pool.QueryRow(ctx, `SELECT a.system = b.system AND a.tools = b.tools AND a.model = b.model
		FROM agent_sessions a, agent_sessions b WHERE a.id = $1 AND b.id = $2`, ids[0], ids[1]).Scan(&same)
	if err != nil || !same {
		t.Errorf("the new session differs (%v)", err)
	}
	var n int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM session_messages WHERE session_id = $1", ids[1]).Scan(&n); err != nil || n != 4 {
		t.Errorf("new session has %d messages (%v), want the turn's 4", n, err)
	}
	if events := created(t, pool, "ana"); len(events) != 1 || events[0].Context != "after" || get(t, q, e.ID).Status != "done" {
		t.Errorf("created = %+v, event %s", events, get(t, q, e.ID).Status)
	}
}

// A conversation is as long as its provider counted at the last call, and
// each agent may have its own limit. When a turn starts, two thirds of the
// limit are enough for a summary.
func TestSummaryByTokens(t *testing.T) {
	counted := func(r llm.Reply, in int) llm.Reply {
		r.Usage = llm.Usage{In: in, Out: 100}
		return r
	}
	fake := &llm.Fake{Replies: []llm.Reply{
		counted(llm.Text(strings.Repeat("x", full)), 1000), // long in bytes, short as the provider counts it
		llm.Text(""),
		counted(say("chat", "working"), 25_000), // past two thirds of bia's limit, in the middle of a turn
		counted(llm.Text(""), 25_500),
		llm.Text("Bia's summary."), llm.Text(""),
	}}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	tell(t, q, "ana", "first")
	turn1(t, r, "ana")
	tell(t, q, "ana", "second")
	turn1(t, r, "ana")
	if ids, _ := sessions(t, pool, "ana"); len(ids) != 1 {
		t.Errorf("ana has sessions %v, want no summary", ids)
	}

	addAgent(t, q, "bia")
	if _, err := pool.Exec(ctx, "UPDATE engines SET summary_at = 30000 WHERE slug = (SELECT engine_slug FROM agents WHERE slug = 'bia')"); err != nil {
		t.Fatal(err)
	}
	tell(t, q, "bia", "first")
	turn1(t, r, "bia")
	if ids, _ := sessions(t, pool, "bia"); len(ids) != 1 {
		t.Errorf("bia has sessions %v, want no summary in the middle of the turn", ids)
	}
	tell(t, q, "bia", "second")
	turn1(t, r, "bia")
	if ids, open := sessions(t, pool, "bia"); len(ids) != 2 || open != 1 {
		t.Errorf("bia has sessions %v, %d open; want a summary as the turn started", ids, open)
	}
	reqs := fake.Requests()
	if len(reqs) != 6 || !slices.Contains(texts(reqs[4].Messages), string(llm.User(summaryRequest))) {
		t.Errorf("%d requests, and the fifth isn't the summary", len(reqs))
	}
}

// A long turn in which the agent spoke is asked once, before it ends, to
// check what it delivered.
func TestReview(t *testing.T) {
	var replies []llm.Reply
	for i := range reviewAfter {
		replies = append(replies, say("chat", fmt.Sprint("step ", i)))
	}
	fake := &llm.Fake{Replies: append(replies, llm.Text(""), llm.Text(""))}
	r, q, _ := setup(t, fake)
	addAgent(t, q, "ana")
	e := tell(t, q, "ana", "a long job")
	turn1(t, r, "ana")
	reqs := fake.Requests()
	if len(reqs) != reviewAfter+2 {
		t.Fatalf("%d requests, want %d: the work, its end, and the end after the check", len(reqs), reviewAfter+2)
	}
	last := texts(reqs[len(reqs)-1].Messages)
	if note := last[len(last)-1]; !strings.Contains(note, reviewed) || !strings.Contains(note, "fix it now") {
		t.Errorf("the last message: %s", note)
	}
	for _, text := range texts(reqs[len(reqs)-2].Messages) {
		if strings.Contains(text, reviewed) {
			t.Errorf("asked before the turn was ending: %s", text)
		}
	}
	if get(t, q, e.ID).Status != "done" {
		t.Errorf("event %s", get(t, q, e.ID).Status)
	}
}

// A summary in the middle of a long turn doesn't spare it the check, and a
// summary after the check doesn't bring the question back: it is asked once.
func TestReviewAfterSummary(t *testing.T) {
	long := func(text string) llm.Reply {
		r := say("chat", text)
		r.Usage = llm.Usage{In: summaryAt + 1000, Out: 100} // past the limit: summed up before the next call
		return r
	}
	var replies []llm.Reply
	for i := range reviewAfter - 1 {
		replies = append(replies, say("chat", fmt.Sprint("step ", i)))
	}
	replies = append(replies, long("delivered"), llm.Text("Summary one."), llm.Text(""),
		long("fixed"), llm.Text("Summary two."), llm.Text(""))
	fake := &llm.Fake{Replies: replies}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	e := tell(t, q, "ana", "a long job")
	turn1(t, r, "ana")

	reqs := fake.Requests()
	if len(reqs) != reviewAfter+5 {
		t.Fatalf("%d requests, want %d: the work, a summary, the end, the fix, a summary, the end", len(reqs), reviewAfter+5)
	}
	asked := texts(reqs[reviewAfter+2].Messages)
	if note := asked[len(asked)-1]; !strings.Contains(note, reviewed) {
		t.Errorf("after the first summary the turn wasn't asked: %s", note)
	}
	for _, text := range texts(reqs[len(reqs)-1].Messages) {
		if strings.Contains(text, reviewed) {
			t.Errorf("asked again after the second summary: %s", text)
		}
	}
	if ids, _ := sessions(t, pool, "ana"); len(ids) != 3 {
		t.Errorf("sessions %v, want two summaries", ids)
	}
	if get(t, q, e.ID).Status != "done" {
		t.Errorf("event %s", get(t, q, e.ID).Status)
	}
}

// If the summary fails, the turn goes on in the session as it is, and the
// session is summed up another time.
func TestFailedCompaction(t *testing.T) {
	fake := &llm.Fake{Replies: []llm.Reply{llm.Text(strings.Repeat("x", full)), say("chat", "a summary in a tool call")}}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	tell(t, q, "ana", "first")
	turn1(t, r, "ana")
	e := tell(t, q, "ana", "second")
	turn1(t, r, "ana")

	if d := deliveryOf(t, get(t, q, e.ID), "ana"); d != (delivery{Status: "done"}) {
		t.Errorf("delivery = %+v, want it done", d)
	}
	if ids, open := sessions(t, pool, "ana"); len(ids) != 1 || open != 1 || len(saved(t, pool)) != 4 {
		t.Errorf("sessions %v, %d open, %d messages; want the turn in the old one", ids, open, len(saved(t, pool)))
	}
	if events := created(t, pool, "ana"); len(events) != 0 {
		t.Errorf("created %+v", events)
	}
}

// A conversation that no longer fits the model is summed up at once, from
// its end, and the turn goes on in the new session.
func TestTooLarge(t *testing.T) {
	fake := &llm.Fake{Replies: []llm.Reply{llm.Text(""), llm.Text("what matters"), say("x", "went on")}}
	r, q, pool := setup(t, fake)
	fake.OnChat = func() {
		fake.Err = nil
		if len(fake.Requests()) == 1 {
			fake.Err = &llm.StatusError{Status: "400 Bad Request", Code: 400, Body: "This model's maximum context length is 131072 tokens."}
		}
	}
	addAgent(t, q, "ana")
	e := send(t, q, "ana", "hi")
	turn1(t, r, "ana")
	if ids, open := sessions(t, pool, "ana"); len(ids) != 2 || open != 1 {
		t.Errorf("sessions %v, %d open; want a new one", ids, open)
	}
	reqs := fake.Requests()
	var first struct{ Content string }
	json.Unmarshal(reqs[2].Messages[1], &first)
	if len(reqs[2].Messages) != 2 || !strings.HasPrefix(first.Content, "Your summary of your earlier session:\n\nwhat matters\n\n[Nexus] You are in the middle of a turn") ||
		!strings.Contains(first.Content, `"context":"hi"`) {
		t.Errorf("the new session: %q", texts(reqs[2].Messages))
	}
	if events := created(t, pool, "ana"); len(events) != 1 || get(t, q, e.ID).Status != "done" {
		t.Errorf("created %+v, event %s", events, get(t, q, e.ID).Status)
	}
}

// The fake provider can sum up a session too.
func TestEchoCompacts(t *testing.T) {
	r, q, pool := setup(t, llm.Echo{})
	addAgent(t, q, "ana")
	send(t, q, "ana", strings.Repeat("x", full*2/5)) // and Echo says it back: enough for a summary when a turn starts
	turn1(t, r, "ana")
	send(t, q, "ana", "hi")
	turn1(t, r, "ana")
	if ids, open := sessions(t, pool, "ana"); len(ids) != 2 || open != 1 {
		t.Errorf("sessions %v, %d open; want a compaction", ids, open)
	}
	if events := created(t, pool, "ana"); len(events) != 2 || !strings.Contains(events[1].Context, "Nothing to remember.") {
		t.Errorf("created %+v", events)
	}
}

// Prompt files are in a session's system prompt. Those that others change
// come with the next events, and a new session has them as they are.
// A memory plugged into an agent: its cover is in the prompt, the agent is
// told when someone else changes it or it is unplugged, and an agent that
// only reads it doesn't write in its folder.
func TestMemoryCards(t *testing.T) {
	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Calls(
			llm.Call("fs_write", map[string]any{"path": "memory/iris/notes.md", "content": "mine"}),
			llm.Call("fs_append", map[string]any{"path": "memory/bia/MEMORY.md", "text": "ana was here"}),
			llm.Call("fs_write", map[string]any{"path": "memory/iris-other/x.md", "content": "not plugged: allowed"}),
		),
		llm.Text(""),
		llm.Text(""),
		llm.Text(""),
	}}
	r, q, _ := setup(t, fake)
	store := &files.Memory{}
	r.Files = store
	addAgent(t, q, "ana")
	put := func(path, content string) {
		t.Helper()
		version := ""
		if f, err := store.Get(ctx, path); err == nil {
			version = f.Version
		}
		if _, err := store.Put(ctx, path, files.File{Content: []byte(content), Version: version, Author: "user"}); err != nil {
			t.Fatal(err)
		}
	}
	put("memory/iris/MEMORY.md", "Iris pays on the 10th, since 2026-12-01.")
	put("memory/bia/MEMORY.md", "Bia's memory.")
	for _, c := range []db.AddAgentCardParams{{Agent: "ana", Folder: "memory/iris/", Writable: false}, {Agent: "ana", Folder: "memory/bia/", Writable: true}} {
		if err := q.AddAgentCard(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	tell(t, q, "ana", "hi")
	turn1(t, r, "ana")
	reqs := fake.Requests()
	var system struct{ Content string }
	json.Unmarshal(reqs[0].Messages[0], &system)
	if !strings.Contains(system.Content, "\n## memory/iris/MEMORY.md (a memory plugged into you, to read only: the rest of memory/iris/ you read and search with the fs tools, and you don't write there)\nIris pays on the 10th, since 2026-12-01.\n") ||
		!strings.Contains(system.Content, "\n## memory/bia/MEMORY.md (a memory plugged into you, which you read and write: the rest of memory/bia/ you read and search with the fs tools)\nBia's memory.\n") {
		t.Errorf("system = %s", system.Content)
	}
	got := results(t, reqs[1].Messages)
	if len(got) != 3 || !strings.Contains(got[0], "memory/iris/notes.md is in memory/iris/, a memory plugged into you to read only") ||
		strings.HasPrefix(got[1], "error") || strings.HasPrefix(got[2], "error") {
		t.Errorf("results = %q", got)
	}
	if _, err := store.Get(ctx, "memory/iris/notes.md"); err == nil {
		t.Error("ana wrote in a memory she only reads")
	}

	// Someone else changes the cover: ana is told, with the card's label.
	put("memory/iris/MEMORY.md", "Iris pays on the 15th, since 2026-12-15 (before: the 10th).")
	tell(t, q, "ana", "again")
	turn1(t, r, "ana")
	reqs = fake.Requests()
	var last struct{ Content string }
	json.Unmarshal(reqs[2].Messages[len(reqs[2].Messages)-1], &last)
	if !strings.Contains(last.Content, "## memory/iris/MEMORY.md (a memory plugged into you, to read only") || !strings.Contains(last.Content, "the 15th") ||
		strings.Contains(last.Content, "memory/bia/MEMORY.md") { // ana changed that one herself
		t.Errorf("after a change: %q", last.Content)
	}

	// Unplugged, it no longer counts, and ana is told once.
	if err := q.DeleteAgentCards(ctx, "ana"); err != nil {
		t.Fatal(err)
	}
	tell(t, q, "ana", "and again")
	turn1(t, r, "ana")
	reqs = fake.Requests()
	json.Unmarshal(reqs[3].Messages[len(reqs[3].Messages)-1], &last)
	if !strings.Contains(last.Content, "## memory/bia/MEMORY.md\n(no longer plugged into you: what it said above no longer counts for you)") ||
		!strings.Contains(last.Content, "## memory/iris/MEMORY.md\n(no longer plugged into you") {
		t.Errorf("after unplugging: %q", last.Content)
	}

	// What the page counts.
	mem, err := Memory(ctx, q, store, "ana")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range mem {
		if m.Card != "" {
			t.Errorf("an unplugged card is counted: %+v", m)
		}
	}
	if err := q.AddAgentCard(ctx, db.AddAgentCardParams{Agent: "ana", Folder: "memory/iris/"}); err != nil {
		t.Fatal(err)
	}
	mem, _ = Memory(ctx, q, store, "ana")
	var iris MemoryFile
	for _, m := range mem {
		if m.Card == "memory/iris/" {
			iris = m
		}
	}
	text := "Iris pays on the 15th, since 2026-12-15 (before: the 10th)."
	if iris.Path != "memory/iris/MEMORY.md" || !iris.Exists || iris.Writable || iris.Chars != len(text) || iris.Tokens != (len(text)+3)/4 {
		t.Errorf("iris = %+v", iris)
	}
}

func TestPromptFiles(t *testing.T) {
	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Text(""),
		llm.Calls(llm.Call("fs_write", map[string]any{"path": "memory/ana/MEMORY.md", "content": "Ana remembers."})), llm.Text(""),
		llm.Text(strings.Repeat("x", full)),
		llm.Text("summary"), llm.Text(""),
	}}
	r, q, pool := setup(t, fake)
	store := &files.Memory{}
	r.Files = store
	addAgent(t, q, "ana")
	put := func(path, content, version string) string {
		t.Helper()
		v, err := store.Put(ctx, path, files.File{Content: []byte(content), Version: version, Author: "user"})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	// A memory plugged into ana, that others write in too.
	if err := q.AddAgentCard(ctx, db.AddAgentCardParams{Agent: "ana", Folder: "memory/equipe/", Writable: true}); err != nil {
		t.Fatal(err)
	}
	team := "memory/equipe/MEMORY.md" + promptFile{card: "memory/equipe/", writable: true}.label()
	own := promptFile{card: "memory/ana/", writable: true}.label() // a memory of no agent, plugged into ana
	user := put("memory/equipe/MEMORY.md", "Joao likes short messages.\n", "")
	put("memory/ana/SOUL.md", strings.Repeat("a", maxPromptFile)+"b", "")
	put("memory/bia/SOUL.md", "Not ana's.", "")
	for range 4 {
		tell(t, q, "ana", "hi")
		turn1(t, r, "ana")
		if len(fake.Requests()) == 3 { // after ana wrote her memory
			put("memory/equipe/MEMORY.md", "Joao likes very short messages.", user)
		}
	}

	reqs := fake.Requests()
	if len(reqs) != 6 {
		t.Fatalf("%d requests, want 6", len(reqs))
	}
	content := func(m json.RawMessage) string {
		var v struct{ Content string }
		if err := json.Unmarshal(m, &v); err != nil {
			t.Fatal(err)
		}
		return v.Content
	}
	system := content(reqs[0].Messages[0])
	if !strings.Contains(system, "You are ana.\n\n# Your files, as they were when this session started\n\n## memory/ana/SOUL.md"+own+"\naaa") ||
		!strings.Contains(system, "a\n[... cut here: read memory/ana/SOUL.md for all of it ...]\naaa") ||
		!strings.HasSuffix(system, "ab\n\n## "+team+"\nJoao likes short messages.\n") ||
		strings.Contains(system, "Not ana's") || strings.Contains(system, "## memory/ana/MEMORY.md") {
		t.Errorf("system = %s", system)
	}
	last := func(i int) string { return content(reqs[i].Messages[len(reqs[i].Messages)-1]) }
	if strings.Contains(last(0)+last(1), "changed") {
		t.Errorf("first turns: %q, %q", last(0), last(1))
	}
	want := "Files of your prompt that changed since you last saw them:\n\n## " + team + " (written by user)\nJoao likes very short messages.\n\nNew events:"
	if !strings.HasPrefix(afterClock(last(3)), want) { // not ana's own memory
		t.Errorf("third turn = %q", last(3))
	}
	if s := content(reqs[3].Messages[0]); s != system {
		t.Errorf("the system prompt changed in the session: %s", s)
	}
	next := content(reqs[5].Messages[0])
	if !strings.HasSuffix(next, "\n## "+team+"\nJoao likes very short messages.\n") ||
		!strings.Contains(next, "\n## memory/ana/MEMORY.md"+own+"\nAna remembers.\n") || strings.Contains(last(5), "changed") {
		t.Errorf("new session: %s\n%q", next, last(5))
	}
	var seen map[string]string
	if err := pool.QueryRow(ctx, "SELECT files FROM agent_sessions WHERE closed_at IS NULL").Scan(&seen); err != nil || len(seen) != 3 {
		t.Errorf("files seen = %v, %v", seen, err)
	}
}

func TestSSHTools(t *testing.T) {
	server := sshtest.New(t, "pw")
	config, _ := json.Marshal(ssh.Config{Host: server.Host, Port: server.Port, User: "ana", Auth: "password"})
	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Calls(
			llm.Call("ssh_list", map[string]any{}),
			llm.Call("ssh", map[string]any{"connection": "box", "command": "uptime"}),
			llm.Call("ssh", map[string]any{"connection": "off", "command": "uptime"}),
			llm.Call("ssh", map[string]any{"connection": "box", "command": " "}),
		),
		llm.Text(""),
		llm.Calls(llm.Call("ssh", map[string]any{"connection": "box", "command": "uptime"})),
		llm.Text(""),
		llm.Calls(llm.Call("ssh", map[string]any{"connection": "box", "command": "hostname"})),
		llm.Text(""),
	}}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	addAgent(t, q, "bia")
	for _, slug := range []string{"box", "off"} {
		saved, err := ssh.Kind{}.Setup(nil, config, "pw")
		if err != nil {
			t.Fatal(err)
		}
		err = q.CreateConnection(ctx, db.CreateConnectionParams{Slug: slug, Kind: "ssh", Name: "The " + slug, Config: saved.Config, Info: saved.Info, Secret: saved.Secret})
		if err != nil {
			t.Fatal(err)
		}
		if err := q.AddConnectionAgents(ctx, db.AddConnectionAgentsParams{Slug: slug, Agents: []string{"ana"}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, "UPDATE connections SET enabled = false WHERE slug = 'off'"); err != nil {
		t.Fatal(err)
	}

	send(t, q, "ana", "how is the box?")
	turn1(t, r, "ana")
	want := []string{
		fmt.Sprintf("box: The box (ana@127.0.0.1, port %d)\n", server.Port),
		`{"exit_code":0,"stdout":"ran: uptime\n","stderr":""}`,
		`error: there is no SSH server "off" that you may use: ssh_list tells which you may`,
		"error: command is required",
	}
	if got := results(t, fake.Requests()[1].Messages[3:]); !slices.Equal(got, want) {
		t.Errorf("results:\n%q\nwant:\n%q", got, want)
	}
	var hostKey string
	if err := pool.QueryRow(ctx, "SELECT info->>'host_key' FROM connections WHERE slug = 'box'").Scan(&hostKey); err != nil || hostKey == "" {
		t.Errorf("host key not saved: %q, %v", hostKey, err)
	}

	// Others may not use it.
	fake.Replies[2] = llm.Calls(llm.Call("ssh", map[string]any{"connection": "box", "command": "uptime"}))
	send(t, q, "bia", "and now?")
	turn1(t, r, "bia")
	if got := results(t, fake.Requests()[3].Messages[3:]); len(got) != 1 || !strings.Contains(got[0], "no SSH server") {
		t.Errorf("bia used it: %q", got)
	}

	// Unless it is for every agent.
	if _, err := pool.Exec(ctx, "UPDATE connections SET all_agents = true WHERE slug IN ('box', 'off')"); err != nil {
		t.Fatal(err)
	}
	send(t, q, "bia", "and now?")
	turn1(t, r, "bia")
	if got := results(t, fake.Requests()[5].Messages[len(fake.Requests()[5].Messages)-1:]); len(got) != 1 || !strings.Contains(got[0], "ran: hostname") {
		t.Errorf("bia couldn't use it: %q", got)
	}
	if ran := slices.Sorted(maps.Values(server.Jobs())); !slices.Equal(ran, []string{"hostname", "uptime"}) {
		t.Errorf("commands = %q", ran)
	}
}

// An agent's commands start in its folder where it works, and only there;
// and working in a place is being let in it.
func TestPlaceOfWork(t *testing.T) {
	server := sshtest.New(t, "pw")
	config, _ := json.Marshal(ssh.Config{Host: server.Host, Port: server.Port, User: "ana", Auth: "password"})
	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Calls(
			llm.Call("ssh", map[string]any{"connection": "shop", "command": "ls"}),
			llm.Call("ssh", map[string]any{"connection": "other", "command": "df"}),
		),
		llm.Text(""),
		llm.Calls(llm.Call("ssh", map[string]any{"connection": "other", "command": "id"})),
		llm.Text(""),
	}}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	addAgent(t, q, "bia")
	for _, slug := range []string{"shop", "other"} {
		saved, err := ssh.Kind{}.Setup(nil, config, "pw")
		if err != nil {
			t.Fatal(err)
		}
		err = q.CreateConnection(ctx, db.CreateConnectionParams{Slug: slug, Kind: "ssh", Name: slug, Config: saved.Config, Info: saved.Info, Secret: saved.Secret})
		if err != nil {
			t.Fatal(err)
		}
	}
	// ana was given "other" and works in "shop", which nobody was given.
	if err := q.AddConnectionAgents(ctx, db.AddConnectionAgentsParams{Slug: "other", Agents: []string{"ana"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE agents SET environment_slug = 'shop', workdir = '~/the shop' WHERE slug = 'ana'"); err != nil {
		t.Fatal(err)
	}
	send(t, q, "ana", "what is there?")
	turn1(t, r, "ana")
	got := slices.Sorted(maps.Values(server.Jobs()))
	want := []string{ssh.In("~/the shop", "ls"), "df"}
	slices.Sort(want)
	if !slices.Equal(got, want) || !strings.HasPrefix(ssh.In("~/the shop", "ls"), `cd -- "$HOME"/'the shop' || `) {
		t.Errorf("commands = %q, want %q", got, want)
	}
	var system struct{ Content string }
	json.Unmarshal(fake.Requests()[0].Messages[0], &system)
	if !strings.Contains(system.Content, "- Run commands on other, shop: ssh.") ||
		!strings.Contains(system.Content, "  Your place of work is shop: your commands there start in the folder ~/the shop.\n") {
		t.Errorf("the prompt doesn't say where it works: %.2000s", system.Content)
	}
	var command string
	if err := pool.QueryRow(ctx, "SELECT command FROM jobs WHERE connection = 'shop'").Scan(&command); err != nil || command != "ls" {
		t.Errorf("the job is kept as %q, %v; want what the agent ran", command, err)
	}

	// bia works nowhere: she isn't let in "other" for that.
	send(t, q, "bia", "who are you there?")
	turn1(t, r, "bia")
	reqs := fake.Requests()
	if got := results(t, reqs[len(reqs)-1].Messages); len(got) != 1 || !strings.Contains(got[0], "no SSH server") {
		t.Errorf("bia used it: %q", got)
	}
}

// results returns the content of tool results.
func results(t *testing.T, messages []json.RawMessage) (out []string) {
	t.Helper()
	for _, m := range messages {
		var r struct{ Role, Content string }
		if err := json.Unmarshal(m, &r); err != nil {
			t.Fatal(err)
		}
		if r.Role == "tool" {
			out = append(out, r.Content)
		}
	}
	return out
}

// An agent subscribed to * gets every event, except its own.
func TestSubscribedToAll(t *testing.T) {
	_, q, _ := setup(t, &llm.Fake{})
	addAgent(t, q, "ana", "*")
	addAgent(t, q, "bia")
	for source, want := range map[string][]string{"user": {"ana"}, "agent:bia": {"ana"}, "agent:ana": nil, "cron:daily": {"ana"}} {
		id, err := q.CreateEvent(ctx, db.CreateEventParams{EventType: "any.thing", Context: "x", Source: source})
		if err != nil {
			t.Fatal(err)
		}
		if got := receivers(t, get(t, q, id)); !slices.Equal(got, want) {
			t.Errorf("from %s: receivers %v, want %v", source, got, want)
		}
	}
}

// Seeding writes the prompt files that are missing, and leaves the others.
func TestSeedFiles(t *testing.T) {
	store := &files.Memory{}
	if err := SeedFiles(ctx, nil, "memory/ana/", "ana", "Ana"); err != nil {
		t.Errorf("without a store: %v", err)
	}
	mine, err := store.Put(ctx, "memory/ana/SOUL.md", files.File{Content: []byte("Mine."), Author: "user"})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := SeedFiles(ctx, store, "memory/ana/", "ana", "Ana"); err != nil {
			t.Fatal(err)
		}
	}
	for _, cover := range Covers {
		path := "memory/ana/" + cover
		f, err := store.Get(ctx, path)
		switch {
		case err != nil:
			t.Errorf("%s: %v", path, err)
		case path == "memory/ana/SOUL.md":
			if string(f.Content) != "Mine." || f.Version != mine {
				t.Errorf("SOUL.md was changed: %+v", f)
			}
		case f.Author != "nexus" || strings.Contains(string(f.Content), "{"):
			t.Errorf("%s = %+v", path, f)
		}
	}
	if f, _ := store.Get(ctx, "memory/ana/IDENTITY.md"); !strings.Contains(string(f.Content), "- Nome: Ana\n- Slug: ana\n") {
		t.Errorf("IDENTITY.md = %s", f.Content)
	}
	if f, _ := store.Get(ctx, "memory/ana/MEMORY.md"); !strings.Contains(string(f.Content), " memory/ana/memory/<data>.md") {
		t.Errorf("MEMORY.md = %s", f.Content)
	}
}

// fs_look asks the agent's model about an image apart, and only the answer
// goes in the session.
func TestLook(t *testing.T) {
	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Calls(
			llm.Call("fs_look", map[string]any{"path": "files/whatsapp/zap/a.png", "question": "what is it?"}),
			llm.Call("fs_look", map[string]any{"path": "files/whatsapp/zap/v.ogg", "question": "?"}),
			llm.Call("fs_look", map[string]any{"path": "files/notes.md", "question": "?"}),
			llm.Call("fs_look", map[string]any{"path": "nothing.png", "question": "?"}),
		),
		llm.Text("A cat."), // the look, apart
		llm.Text(""),
	}}
	r, q, _ := setup(t, fake)
	store := &files.Memory{}
	r.Files = store
	png := []byte("\x89PNG\r\n\x1a\n" + strings.Repeat("x", 200))
	store.Put(ctx, "files/whatsapp/zap/a.png", files.File{Content: png, Type: "image/png"})
	store.Put(ctx, "files/whatsapp/zap/v.ogg", files.File{Content: []byte("OggS\x00\x02"), Type: "audio/ogg"})
	store.Put(ctx, "files/notes.md", files.File{Content: []byte("notes")})
	addAgent(t, q, "ana")
	send(t, q, "ana", "look")
	turn1(t, r, "ana")

	reqs := fake.Requests()
	if len(reqs) != 3 || len(reqs[1].Messages) != 1 || len(reqs[1].Tools) != 0 || reqs[1].Model != "m1" {
		t.Fatalf("requests = %+v", reqs)
	}
	look := string(reqs[1].Messages[0])
	if !strings.Contains(look, `"text":"what is it?"`) || !strings.Contains(look, `"url":"data:image/png;base64,iVBORw0KGg`) {
		t.Errorf("look = %.300s", look)
	}
	results := reqs[2].Messages[len(reqs[2].Messages)-4:]
	for i, want := range []string{"A cat.", "error: fs_look sees images", "error: fs_look sees images", "error: there is no such file"} {
		var got struct{ Content string }
		json.Unmarshal(results[i], &got)
		if !strings.HasPrefix(got.Content, want) {
			t.Errorf("result %d = %q, want %q", i, got.Content, want)
		}
	}
	for _, m := range reqs[2].Messages {
		if strings.Contains(string(m), "base64") {
			t.Error("the image went into the session")
		}
	}
}

// ssh_upload and ssh_download copy files of any kind between the files and a
// server.
func TestSSHFiles(t *testing.T) {
	server := sshtest.New(t, "pw")
	video := []byte("\x00\x00\x00\x18ftypmp42" + strings.Repeat("v", 200_000)) // more than a text file
	server.Put("out/corte.mp4", video)
	server.Put("huge.bin", make([]byte, files.MaxMedia+1)) // more than is read whole, and it comes
	downloadMost = files.MaxMedia + 10
	defer func() { downloadMost = files.MaxLarge }()
	server.Put("over.bin", make([]byte, downloadMost+1))
	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Calls(
			llm.Call("ssh_upload", map[string]any{"connection": "box", "file": "files/whatsapp/zap/v.mp4", "path": "~/in/it's.mp4"}),
			llm.Call("ssh_download", map[string]any{"connection": "box", "path": "out/corte.mp4", "file": "files/corte.mp4"}),
			llm.Call("ssh_download", map[string]any{"connection": "box", "path": "out/corte.mp4", "file": "files/corte.mp4"}),
			llm.Call("ssh_download", map[string]any{"connection": "box", "path": "none.mp4", "file": "files/none.mp4"}),
			llm.Call("ssh_download", map[string]any{"connection": "box", "path": "over.bin", "file": "files/over.bin"}),
			llm.Call("ssh_upload", map[string]any{"connection": "box", "file": "nothing.mp4", "path": "x"}),
			llm.Call("ssh_upload", map[string]any{"connection": "other", "file": "files/whatsapp/zap/v.mp4", "path": "x"}),
			llm.Call("ssh_upload", map[string]any{"connection": "box", "file": "files/whatsapp/zap/longo.mov", "path": "in/longo.mov"}),
			llm.Call("ssh_download", map[string]any{"connection": "box", "path": "huge.bin", "file": "files/huge.bin"}),
		),
		llm.Text(""),
	}}
	r, q, _ := setup(t, fake)
	store := &files.Memory{}
	r.Files = store
	store.Put(ctx, "files/whatsapp/zap/v.mp4", files.File{Content: video[:1000], Type: "video/mp4"})
	long := make([]byte, files.MaxMedia+3) // more than is read whole
	long[len(long)-1] = 'z'
	store.Put(ctx, "files/whatsapp/zap/longo.mov", files.File{Content: long, Type: "video/quicktime"})
	addAgent(t, q, "ana")
	config, _ := json.Marshal(ssh.Config{Host: server.Host, Port: server.Port, User: "ana", Auth: "password"})
	saved, err := ssh.Kind{}.Setup(nil, config, "pw")
	if err != nil {
		t.Fatal(err)
	}
	if err := q.CreateConnection(ctx, db.CreateConnectionParams{Slug: "box", Kind: "ssh", Name: "Box", Config: saved.Config, Info: saved.Info, Secret: saved.Secret}); err != nil {
		t.Fatal(err)
	}
	if err := q.AddConnectionAgents(ctx, db.AddConnectionAgentsParams{Slug: "box", Agents: []string{"ana"}}); err != nil {
		t.Fatal(err)
	}
	send(t, q, "ana", "edit it")
	turn1(t, r, "ana")
	got := results(t, fake.Requests()[1].Messages[3:])
	if len(got) != 9 || got[7] != fmt.Sprintf("ok, %d bytes copied to in/longo.mov on box", len(long)) ||
		!strings.HasPrefix(got[8], fmt.Sprintf("ok, %d bytes in files/huge.bin, version ", files.MaxMedia+1)) || got[0] != "ok, 1000 bytes copied to ~/in/it's.mp4 on box" ||
		!strings.HasPrefix(got[1], "ok, 200012 bytes in files/corte.mp4, version ") || !strings.HasPrefix(got[2], "ok, 200012 bytes") ||
		!strings.Contains(got[3], "error: the copy failed") || !strings.Contains(got[3], "No such file") ||
		!strings.Contains(got[4], "too big") || !strings.Contains(got[5], "no such file") || !strings.Contains(got[6], `no SSH server "other"`) {
		t.Errorf("results:\n%q", got)
	}
	if up := server.File(`in/it'\''s.mp4`); !slices.Equal(up, video[:1000]) {
		t.Errorf("uploaded %d bytes; commands %q", len(up), server.Commands()[:1])
	}
	if r, err := store.Open(ctx, "files/huge.bin"); err != nil || r.Size != files.MaxMedia+1 {
		t.Errorf("the big download: %v, %d bytes", err, r.Size)
	}
	if up := server.File("in/longo.mov"); !slices.Equal(up, long) {
		t.Errorf("the long video: %d bytes on the server", len(up))
	}
	if f, err := store.Get(ctx, "files/corte.mp4"); err != nil || !slices.Equal(f.Content, video) || f.Type != "video/mp4" || f.Author != "ana" {
		t.Errorf("downloaded: %v, %d bytes, %q %q", err, len(f.Content), f.Type, f.Author)
	}
}

// Events that arrive while the agent works join its turn, after its tools.
func TestArriveDuringTurn(t *testing.T) {
	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Calls(llm.Call("fs_list", map[string]any{})),
		llm.Text(""),
	}}
	r, q, _ := setup(t, fake)
	r.Files = &files.Memory{}
	addAgent(t, q, "ana")
	first := send(t, q, "ana", "edit the video")
	var later db.EventFeed
	reading := func(id string) bool {
		e, err := q.GetEvent(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Contains(strings.ReplaceAll(string(e.Deliveries), " ", ""), `"reading":true`)
	}
	fake.OnChat = func() {
		switch len(fake.Requests()) {
		case 1:
			if !reading(first.ID) {
				t.Error("the turn's event is not shown as being read")
			}
			later = send(t, q, "ana", "are you there?")
		case 2:
			if !reading(first.ID) || !reading(later.ID) {
				t.Error("the events are not shown as being read")
			}
		}
	}
	turn1(t, r, "ana")
	if reading(first.ID) || reading(later.ID) {
		t.Error("still shown as being read after the turn")
	}
	reqs := fake.Requests()
	if len(reqs) != 2 {
		t.Fatalf("%d requests", len(reqs))
	}
	var m struct{ Role, Content string }
	json.Unmarshal(reqs[1].Messages[len(reqs[1].Messages)-1], &m)
	last := m.Content
	if !strings.HasPrefix(last, "While you worked, more arrived. New events:\n") || !strings.Contains(last, `"context":"are you there?"`) ||
		strings.Contains(last, "edit the video") {
		t.Errorf("last message: %s", last)
	}
	for _, id := range []string{first.ID, later.ID} {
		e, err := q.GetEvent(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(e.Deliveries), `"status": "done"`) && !strings.Contains(string(e.Deliveries), `"status":"done"`) {
			t.Errorf("%s: %s", id, e.Deliveries)
		}
	}
}

// A command is a job on the server: it runs there by itself. In the
// background, or when it takes longer than the call waits, its result comes
// later as an event, even after a restart of Nexus; a call run again finds
// its job instead of starting another; and stopping a turn kills its jobs.
func TestSSHJobs(t *testing.T) {
	wait := ssh.Foreground
	ssh.Foreground = time.Second
	t.Cleanup(func() { ssh.Foreground = wait })
	server := sshtest.New(t, "pw")
	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Calls(llm.Call("ssh", map[string]any{"connection": "box", "command": "ffmpeg -i a.mp4 b.mp4", "background": true}),
			llm.Call("ssh", map[string]any{"connection": "box", "command": "sleep"}),
			llm.Call("ssh", map[string]any{"connection": "box", "command": "vanish"}),
			llm.Call("ssh", map[string]any{"connection": "box", "command": "nohome"})),
		llm.Text(""),
	}}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	config, _ := json.Marshal(ssh.Config{Host: server.Host, Port: server.Port, User: "ana", Auth: "password"})
	saved, err := ssh.Kind{}.Setup(nil, config, "pw")
	if err != nil {
		t.Fatal(err)
	}
	if err := q.CreateConnection(ctx, db.CreateConnectionParams{Slug: "box", Kind: "ssh", Name: "Box", Config: saved.Config, Info: saved.Info, Secret: saved.Secret, AllAgents: true}); err != nil {
		t.Fatal(err)
	}
	asked := send(t, q, "ana", "edit it")
	turn1(t, r, "ana")
	got := results(t, fake.Requests()[1].Messages[3:])
	if len(got) != 4 || !strings.HasPrefix(got[0], "started in the background, as job ") || !strings.Contains(got[0], "its result comes as an event ssh.box.result") ||
		!strings.HasPrefix(got[1], "still running after 1s, as job ") || !strings.Contains(got[1], "Don't run it again") ||
		!strings.HasPrefix(got[2], "error: the command's process is gone and left no exit code") ||
		!strings.HasPrefix(got[3], "error: the server can't run the command by itself") {
		t.Fatalf("results: %q", got)
	}
	statuses := func() (out []string) {
		t.Helper()
		rows, err := pool.Query(ctx, "SELECT command || ': ' || status || coalesce(' / ' || last_line, '') FROM jobs ORDER BY started_at")
		if err != nil {
			t.Fatal(err)
		}
		if out, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := statuses(); !slices.Equal(got, []string{"ffmpeg -i a.mp4 b.mp4: running", "sleep: running / frame= 240 fps=30", "vanish: lost", "nohome: lost"}) {
		t.Errorf("jobs: %q", got)
	}

	// Nexus looks after those that run by themselves: twice, and each result comes once.
	inbox := func() []db.Event {
		t.Helper()
		events, err := q.Inbox(ctx, db.InboxParams{Agent: "ana", MaxEvents: 10})
		if err != nil {
			t.Fatal(err)
		}
		return events
	}
	for range 2 {
		if err := r.lookAtJobs(ctx); err != nil {
			t.Fatal(err)
		}
	}
	events := inbox()
	if len(events) != 1 || events[0].EventType != "ssh.box.result" || events[0].Source != "ssh:box" ||
		!strings.Contains(events[0].Context, `"exit_code":0`) || !strings.Contains(events[0].Context, `"stdout":"ran: ffmpeg -i a.mp4 b.mp4\n"`) ||
		!strings.Contains(events[0].Context, `"command":"ffmpeg -i a.mp4 b.mp4"`) || !slices.Equal(events[0].ParentIds, []string{asked.ID}) {
		t.Fatalf("events = %+v", events)
	}
	server.Finish() // the long one ends, whenever: here, after "a restart"
	r = &Runner{Pool: pool, Connect: r.Connect}
	if err := r.lookAtJobs(ctx); err != nil {
		t.Fatal(err)
	}
	if events := inbox(); len(events) != 2 || !strings.Contains(events[1].Context, `"stdout":"ran: sleep\n"`) {
		t.Errorf("events = %+v", events)
	}
	if got := statuses(); !strings.HasPrefix(got[0], "ffmpeg -i a.mp4 b.mp4: done") || !strings.HasPrefix(got[1], "sleep: done") {
		t.Errorf("jobs: %q", got)
	}

	// The same call again, as when its turn is taken up, finds its job.
	tools := newTurn(q, nil, "ana", nil)
	tools.key = "9:9:0"
	started := len(server.Jobs())
	for range 2 {
		if got, err := tools.ssh(ctx, "box", "make video", false, nil); err != nil || !strings.Contains(got, `"stdout":"ran: make video\n"`) {
			t.Errorf("ssh = %q, %v", got, err)
		}
	}
	if n := len(server.Jobs()) - started; n != 1 {
		t.Errorf("the call started %d jobs, want 1", n)
	}
}

// A command gets the keys of the agent's wallets in its environment, and
// their values are hidden in what comes back, at once or later. The keys of
// a wallet the agent isn't in are as if there were none.
func TestWalletKeys(t *testing.T) {
	server := sshtest.New(t, "pw")
	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Calls(llm.Call("wallet_list", map[string]any{}),
			llm.Call("ssh", map[string]any{"connection": "box", "command": "say it", "secrets": []string{"loja/API_KEY"}}),
			llm.Call("ssh", map[string]any{"connection": "box", "command": "later", "background": true, "secrets": []string{"loja/API_KEY"}}),
			llm.Call("ssh", map[string]any{"connection": "box", "command": "say it", "secrets": []string{"cofre/TOKEN"}}),
			llm.Call("ssh", map[string]any{"connection": "box", "command": "say it", "secrets": []string{"loja/NOPE"}})),
		llm.Text(""), llm.Text(""),
	}}
	r, q, _ := setup(t, fake)
	addAgent(t, q, "ana")
	addAgent(t, q, "bia")
	config, _ := json.Marshal(ssh.Config{Host: server.Host, Port: server.Port, User: "ana", Auth: "password"})
	saved, err := ssh.Kind{}.Setup(nil, config, "pw")
	if err != nil {
		t.Fatal(err)
	}
	const value = "sk-it's $HOME\n\"quoted\""
	for _, err := range []error{
		q.CreateConnection(ctx, db.CreateConnectionParams{Slug: "box", Kind: "ssh", Name: "Box", Config: saved.Config, Info: saved.Info, Secret: saved.Secret, AllAgents: true}),
		q.CreateWallet(ctx, db.CreateWalletParams{Slug: "loja", Name: "Loja", Description: "Payments."}),
		q.CreateWallet(ctx, db.CreateWalletParams{Slug: "cofre", Name: "Cofre"}),
		q.AddWalletAgents(ctx, db.AddWalletAgentsParams{Slug: "loja", Agents: []string{"ana"}}),
		q.AddWalletAgents(ctx, db.AddWalletAgentsParams{Slug: "cofre", Agents: []string{"bia"}}),
		q.SaveSecret(ctx, db.SaveSecretParams{Wallet: "loja", Key: "API_KEY", Value: value}),
		q.SaveSecret(ctx, db.SaveSecretParams{Wallet: "cofre", Key: "TOKEN", Value: "not-for-ana"}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	send(t, q, "ana", "go")
	turn1(t, r, "ana")
	if system := string(fake.Requests()[0].Messages[0]); !strings.Contains(system, "keep in wallets (loja)") {
		t.Errorf("the preamble says nothing of the wallet")
	}
	got := results(t, fake.Requests()[1].Messages[3:])
	if len(got) != 5 || got[0] != "loja: Loja (Payments.)\n- loja/API_KEY\n" || !strings.Contains(got[1], `"stdout":"ran: say it with`) || !strings.Contains(got[1], "[secret API_KEY]") ||
		!strings.HasPrefix(got[2], "started in the background") ||
		!strings.HasPrefix(got[3], `error: there is no key "cofre/TOKEN" that you may use`) || !strings.HasPrefix(got[4], `error: there is no key "loja/NOPE" that you may use`) {
		t.Fatalf("results: %q", got)
	}
	if err := r.lookAtJobs(ctx); err != nil {
		t.Fatal(err)
	}
	events, err := q.Inbox(ctx, db.InboxParams{Agent: "ana", MaxEvents: 10})
	if err != nil || len(events) != 1 || !strings.Contains(events[0].Context, "[secret API_KEY]") {
		t.Fatalf("events = %+v, %v", events, err)
	}
	if all := strings.Join(got, "") + events[0].Context; strings.Contains(all, "sk-it") || strings.Contains(all, "not-for-ana") {
		t.Errorf("a value came back: %q", all)
	}
	keys, err := q.ListSecrets(ctx)
	if err != nil || len(keys) != 2 || keys[0].UsedAt != nil || keys[1].UsedAt == nil || keys[1].UsedBy != "agent:ana" {
		t.Errorf("used: %+v, %v", keys, err)
	}
}

// Stopping a turn kills the commands it left running, and tells nothing.
func TestStopKillsJobs(t *testing.T) {
	wait := ssh.Foreground
	ssh.Foreground = time.Second
	t.Cleanup(func() { ssh.Foreground = wait })
	server := sshtest.New(t, "pw")
	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Calls(llm.Call("ssh", map[string]any{"connection": "box", "command": "sleep"})),
		say("x", "never said"),
	}}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	config, _ := json.Marshal(ssh.Config{Host: server.Host, Port: server.Port, User: "ana", Auth: "password"})
	saved, err := ssh.Kind{}.Setup(nil, config, "pw")
	if err != nil {
		t.Fatal(err)
	}
	if err := q.CreateConnection(ctx, db.CreateConnectionParams{Slug: "box", Kind: "ssh", Name: "Box", Config: saved.Config, Info: saved.Info, Secret: saved.Secret, AllAgents: true}); err != nil {
		t.Fatal(err)
	}
	send(t, q, "ana", "edit it")
	fake.OnChat = func() {
		if len(fake.Requests()) == 2 {
			q.StopTurn(ctx, db.StopTurnParams{Agent: "ana", By: "joao"})
		}
	}
	turn1(t, r, "ana")
	var id, status string
	if err := pool.QueryRow(ctx, "SELECT id, status FROM jobs").Scan(&id, &status); err != nil || status != "killed" || !server.Killed(id) {
		t.Errorf("job %s is %s (%v), killed on the server: %v", id, status, err, server.Killed(id))
	}
	if err := r.lookAtJobs(ctx); err != nil {
		t.Fatal(err)
	}
	if events, _ := q.Inbox(ctx, db.InboxParams{Agent: "ana", MaxEvents: 10}); len(events) != 0 {
		t.Errorf("events = %+v", events)
	}
}

// web_fetch reads a page as text, a part at a time, or saves it to the files.
func TestWebFetch(t *testing.T) {
	long := strings.Repeat("é", 25_000)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/long":
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Write([]byte(long))
		case "/v.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			w.Write([]byte("\x00\x00\x00\x18ftypmp42 video"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	old := web.Client
	web.Client = server.Client()
	defer func() { web.Client = old }()

	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Calls(
			llm.Call("web_fetch", map[string]any{"url": server.URL + "/long"}),
			llm.Call("web_fetch", map[string]any{"url": server.URL + "/long", "start": 20_000}),
			llm.Call("web_fetch", map[string]any{"url": server.URL + "/v.mp4", "save": "memory/ana/v.mp4"}),
			llm.Call("web_fetch", map[string]any{"url": server.URL + "/v.mp4"}),
			llm.Call("web_fetch", map[string]any{"url": "ftp://x"}),
		),
		llm.Text(""),
	}}
	r, q, _ := setup(t, fake)
	store := &files.Memory{}
	r.Files = store
	addAgent(t, q, "ana")
	send(t, q, "ana", "read it")
	turn1(t, r, "ana")
	got := results(t, fake.Requests()[1].Messages[3:])
	if len(got) != 5 ||
		!strings.HasPrefix(got[0], "url: "+server.URL+"/long\nstatus: 200\ntype: text/plain\ncharacters 0 to 20000 of 25000\n\n") ||
		!strings.HasSuffix(got[0], "[... 5000 more characters: call again with start 20000]") ||
		!strings.HasSuffix(got[1], "characters 20000 to 25000 of 25000\n\n"+strings.Repeat("é", 5000)) ||
		!strings.HasSuffix(got[2], "saved 18 bytes in memory/ana/v.mp4, version \"v1\"") ||
		!strings.Contains(got[3], "video/mp4, not text") || !strings.Contains(got[4], "invalid url") {
		t.Errorf("results:\n%q", got)
	}
	if f, err := store.Get(ctx, "memory/ana/v.mp4"); err != nil || f.Type != "video/mp4" || f.Author != "ana" {
		t.Errorf("saved = %+v, %v", f, err)
	}
}

// Every agent sees the skills' names and descriptions in its prompt, and is
// told when they change.
func TestSkillsInPrompt(t *testing.T) {
	fake := &llm.Fake{}
	r, q, _ := setup(t, fake)
	store := &files.Memory{}
	r.Files = store
	addAgent(t, q, "ana")
	store.Put(ctx, "files/skills/pdf/SKILL.md", files.File{Content: []byte("---\nname: pdf\ndescription: Read and fill PDFs.\n---\nUse pypdf."), Author: "user"})
	send(t, q, "ana", "hi")
	turn1(t, r, "ana")
	var m struct{ Content string }
	json.Unmarshal(fake.Requests()[0].Messages[0], &m)
	if !strings.Contains(m.Content, "\n## files/skills/\nSkills are instructions for kinds of tasks") || !strings.HasSuffix(m.Content, "\n- pdf: Read and fill PDFs.\n") {
		t.Errorf("system: %s", m.Content)
	}
	store.Put(ctx, "files/skills/video/SKILL.md", files.File{Content: []byte("---\nname: video\ndescription: Edit videos with ffmpeg.\n---\n")})
	send(t, q, "ana", "again")
	turn1(t, r, "ana")
	reqs := fake.Requests()
	json.Unmarshal(reqs[1].Messages[len(reqs[1].Messages)-1], &m)
	if !strings.HasPrefix(afterClock(m.Content), "Files of your prompt that changed since you last saw them:\n\n## files/skills/\nSkills are") ||
		!strings.Contains(m.Content, "- pdf: Read and fill PDFs.\n- video: Edit videos with ffmpeg.\n") {
		t.Errorf("changes: %s", m.Content)
	}
}

// The registry's definitions are what models get: valid, each with the
// arguments its struct takes, and the same bytes as before the registry, so
// that open sessions keep their cache.
func TestRegistry(t *testing.T) {
	sum := sha256.Sum256([]byte(allTools.defs))
	if got := hex.EncodeToString(sum[:]); got != "bb9368071ec21581b20422464ae71cb09d56d110921fa56da9cc9c72d9d28379" {
		t.Errorf("the definitions changed (%s): every open session misses its cache once. If that is meant, update this hash", got)
	}
	seen := map[string]bool{}
	for _, tool := range registry {
		var def struct {
			Type     string
			Function struct {
				Name       string
				Parameters struct{ Properties map[string]json.RawMessage }
			}
		}
		if err := json.Unmarshal([]byte(tool.def), &def); err != nil || def.Type != "function" || def.Function.Name != tool.name || seen[tool.name] {
			t.Errorf("%s: bad definition (%v): %s", tool.name, err, tool.def)
		}
		seen[tool.name] = true
		var takes []string
		typ := reflect.TypeOf(tool.args)
		for i := range typ.NumField() {
			takes = append(takes, typ.Field(i).Tag.Get("json"))
		}
		var described []string
		for name := range def.Function.Parameters.Properties {
			described = append(described, name)
		}
		slices.Sort(takes)
		slices.Sort(described)
		if !slices.Equal(takes, described) {
			t.Errorf("%s takes %v but describes %v", tool.name, takes, described)
		}
	}
}

// An agent gets the tools it has use for, is told when they change, and
// learns from a call with the wrong arguments which ones the tool takes.
func TestToolsOfAnAgent(t *testing.T) {
	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Calls(llm.Call("fs_read", map[string]any{"file": "a.md"}), llm.Call("ssh_exec", map[string]any{})),
		llm.Text(""), llm.Text(""), llm.Text(""),
	}}
	r, q, pool := setup(t, fake)
	r.Files = &files.Memory{}
	addAgent(t, q, "ana")
	send(t, q, "ana", "hi")
	turn1(t, r, "ana")
	reqs := fake.Requests()
	if got := string(reqs[0].Tools); strings.Contains(got, `"name":"ssh`) || !strings.Contains(got, `"name":"web_fetch"`) {
		t.Errorf("tools without a server: %s", got)
	}
	got := results(t, reqs[1].Messages[3:])
	if len(got) != 2 || !strings.Contains(got[0], `bad arguments for fs_read: json: unknown field "file". It takes: lines (optional), path.`) ||
		!strings.Contains(got[1], `there is no tool "ssh_exec". Your tools are: emit, pending, done, fs_list`) {
		t.Errorf("results: %q", got)
	}
	var first struct{ Content string }
	json.Unmarshal(reqs[0].Messages[1], &first)
	if strings.Contains(first.Content, "Your tools changed") {
		t.Errorf("a new session was told its tools changed: %s", first.Content)
	}

	// A server is granted: the next turn has the ssh tools and says so.
	config, _ := json.Marshal(ssh.Config{Host: "127.0.0.1", Port: 22, User: "ana", Auth: "password"})
	saved, err := ssh.Kind{}.Setup(nil, config, "pw")
	if err != nil {
		t.Fatal(err)
	}
	if err := q.CreateConnection(ctx, db.CreateConnectionParams{Slug: "box", Kind: "ssh", Name: "Box", Config: saved.Config, Info: saved.Info, Secret: saved.Secret, AllAgents: true}); err != nil {
		t.Fatal(err)
	}
	last := func() (tools, text string) {
		reqs := fake.Requests()
		req := reqs[len(reqs)-1]
		var m struct{ Content string }
		json.Unmarshal(req.Messages[len(req.Messages)-1], &m)
		return string(req.Tools), m.Content
	}
	send(t, q, "ana", "again")
	turn1(t, r, "ana")
	if tools, text := last(); tools != allTools.defs ||
		!strings.HasPrefix(afterClock(text), "[Nexus] Your tools changed since your last turn. New: ssh, ssh_download, ssh_list, ssh_see, ssh_upload.\n\nNew events:") {
		t.Errorf("after the grant: %s\n%s", text, tools)
	}
	send(t, q, "ana", "once more")
	turn1(t, r, "ana")
	if _, text := last(); strings.Contains(text, "Your tools changed") {
		t.Errorf("told twice: %s", text)
	}

	// A session from before the registry kept a copy of its tools: it is told
	// what changed since that copy, not that every tool is new.
	old := strings.Replace(allTools.defs, "Delete a file.", "Remove a file.", 1)
	if _, err := pool.Exec(ctx, "UPDATE agent_sessions SET tools_seen = '{}', tools = $1", old); err != nil {
		t.Fatal(err)
	}
	send(t, q, "ana", "after the deploy")
	turn1(t, r, "ana")
	if _, text := last(); !strings.HasPrefix(afterClock(text), "[Nexus] Your tools changed since your last turn. Changed, so read its description again: fs_delete.\n\n") {
		t.Errorf("an old session: %s", text)
	}
}

// With the setting alerts_whatsapp, what Nexus tells also goes to a person
// on WhatsApp, by Nexus itself. Agents can't use Nexus's event types.
func TestAlerts(t *testing.T) {
	fake := &llm.Fake{Err: errors.New("model is down")}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	if n, err := q.SetSetting(ctx, db.SetSettingParams{Key: "alerts_whatsapp", Value: "zap: 5541999990000"}); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	send(t, q, "ana", "hi")
	turn1(t, r, "ana")
	notices := noticed(t, pool)
	if len(notices) != 2 || !strings.HasPrefix(notices[0], "nexus.agent.ana.failed: ") ||
		notices[1] != `whatsapp.zap.send: {"text":"[Nexus] ana failed: model is down. What it did is saved, and the events wait as pending.","to":"5541999990000"}` {
		t.Errorf("notices: %q", notices)
	}
	tools := newTurn(q, nil, "ana", nil)
	if got, err := tools.emit(ctx, "nexus.agent.ana.failed", "not really", nil); err != nil || !strings.HasPrefix(got, "error: types that start with nexus.") {
		t.Errorf("emit = %q, %v", got, err)
	}
}

// An agent keeps a plan of its work, whole each time: Nexus says when each
// step got where it is, and reminds the agent of the plan at its next turn.
func TestPlan(t *testing.T) {
	steps := func(statuses ...string) []map[string]any {
		texts := []string{"baixar o vídeo", "cortar e legendar", "mandar no WhatsApp"}
		var out []map[string]any
		for i, status := range statuses {
			out = append(out, map[string]any{"text": texts[i], "status": status})
		}
		return out
	}
	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Calls(llm.Call("plan", map[string]any{"steps": steps("doing", "todo", "todo")})),
		llm.Calls(llm.Call("plan", map[string]any{"steps": steps("done", "doing", "todo")}),
			llm.Call("plan", map[string]any{"steps": steps("doing", "doing", "todo")}),
			llm.Call("plan", map[string]any{"steps": []map[string]any{{"text": "x", "status": "later"}}})),
		llm.Text(""),
		llm.Calls(llm.Call("plan", map[string]any{"steps": []any{}})),
		llm.Text(""), llm.Text(""),
	}}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	send(t, q, "ana", "edita o vídeo")
	turn1(t, r, "ana")
	reqs := fake.Requests()
	if got := results(t, reqs[2].Messages[3:]); len(got) != 4 ||
		got[1] != "ok, your plan:\n1. [done] baixar o vídeo\n2. [doing] cortar e legendar\n3. [todo] mandar no WhatsApp\n" ||
		got[2] != "error: only one step is doing at a time: the others are done or todo" ||
		got[3] != `error: step 1 has status "later": it is done, doing or todo` {
		t.Errorf("results: %q", got)
	}
	var plan []step
	var raw []byte
	if err := pool.QueryRow(ctx, "SELECT plan FROM agents WHERE slug = 'ana'").Scan(&raw); err != nil || json.Unmarshal(raw, &plan) != nil {
		t.Fatal(err, string(raw))
	}
	if len(plan) != 3 || plan[0].Status != "done" || plan[1].Status != "doing" || plan[2].Since == nil || plan[1].Since.Before(*plan[2].Since) {
		t.Errorf("plan = %s", raw)
	}

	// The next turn starts with the plan as it was left; with no steps, it is over.
	first := func() string {
		reqs := fake.Requests()
		var m struct{ Content string }
		json.Unmarshal(reqs[len(reqs)-1].Messages[len(reqs[len(reqs)-1].Messages)-1], &m)
		return m.Content
	}
	send(t, q, "ana", "e aí?")
	fake.OnChat = func() {
		if len(fake.Requests()) == 4 {
			if got := afterClock(first()); !strings.HasPrefix(got, "[Nexus] Your plan, as you left it") || !strings.Contains(got, "2. [doing] cortar e legendar\n") || !strings.Contains(got, "\nNew events:\n") {
				t.Errorf("the turn starts with: %s", got)
			}
		}
	}
	turn1(t, r, "ana")
	send(t, q, "ana", "valeu")
	fake.OnChat = func() {
		if got := first(); strings.Contains(got, "Your plan") {
			t.Errorf("the plan is over, and the turn starts with: %s", got)
		}
	}
	turn1(t, r, "ana")
}

// A turn starts with pointers to notes that may be about its events, found
// by search: once each in a session, and never the files the agent already
// has in its prompt.
func TestRecall(t *testing.T) {
	fake := &llm.Fake{}
	r, q, pool := setup(t, fake)
	bucket := &files.Memory{}
	r.Index = index.New(pool, bucket, embed.Fake{})
	r.Files = r.Index.Watch()
	addAgent(t, q, "ana")
	if err := q.AddAgentCard(ctx, db.AddAgentCardParams{Agent: "ana", Folder: "memory/equipe/", Writable: true}); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{
		"memory/equipe/clientes/padaria.md": "# Padaria Aurora\n\nA padaria prefere receber orçamento por e-mail, nunca por WhatsApp.\n",
		"memory/ana/MEMORY.md":              "A padaria prefere receber orçamento por e-mail.\n",
		"memory/bia/notas.md":               "A padaria prefere receber orçamento por e-mail, anotou a Bia.\n",
		"files/whatsapp/zap/audio.ogg.md":   "a padaria prefere receber orçamento por e-mail, disse alguém num áudio\n",
	} {
		if _, err := r.Files.Put(ctx, path, files.File{Content: []byte(content), Author: "bia"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Index.Catch(ctx); err != nil {
		t.Fatal(err)
	}
	first := func() string {
		reqs := fake.Requests()
		var m struct{ Content string }
		json.Unmarshal(reqs[len(reqs)-1].Messages[len(reqs[len(reqs)-1].Messages)-1], &m)
		return m.Content
	}
	send(t, q, "ana", "como a padaria prefere receber orçamento?")
	turn1(t, r, "ana")
	got := first()
	if !strings.Contains(got, "\n[Nexus] Notes that may be about these events, found by search.") ||
		!strings.Contains(got, "\n- memory/equipe/clientes/padaria.md (lines 1-4, by bia, ") || !strings.Contains(got, "): # Padaria Aurora A padaria prefere") ||
		strings.Contains(got, "MEMORY.md") || strings.Contains(got, "memory/bia/") || strings.Contains(got, "files/whatsapp/") {
		t.Errorf("the turn starts with: %s", got)
	}
	send(t, q, "ana", "e a padaria prefere receber orçamento como mesmo?")
	turn1(t, r, "ana")
	if got := first(); strings.Contains(got, "Notes that may be about") {
		t.Errorf("told twice: %s", got)
	}
	send(t, q, "ana", "oi")
	turn1(t, r, "ana")
	if got := first(); strings.Contains(got, "Notes that may be about") {
		t.Errorf("a greeting recalled notes: %s", got)
	}
}

// A change to an agent's instructions or model counts at its next turn, in
// the same session: the prompt's own part is the new one, the files stay,
// what the other model wrote goes without its own fields, and the agent is
// told once.
func TestRetune(t *testing.T) {
	thought := llm.Reply{Raw: llm.JSON(map[string]any{"role": "assistant", "content": "hello", "reasoning_content": "only m1 reads this"}), Content: "hello"}
	fake := &llm.Fake{Replies: []llm.Reply{thought}}
	r, q, pool := setup(t, fake)
	r.Files = &files.Memory{}
	if _, err := r.Files.Put(ctx, "memory/ana/SOUL.md", files.File{Content: []byte("João likes short answers.")}); err != nil {
		t.Fatal(err)
	}
	addAgent(t, q, "ana")
	tell(t, q, "ana", "oi")
	turn1(t, r, "ana")
	first := fake.Requests()[0]
	if !strings.Contains(string(first.Messages[0]), "You are ana.") || first.Model != "m1" {
		t.Fatalf("the first turn: %s, %s", first.Model, first.Messages[0])
	}

	change := func(prompt, model, effort string) {
		t.Helper()
		if _, err := pool.Exec(ctx, "UPDATE agents SET prompt = $1 WHERE slug = 'ana'", prompt); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, "UPDATE engines SET model = $1, effort = $2", model, effort); err != nil {
			t.Fatal(err)
		}
	}
	last := func() (llm.Request, []string) {
		reqs := fake.Requests()
		return reqs[len(reqs)-1], texts(reqs[len(reqs)-1].Messages)
	}
	change("You are Ana, and you answer in verse.", "m2", "high")
	tell(t, q, "ana", "e agora?")
	turn1(t, r, "ana")
	req, got := last()
	if req.Model != "m2" || req.Effort != "high" {
		t.Errorf("it asked %s with effort %s", req.Model, req.Effort)
	}
	if !strings.Contains(got[0], "you answer in verse") || strings.Contains(got[0], "You are ana.") ||
		!strings.Contains(got[0], "# Your files, as they were when this session started") || !strings.Contains(got[0], "João likes short answers.") {
		t.Errorf("the prompt: %s", got[0])
	}
	if strings.Contains(string(req.Messages[2]), "reasoning_content") || !strings.Contains(string(req.Messages[2]), `"content":"hello"`) {
		t.Errorf("what m1 wrote went as: %s", req.Messages[2])
	}
	if !strings.Contains(got[3], `ago.\n\n[Nexus] Your rules or instructions were changed since your last turn.`) ||
		!strings.Contains(got[3], `\n\n[Nexus] You were moved to another model since your last turn: m2, of fake (before: m1, of fake).`) ||
		!strings.Contains(got[3], "e agora?") {
		t.Errorf("the turn starts with: %s", got[3])
	}
	if ids, open := sessions(t, pool, "ana"); len(ids) != 1 || open != 1 {
		t.Errorf("sessions: %v, %d open", ids, open)
	}

	// Nothing changed: nothing is told, and the prompt is the same bytes.
	tell(t, q, "ana", "e depois?")
	turn1(t, r, "ana")
	next, got := last()
	if strings.Contains(got[len(got)-1], "were changed") || strings.Contains(got[len(got)-1], "another model") || string(next.Messages[0]) != string(req.Messages[0]) ||
		string(next.Messages[2]) != string(req.Messages[2]) {
		t.Errorf("the next turn: %q", got)
	}

	// Only the effort: it counts, and there is nothing to tell.
	change("You are Ana, and you answer in verse.", "m2", "low")
	tell(t, q, "ana", "e por fim?")
	turn1(t, r, "ana")
	if req, got := last(); req.Effort != "low" || strings.Count(got[len(got)-1], "[Nexus]") != 1 {
		t.Errorf("effort %s, and the turn starts with: %s", req.Effort, got[len(got)-1])
	}
}

// A turn that waits for its provider goes on with the agent's new model.
func TestRetuneWhileWaiting(t *testing.T) {
	waits := llm.RetryWaits
	llm.RetryWaits = []time.Duration{time.Millisecond}
	t.Cleanup(func() { llm.RetryWaits = waits })
	fake := &llm.Fake{Err: &llm.StatusError{Status: "502 Bad Gateway", Code: 502, Body: "unavailable"}}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	send(t, q, "ana", "edit the video")
	if again, err := r.Turn(ctx, "ana"); again || err != nil {
		t.Fatalf("Turn = %v, %v; want it to wait", again, err)
	}
	fake.Err = nil
	if _, err := pool.Exec(ctx, "UPDATE engines SET model = 'm2'; UPDATE turns SET retry_at = now()"); err != nil {
		t.Fatal(err)
	}
	turn1(t, r, "ana")
	reqs := fake.Requests()
	req := reqs[len(reqs)-1]
	got := texts(req.Messages)
	if req.Model != "m2" || !strings.Contains(got[len(got)-1], "[Nexus] You were moved to another model since your last turn: m2") ||
		!strings.Contains(got[len(got)-1], "[Nexus] This turn was interrupted") {
		t.Errorf("it went on with %s: %q", req.Model, got)
	}
	if status, _ := lastTurn(t, pool, "ana"); status != "done" {
		t.Errorf("the turn is %s", status)
	}
}

// An agent asks to be called later, instead of waiting in a turn: one
// wake-up at a time, which comes as an event of its own with its note.
func TestWake(t *testing.T) {
	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Calls(
			llm.Call("wake", map[string]any{"in_minutes": 0}),
			llm.Call("wake", map[string]any{"in_minutes": 10}),
			llm.Call("wake", map[string]any{"in_minutes": 0.5, "note": "x"}),
			llm.Call("wake", map[string]any{"in_minutes": 30, "note": "see whether the client answered"}),
			llm.Call("wake", map[string]any{"in_minutes": 20, "note": "look at the render on hermes: ~/out/final.mp4"}),
		),
		llm.Text(""),
	}}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	send(t, q, "ana", "render it")
	turn1(t, r, "ana")
	got := results(t, fake.Requests()[1].Messages)
	if len(got) != 5 || got[0] != "you have no wake-up set" || !strings.HasPrefix(got[1], "error: write in note") || !strings.HasPrefix(got[2], "error: in_minutes is 1 or more") ||
		!strings.HasPrefix(got[3], "set: at ") || !strings.Contains(got[3], ", in 30 min, you get an event wake.ana with your note. Don't wait") ||
		!strings.Contains(got[4], "in 20 min") || !strings.Contains(got[4], `It replaces the one you had for `) || !strings.Contains(got[4], `("see whether the client answered"): you have one at a time.`) {
		t.Fatalf("results: %q", got)
	}

	// Before its time nothing happens; at its time the agent gets its note, once.
	if err := r.fireWakes(ctx); err != nil {
		t.Fatal(err)
	}
	if again, err := r.Turn(ctx, "ana"); again || err != nil {
		t.Fatalf("Turn = %v, %v; want nothing to do", again, err)
	}
	if _, err := pool.Exec(ctx, "UPDATE wakes SET at = now(), created_at = now() - interval '20 minutes'"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := r.fireWakes(ctx); err != nil {
			t.Fatal(err)
		}
	}
	turn1(t, r, "ana")
	reqs := fake.Requests()
	opening := texts(reqs[len(reqs)-1].Messages)
	last := opening[len(opening)-1]
	if strings.Count(last, `"type":\"wake.ana\"`)+strings.Count(last, `\"type\":\"wake.ana\"`) != 1 || !strings.Contains(last, `\"source\":\"agent:ana\"`) ||
		!strings.Contains(last, "20 min ago, with this note: look at the render on hermes: ~/out/final.mp4") {
		t.Errorf("the turn starts with: %s", last)
	}
	if _, err := q.GetWake(ctx, "ana"); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("the wake-up is still there: %v", err)
	}
}

// A turn's first message starts with the time, and how long ago the agent
// last worked.
func TestClock(t *testing.T) {
	fake := &llm.Fake{}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	first := func() string {
		reqs := fake.Requests()
		var m struct{ Content string }
		json.Unmarshal(reqs[len(reqs)-1].Messages[len(reqs[len(reqs)-1].Messages)-1], &m)
		return m.Content
	}
	send(t, q, "ana", "oi")
	turn1(t, r, "ana")
	now := time.Now().In(time.Local)
	if got := first(); !strings.HasPrefix(got, "[Nexus] Now: "+now.Format("Monday 2006-01-02 15:")) || !strings.Contains(got, now.Format("(UTC-07:00)")+". This is your first turn.\n\nNew events:\n") ||
		!strings.Contains(got, `"at":"`+now.Format("2006-01-02T15:")) {
		t.Errorf("the first turn starts with: %s", got)
	}
	if _, err := pool.Exec(ctx, "UPDATE turns SET ended_at = now() - interval '3 hours 12 minutes'"); err != nil {
		t.Fatal(err)
	}
	send(t, q, "ana", "e aí?")
	turn1(t, r, "ana")
	if got := first(); !strings.Contains(got, ". Your last turn ended 3 h 12 min ago.\n\nNew events:\n") {
		t.Errorf("the next turn starts with: %s", got)
	}
	if err := q.CloseSession(ctx, "ana"); err != nil {
		t.Fatal(err)
	}
	send(t, q, "ana", "de novo")
	turn1(t, r, "ana")
	if got := first(); !strings.Contains(got, ". This is the first turn of a new session; your last turn ended less than a minute ago.\n\n") {
		t.Errorf("a new session starts with: %s", got)
	}
}

// Who is asked whether it meant to answer: only an agent that wrote text,
// said nothing and set nothing aside, when a person wrote to it, and not in
// a group.
func TestNudge(t *testing.T) {
	whatsapp := func(q *db.Queries, group bool) {
		t.Helper()
		context := llm.JSON(map[string]any{"event": "Message", "name": "Bia", "group": group, "from_me": false, "text": "oi, tudo bem?"})
		if _, err := q.CreateEvent(ctx, db.CreateEventParams{EventType: "whatsapp.zap.recebida", Context: string(context), Agents: []string{"ana"}, Source: "whatsapp:zap"}); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		arrive  func(q *db.Queries)
		replies []llm.Reply
		calls   int
		asked   string
	}{
		"a customer on Chatwoot": {func(q *db.Queries) {
			if _, err := q.CreateEvent(ctx, db.CreateEventParams{EventType: "chatwoot.site.message", Context: `{"conversation":12,"from":{"contact":4,"name":"Bia"},"text":"Oi"}`,
				Agents: []string{"ana"}, Source: "chatwoot:site"}); err != nil {
				t.Fatal(err)
			}
		}, []llm.Reply{llm.Text("Oi Bia!"), say("chat", "Oi Bia!"), llm.Text("done")}, 3, "Bia, a customer on Chatwoot, wrote to you"},
		"a person on WhatsApp": {func(q *db.Queries) { whatsapp(q, false) }, []llm.Reply{llm.Text("Oi Bia!"), say("whatsapp.zap.send", "Oi Bia!"), llm.Text("done")}, 3, "Bia, on WhatsApp, wrote to you"},
		"a group":              {func(q *db.Queries) { whatsapp(q, true) }, []llm.Reply{llm.Text("not for me")}, 1, ""},
		"a cron":               {func(q *db.Queries) { tell(t, q, "ana", "tick") }, []llm.Reply{llm.Text("nothing to do")}, 1, ""},
		"it emitted":           {func(q *db.Queries) { send(t, q, "ana", "oi") }, []llm.Reply{say("chat", "oi!"), llm.Text("answered")}, 2, ""},
		"it set it aside": {func(q *db.Queries) { send(t, q, "ana", "oi") },
			[]llm.Reply{llm.Calls(llm.Call("pending", map[string]string{"event_id": "x", "reason": "later"})), llm.Text("later")}, 2, ""},
	} {
		t.Run(name, func(t *testing.T) {
			fake := &llm.Fake{Replies: c.replies}
			r, q, _ := setup(t, fake)
			addAgent(t, q, "ana")
			c.arrive(q)
			turn1(t, r, "ana")
			reqs := fake.Requests()
			if len(reqs) != c.calls {
				t.Fatalf("%d calls to the model, want %d", len(reqs), c.calls)
			}
			var notes int
			for _, m := range reqs[len(reqs)-1].Messages {
				if strings.Contains(string(m), "You ended your turn with text") {
					notes++
					if !strings.Contains(string(m), c.asked) {
						t.Errorf("asked: %s", m)
					}
				}
			}
			if want := map[bool]int{true: 1, false: 0}[c.asked != ""]; notes != want {
				t.Errorf("asked %d times, want %d", notes, want)
			}
		})
	}
}

// What Nexus says in front of an agent's rules is the same bytes for the
// same grants, says what the agent has and what it has not, and goes first
// in every call.
func TestPreamble(t *testing.T) {
	numbers := []db.Whatsapp{{Slug: "vendas", Name: "Vendas\nda loja"}}
	with := Preamble([]string{"hermes", "zeus"}, numbers, nil, nil, nil, nil, nil, "", "", "", "en")
	for range 100 {
		if Preamble([]string{"hermes", "zeus"}, numbers, nil, nil, nil, nil, nil, "", "", "", "en") != with {
			t.Fatal("the same grants gave another preamble")
		}
	}
	if !strings.Contains(with, "- Send WhatsApp from Vendas da loja: emit with event_type whatsapp.vendas.send.") ||
		!strings.Contains(with, "- Run commands on hermes, zeus: ssh.") || strings.Contains(with, "can't") && !strings.Contains(with, "don't say you can't") ||
		strings.Contains(with, "no SSH server") || strings.Contains(with, "no WhatsApp number") {
		t.Errorf("with grants: %s", with)
	}
	if strings.Contains(with, "place of work") {
		t.Errorf("with no place of work: %s", with)
	}
	at := Preamble([]string{"hermes", "zeus"}, numbers, nil, nil, nil, nil, nil, "", "zeus", "~/loja\nx", "en")
	if !strings.Contains(at, "  Your place of work is zeus: your commands there start in the folder ~/loja x.\n") {
		t.Errorf("with a place of work: %s", at)
	}
	if home := Preamble([]string{"hermes"}, nil, nil, nil, nil, nil, nil, "", "hermes", "", "en"); !strings.Contains(home, "  Your place of work is hermes.\n") {
		t.Errorf("with a place of work and no folder: %s", home)
	}
	without := Preamble(nil, nil, nil, nil, nil, nil, nil, "", "", "", "en")
	if strings.Contains(without, "enviar") || strings.Contains(without, "ssh") && !strings.Contains(without, "ssh:<server>") ||
		!strings.Contains(without, "There is no WhatsApp number here, so you can't send WhatsApp.\nYou were given no SSH server, so you can't run commands on servers.\n") {
		t.Errorf("without grants: %s", without)
	}
	if !strings.Contains(without, "Your language is English, as your profile says.") {
		t.Errorf("in English: %s", without)
	}
	if pt := Preamble(nil, nil, nil, nil, nil, nil, nil, "", "", "", "pt-BR"); !strings.Contains(pt, "Your language is Brazilian Portuguese (pt-BR), as your profile says.") {
		t.Errorf("in Portuguese: %s", pt)
	}

	fake := &llm.Fake{}
	r, q, _ := setup(t, fake)
	addAgent(t, q, "ana")
	send(t, q, "ana", "oi")
	turn1(t, r, "ana")
	var system struct{ Content string }
	json.Unmarshal(fake.Requests()[0].Messages[0], &system)
	if !strings.HasPrefix(system.Content, without) || !strings.Contains(system.Content, "\n\nYour slug is ana.\n") {
		t.Errorf("the prompt starts with: %.300s", system.Content)
	}

	// The engine's own instructions come first, from the next call to the model.
	if _, err := q.UpdateEngine(ctx, db.UpdateEngineParams{Slug: "fake-m1-low", Name: "M1", ProviderSlug: "fake", Model: "m1", Effort: "low", Instructions: "OWNER-INSTRUCTIONS"}); err != nil {
		t.Fatal(err)
	}
	tell(t, q, "ana", "de novo")
	turn1(t, r, "ana")
	reqs := fake.Requests()
	json.Unmarshal(reqs[len(reqs)-1].Messages[0], &system)
	if !strings.HasPrefix(system.Content, "OWNER-INSTRUCTIONS\n\n"+without) || !strings.Contains(system.Content, "\n\nYour slug is ana.\n") {
		t.Errorf("with the engine's instructions the prompt starts with: %.300s", system.Content)
	}
}

// fs_read reads a passage of a file by its lines, as fs_search names them.
func TestReadLines(t *testing.T) {
	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Calls(
			llm.Call("fs_read", map[string]string{"path": "files/notes.md", "lines": "2-3"}),
			llm.Call("fs_read", map[string]string{"path": "files/notes.md", "lines": "4-99"}),
			llm.Call("fs_read", map[string]string{"path": "files/notes.md", "lines": "3"}),
			llm.Call("fs_read", map[string]string{"path": "files/notes.md", "lines": "9-12"}),
			llm.Call("fs_read", map[string]string{"path": "files/notes.md", "lines": "the end"}),
			llm.Call("fs_read", map[string]string{"path": "files/notes.md"}),
			// One too long to be read whole is read by its lines, up to as much.
			llm.Call("fs_read", map[string]string{"path": "files/long.md"}),
			llm.Call("fs_read", map[string]string{"path": "files/long.md", "lines": "29999-30001"}),
			llm.Call("fs_read", map[string]string{"path": "files/long.md", "lines": "1-30000"}),
		),
		llm.Text(""),
	}}
	r, q, _ := setup(t, fake)
	r.Files = &files.Memory{}
	if _, err := r.Files.Put(ctx, "files/long.md", files.File{Content: []byte(strings.Repeat("line\n", 30_000) + "end")}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Files.Put(ctx, "files/notes.md", files.File{Content: []byte("one\ntwo\nthree\nfour\nfive\n"), Author: "bia"}); err != nil {
		t.Fatal(err)
	}
	addAgent(t, q, "ana")
	tell(t, q, "ana", "read it")
	turn1(t, r, "ana")
	got := results(t, fake.Requests()[1].Messages)
	if len(got) != 9 || !strings.Contains(got[0], `"lines":"2-3 of 5","content":"two\nthree"`) || !strings.Contains(got[1], `"lines":"4-5 of 5","content":"four\nfive"`) ||
		!strings.Contains(got[2], `"lines":"3-3 of 5","content":"three"`) || got[3] != "error: files/notes.md has 5 lines, so there is no line 9" ||
		!strings.HasPrefix(got[4], "error: lines is the first and the last line") || !strings.Contains(got[5], `"content":"one\ntwo\nthree\nfour\nfive\n"`) || strings.Contains(got[5], `"lines"`) {
		t.Errorf("results: %q", got)
	}
	if len(got) == 9 && (!strings.Contains(got[6], "150003 bytes, and up to 100000 are read whole") ||
		!strings.Contains(got[7], `"lines":"29999-30001 of 30001","content":"line\nline\nend"`) || !strings.Contains(got[8], "ask for fewer")) {
		t.Errorf("a long one: %.200q", got[6:])
	}
}

// A WhatsApp message that can't go is refused when the agent asks for it,
// and one that comes after a command's result finds the chat of the message
// the command was started for.
func TestEmitWhatsapp(t *testing.T) {
	zap := func(text string) llm.ToolCall {
		return llm.Call("emit", map[string]any{"event_type": "whatsapp.zap.send", "context": text})
	}
	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Calls(zap("Pronto!"), llm.Call("emit", map[string]any{"event_type": "whatsapp.nope.send", "context": "oi"}),
			llm.Call("emit", map[string]any{"event_type": "whatsapp.zap.enviar", "context": "oi"}),
			llm.Call("emit", map[string]any{"event_type": "whatsapp.zap.message", "context": "oi"}),
			llm.Call("emit", map[string]any{"event_type": "whatsapp.nope.message", "context": "oi"})),
		llm.Text(""),
		llm.Calls(zap("para quem?"), zap(`{"to": "5511977776666", "text": "aviso"}`), zap(`{"file": "a.png", "url": "https://x/y.png"}`)),
		llm.Text(""),
	}}
	r, q, _ := setup(t, fake)
	addAgent(t, q, "ana")
	if _, err := q.CreateIntegration(ctx, db.CreateIntegrationParams{Slug: "evo", Kind: "evolution", Name: "Evo", Url: "http://127.0.0.1:1", ApiKey: "k"}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateWhatsapp(ctx, db.CreateWhatsappParams{Slug: "zap", Name: "Zap", Integration: "evo", InstanceID: "i1", Token: "t", Kinds: []string{"message"}}); err != nil {
		t.Fatal(err)
	}
	message, err := q.CreateEvent(ctx, db.CreateEventParams{
		EventType: "whatsapp.zap.message", Source: "whatsapp:zap",
		Context: `{"chat":"5511988887777@s.whatsapp.net","event":"Message","from_me":false,"group":false,"name":"Bia","text":"faz o vídeo"}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	// The result of a command started for that message: the turn about it
	// follows from the message only through it.
	if _, err := q.CreateEvent(ctx, db.CreateEventParams{
		EventType: "ssh.hermes.result", Source: "ssh:hermes", Context: "{}", Agents: []string{"ana"}, ParentIds: []string{message},
	}); err != nil {
		t.Fatal(err)
	}
	turn1(t, r, "ana")
	got := results(t, fake.Requests()[1].Messages)
	if len(got) != 5 || !strings.HasPrefix(got[0], "ok, created event ") ||
		got[1] != `error: there is no WhatsApp number "nope" here, so nothing was created or sent` ||
		got[2] != "error: whatsapp.zap.enviar is what zap tells, not for an agent to create; to send, emit whatsapp.zap.send. Nothing was created." ||
		!strings.HasPrefix(got[3], "error: whatsapp.zap.message is what zap tells") || !strings.HasPrefix(got[4], "ok, created event ") {
		t.Errorf("after a result: %q", got)
	}

	tell(t, q, "ana", "warn the team")
	turn1(t, r, "ana")
	got = results(t, fake.Requests()[3].Messages)
	if len(got) != 8 || !strings.HasPrefix(got[5], "error: it answers no message of this number: say whom it goes to") ||
		!strings.HasSuffix(got[5], "Nothing was created or sent.") || !strings.HasPrefix(got[6], "ok, created event ") ||
		!strings.HasPrefix(got[7], "error: send a file or a url, not both.") {
		t.Errorf("with no message to answer: %q", got)
	}
	sent, err := q.ListEvents(ctx, db.ListEventsParams{EventTypes: []string{"whatsapp.zap.send"}, MaxEvents: 10})
	if err != nil || len(sent) != 2 {
		t.Fatalf("sends = %d, %v; want the two that can go", len(sent), err)
	}
}

// A session summed up in the middle of a turn goes on with what Nexus itself
// recorded of the turn: what went out, and the last calls word for word.
func TestRecap(t *testing.T) {
	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Calls(
			llm.Call("emit", map[string]any{"event_type": "chat", "context": "on it,\nwait"}),
			llm.Call("fs_write", map[string]string{"path": "files/render.py", "content": "start " + strings.Repeat("x", 3000) + " nohup render &"}),
		),
		llm.Text(""), // lost with the request that doesn't fit
		llm.Text("what matters"),
		llm.Text(""),
	}}
	r, q, _ := setup(t, fake)
	r.Files = &files.Memory{}
	fake.OnChat = func() {
		fake.Err = nil
		if len(fake.Requests()) == 2 {
			fake.Err = &llm.StatusError{Status: "400 Bad Request", Code: 400, Body: "This model's maximum context length is 131072 tokens."}
		}
	}
	addAgent(t, q, "ana")
	tell(t, q, "ana", "render it")
	turn1(t, r, "ana")
	reqs := fake.Requests()
	if len(reqs) != 4 {
		t.Fatalf("%d requests; want 4", len(reqs))
	}
	var first struct{ Content string }
	json.Unmarshal(reqs[3].Messages[1], &first)
	recap, rest, _ := strings.Cut(first.Content, "[Nexus] You are in the middle of a turn")
	for _, want := range []string{
		"Your summary of your earlier session:\n\nwhat matters\n\n[Nexus] What Nexus recorded of this turn, whatever your summary says:\n",
		"Events you already created in this turn, which went out: don't create them again.\n- ",
		" chat: on it, wait\n",
		"Your last calls before the summary, a moment ago, word for word",
		`- emit {"context":"on it,\nwait","event_type":"chat"}` + "\n  -> ok, created event ",
		`- fs_write {"content":"start xxx`,
		"characters left out) … ",
		`nohup render &","path":"files/render.py"}` + "\n  -> ok, version ",
	} {
		if !strings.Contains(recap, want) {
			t.Errorf("the recap lacks %q:\n%s", want, recap)
		}
	}
	if strings.Contains(recap, "in the background") || !strings.Contains(rest, `"context":"render it"`) || len(recap) > 3000 {
		t.Errorf("recap of %d bytes: %s\nthen: %s", len(recap), recap, rest)
	}
}

// An Instagram account that is on is how an agent can answer there.
func TestPreambleInstagram(t *testing.T) {
	p := Preamble(nil, nil, []db.Instagram{{Slug: "loja", Name: "Loja", Username: "lumen.store"}}, nil, nil, nil, nil, "", "", "", "en")
	if !strings.Contains(p, "- Send on Instagram as @lumen.store: emit with event_type instagram.loja.send.") ||
		!strings.Contains(p, "instagram.loja.send_failed") || !strings.Contains(p, `"private": true`) {
		t.Errorf("the preamble: %s", p)
	}
}

// An inbox of Chatwoot that is on is how an agent serves its customers.
func TestPreambleChatwoot(t *testing.T) {
	p := Preamble(nil, nil, nil, []db.Chatwoot{{Slug: "site", Name: "Site", BotName: "Lia"}}, nil, nil, nil, "", "", "", "en")
	for _, want := range []string{"- Serve customers in Site, an inbox of Chatwoot, where they see you as Lia:", "event_type chatwoot.site.send.",
		"chatwoot.site.returned", "/api/chatwoots/site/call", `"status": "open"`, "chatwoot.site.send_failed"} {
		if !strings.Contains(p, want) {
			t.Errorf("no %q in the preamble: %s", want, p)
		}
	}
}
