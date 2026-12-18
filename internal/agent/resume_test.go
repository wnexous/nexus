package agent

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"nexus/internal/db"
	"nexus/internal/llm"
)

// From the crash review of the journal: the dangling call is not the first of its message.
func TestResumeKeepsEachCallsKey(t *testing.T) {
	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Calls(llm.Call("emit", map[string]any{"event_type": "x", "context": "one"}),
			llm.Call("emit", map[string]any{"event_type": "x", "context": "two"}),
			llm.Call("nexus_api", map[string]any{"method": "GET", "path": "/api/crons"}),
			llm.Call("emit", map[string]any{"event_type": "x", "context": "three"})),
		llm.Text(""),
	}}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	send(t, q, "ana", "hi")
	runCtx, stop := context.WithCancel(ctx)
	r.API = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { stop() })
	if again, err := r.Turn(runCtx, "ana"); again || !errors.Is(err, context.Canceled) {
		t.Fatalf("Turn = %v, %v", again, err)
	}
	for _, e := range created(t, pool, "ana") {
		var dedupe string
		pool.QueryRow(ctx, "SELECT dedupe FROM events WHERE id = $1", e.ID).Scan(&dedupe)
		t.Logf("before the restart: %s %q dedupe=%s", e.ID, e.Context, dedupe)
	}
	r = &Runner{Pool: pool, Connect: r.Connect, API: r.API}
	turn1(t, r, "ana")
	for _, e := range created(t, pool, "ana") {
		var dedupe string
		pool.QueryRow(ctx, "SELECT dedupe FROM events WHERE id = $1", e.ID).Scan(&dedupe)
		t.Logf("after the restart: %s %q dedupe=%s", e.ID, e.Context, dedupe)
	}
	reqs := fake.Requests()
	t.Logf("results the model saw: %q", results(t, reqs[1].Messages[3:]))
	if n := len(created(t, pool, "ana")); n != 3 {
		t.Errorf("created %d events, want 3 (one, two, three)", n)
	}
}

// From the crash review of the journal: a session from before this commit numbers its messages from 0.
func TestResumeInAnOldSession(t *testing.T) {
	for _, first := range []int{1, 0} {
		t.Run(fmt.Sprintf("session numbered from %d", first), func(t *testing.T) {
			fake := &llm.Fake{Replies: []llm.Reply{llm.Calls(llm.Call("emit", map[string]any{"event_type": "x", "context": "once"})), llm.Text("")}}
			r, q, pool := setup(t, fake)
			addAgent(t, q, "ana")
			// An earlier turn of the session, saved as the code before did or as it does now.
			s, err := q.CreateSession(ctx, db.CreateSessionParams{AgentSlug: "ana", System: "s", Tools: "[]", ProviderSlug: "fake", Model: "m1", Effort: "low"})
			if err != nil {
				t.Fatal(err)
			}
			for i, m := range []string{string(llm.User("earlier")), string(llm.Text("ok").Raw)} {
				if err := q.AddMessage(ctx, db.AddMessageParams{SessionID: s.ID, Seq: int32(first + i), Body: m}); err != nil {
					t.Fatal(err)
				}
			}
			send(t, q, "ana", "hi")
			runCtx, stop := context.WithCancel(ctx)
			fake.OnChat = func() {
				if len(fake.Requests()) == 2 {
					stop()
				}
			}
			if again, err := r.Turn(runCtx, "ana"); again || !errors.Is(err, context.Canceled) {
				t.Fatalf("Turn = %v, %v", again, err)
			}
			// The process died after the emit was committed and before its result was: the result is not there.
			tag, err := pool.Exec(ctx, `DELETE FROM session_messages WHERE body LIKE '%"role":"tool"%'`)
			if err != nil || tag.RowsAffected() != 1 {
				t.Fatal(tag, err)
			}
			fake.OnChat = nil
			turn1(t, r, "ana")
			var keys []string
			rows, _ := pool.Query(ctx, "SELECT dedupe FROM events WHERE source = 'agent:ana' ORDER BY seq")
			for rows.Next() {
				var k string
				rows.Scan(&k)
				keys = append(keys, k)
			}
			t.Logf("events created by the one emit: %d, keys %v", len(keys), keys)
			if len(keys) != 1 {
				t.Errorf("the emit created %d events, want 1", len(keys))
			}
		})
	}
}

// From the crash review of the journal: the provider is out for longer than four waits.
func TestLongOutage(t *testing.T) {
	waits := llm.RetryWaits
	llm.RetryWaits = []time.Duration{time.Millisecond}
	t.Cleanup(func() { llm.RetryWaits = waits })
	fake := &llm.Fake{Replies: []llm.Reply{say("x", "on it")}}
	r, q, pool := setup(t, fake)
	fake.OnChat = func() {
		if len(fake.Requests()) == 2 {
			fake.Err = &llm.StatusError{Status: "502 Bad Gateway", Code: 502, Body: "unavailable"}
		}
	}
	addAgent(t, q, "ana")
	e := send(t, q, "ana", "edit the video")
	for i := range 6 {
		again, err := r.Turn(ctx, "ana")
		status, reason := lastTurn(t, pool, "ana")
		var stalled, waited int
		pool.QueryRow(ctx, "SELECT stalled, waits FROM turns").Scan(&stalled, &waited)
		t.Logf("try %d: again=%v err=%v turn=%s stalled=%d waits=%d reason=%.60s", i, again, err, status, stalled, waited, reason)
		if status != "waiting" {
			t.Errorf("after %d waits the turn is %s (%s), want it still waiting; delivery %+v", i, status, reason, deliveryOf(t, get(t, q, e.ID), "ana"))
			break
		}
		pool.Exec(ctx, "UPDATE turns SET retry_at = now()")
	}
	t.Logf("messages saved: %d", len(saved(t, pool)))
}

// From the crash review of the journal: an agent that listens to the notices fails in a way that does not pass.
func TestNoticesDontLoop(t *testing.T) {
	for _, pattern := range []string{"nexus.agent.*", "*"} {
		t.Run(pattern, func(t *testing.T) {
			fake := &llm.Fake{Err: &llm.StatusError{Status: "401 Unauthorized", Code: 401, Body: "invalid api key"}}
			r, q, pool := setup(t, fake)
			addAgent(t, q, "ana", pattern)
			send(t, q, "ana", "hi")
			n := 0
			for ; n < 50; n++ {
				if again, err := r.Turn(ctx, "ana"); !again || err != nil {
					break
				}
			}
			var turns int
			pool.QueryRow(ctx, "SELECT count(*) FROM turns").Scan(&turns)
			t.Logf("one event: %d turns, %d model calls, %d notices; stopped by itself: %v", turns, len(fake.Requests()), len(noticed(t, pool)), n < 50)
			if n == 50 {
				t.Errorf("still failing and starting turns after 50")
			}
		})
	}
}

// From the crash review of the journal: the owner gives again an event that the open turn had set aside.
func TestRetryWhileSetAside(t *testing.T) {
	fake := &llm.Fake{}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	e := send(t, q, "ana", "pay the invoice")
	fake.Replies = []llm.Reply{
		llm.Calls(llm.Call("pending", map[string]any{"event_id": e.ID, "reason": "waiting for the bank"})),
		llm.Text(""),
	}
	fake.OnChat = func() {
		if len(fake.Requests()) == 2 {
			t.Logf("during the turn, after pending: %+v", deliveryOf(t, get(t, q, e.ID), "ana"))
			if n, err := q.RetryDelivery(ctx, db.RetryDeliveryParams{EventID: e.ID, Agent: "ana"}); n != 1 || err != nil {
				t.Error(n, err)
			}
		}
	}
	turn1(t, r, "ana")
	d := deliveryOf(t, get(t, q, e.ID), "ana")
	t.Logf("after the turn: %+v; model calls %d", d, len(fake.Requests()))
	if d.Status != "new" {
		t.Errorf("delivery %+v; want the event new again, not done unread", d)
	}
	turn1(t, r, "ana") // it is read again
	if d := deliveryOf(t, get(t, q, e.ID), "ana"); d.Status != "done" || len(fake.Requests()) != 3 {
		t.Errorf("after the next turn: %+v, %d model calls", d, len(fake.Requests()))
	}
	_ = pool
}

// From the crash review of the journal: nothing counts a turn that can't even begin.
func TestCannotBegin(t *testing.T) {
	fake := &llm.Fake{Replies: []llm.Reply{say("x", "one")}}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	e := send(t, q, "ana", "hi")
	connect := r.Connect
	r.Connect = func(db.Provider, int64) (llm.Client, error) { return nil, errors.New("unknown kind of provider") }
	for range 10 {
		r.Turn(ctx, "ana")
	}
	var turns int
	pool.QueryRow(ctx, "SELECT count(*) FROM turns").Scan(&turns)
	// It is tried again later and later, and a person is told once.
	if d := deliveryOf(t, get(t, q, e.ID), "ana"); turns != 0 || d.Status != "new" || d.Attempts != 1 || d.Reason != "unknown kind of provider" || len(noticed(t, pool)) != 1 {
		t.Errorf("new events, 10 tries: %d turns, delivery %+v, notices %q", turns, d, noticed(t, pool))
	}
	if _, err := pool.Exec(ctx, "UPDATE event_deliveries SET retry_at = NULL"); err != nil {
		t.Fatal(err)
	}

	// Now with an open turn.
	r.Connect = connect
	runCtx, stop := context.WithCancel(ctx)
	fake.OnChat = stop
	r.Turn(runCtx, "ana")
	r.Connect = func(db.Provider, int64) (llm.Client, error) { return nil, errors.New("unknown kind of provider") }
	q.StopTurn(ctx, db.StopTurnParams{Agent: "ana", By: "joao"})
	var err error
	for range 10 {
		_, err = r.Turn(ctx, "ana")
	}
	status, _ := lastTurn(t, pool, "ana")
	var stalled int
	var stopBy *string
	pool.QueryRow(ctx, "SELECT stalled, stop FROM turns").Scan(&stalled, &stopBy)
	later := send(t, q, "ana", "urgent")
	slugs, _ := q.AgentsWithEvents(ctx)
	t.Logf("open turn, 10 tries and a stop: err=%v turn=%s stalled=%d stop=%v delivery=%+v later=%+v notices=%q dispatch still finds %v",
		err, status, stalled, *stopBy, deliveryOf(t, get(t, q, e.ID), "ana"), deliveryOf(t, get(t, q, later.ID), "ana"), noticed(t, pool), slugs)
	if status != "stopped" {
		t.Errorf("the turn is %s after 10 tries and a stop", status)
	}

	// An open turn that can't be set up is tried a few times, a minute apart, and then fails.
	r.Connect = connect
	runCtx, stop = context.WithCancel(ctx)
	fake.OnChat = stop
	r.Turn(runCtx, "ana") // takes "urgent", and stops in the model call
	fake.OnChat = nil
	r.Connect = func(db.Provider, int64) (llm.Client, error) { return nil, errors.New("unknown kind of provider") }
	for range maxStalled + 1 {
		if _, err := pool.Exec(ctx, "UPDATE turns SET retry_at = now() WHERE status = 'waiting'"); err != nil {
			t.Fatal(err)
		}
		r.Turn(ctx, "ana")
	}
	if status, reason := lastTurn(t, pool, "ana"); status != "failed" || reason != "unknown kind of provider" {
		t.Errorf("the turn is %s (%s) after %d tries", status, reason, maxStalled+1)
	}
	if d := deliveryOf(t, get(t, q, later.ID), "ana"); d.Status != "pending" {
		t.Errorf("its event: %+v", d)
	}
}

// From the crash review of the journal: stop is asked while the provider is out.
func TestStopWhileOut(t *testing.T) {
	waits := llm.RetryWaits
	llm.RetryWaits = []time.Duration{time.Millisecond}
	t.Cleanup(func() { llm.RetryWaits = waits })
	fake := &llm.Fake{Err: &llm.StatusError{Status: "502 Bad Gateway", Code: 502, Body: "unavailable"}}
	r, q, pool := setup(t, fake)
	addAgent(t, q, "ana")
	send(t, q, "ana", "hi")
	fake.OnChat = func() {
		if len(fake.Requests()) == 1 {
			q.StopTurn(ctx, db.StopTurnParams{Agent: "ana", By: "joao"})
		}
	}
	r.Turn(ctx, "ana")
	var status string
	var wait time.Duration
	var stopBy *string
	pool.QueryRow(ctx, "SELECT status, retry_at - now(), stop FROM turns").Scan(&status, &wait, &stopBy)
	t.Logf("turn %s, stop asked by %s, taken up again in %s", status, *stopBy, wait.Round(time.Second))
	if wait > time.Minute {
		t.Errorf("a stopped turn waits %s to stop", wait.Round(time.Second))
	}
}

// From the crash review of the journal: the request for a summary after a user message.
func TestSummaryRoles(t *testing.T) {
	fake := &llm.Fake{Replies: []llm.Reply{llm.Text(""), llm.Text("what matters"), say("x", "went on")}}
	r, q, _ := setup(t, fake)
	fake.OnChat = func() {
		fake.Err = nil
		if len(fake.Requests()) == 1 {
			fake.Err = &llm.StatusError{Status: "400 Bad Request", Code: 400, Body: "This model's maximum context length is 131072 tokens."}
		}
	}
	addAgent(t, q, "ana")
	send(t, q, "ana", "hi")
	turn1(t, r, "ana")
	var roles []string
	for _, m := range fake.Requests()[1].Messages {
		roles = append(roles, strings.SplitN(strings.TrimPrefix(string(m), `{"content":`), `"role":"`, 2)[1][:4])
	}
	t.Logf("the summary request's roles: %v", roles)
	if n := len(roles); roles[n-1] == "user" && roles[n-2] == "user" {
		t.Errorf("two user messages in a row go to the provider")
	}
}
