package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"nexus/internal/db"
	"nexus/internal/engine/claude"
	"nexus/internal/llm"
)

// fakeMotor plays the Claude Agent SDK: each run follows play, which says
// what the SDK says and reads what Nexus says to it.
type fakeMotor struct {
	t    *testing.T
	play func(n int, r *fakeRun) // n counts the runs, from 0
	down bool

	mu     sync.Mutex
	starts []claude.Start
	wg     sync.WaitGroup
}

func (m *fakeMotor) Health(context.Context) (claude.Versions, error) {
	return claude.Versions{SDK: "0.0.1", Claude: "2.1.346"}, nil
}

func (m *fakeMotor) SignIn(context.Context, string, string) (claude.SignInCode, error) {
	return claude.SignInCode{}, nil
}
func (m *fakeMotor) PasteCode(context.Context, string, string, string) (claude.Account, error) {
	return claude.Account{}, nil
}
func (m *fakeMotor) Account(context.Context, string, string) (claude.Account, error) {
	return claude.Account{}, nil
}
func (m *fakeMotor) Limits(context.Context, string, string) (claude.Plan, error) {
	return claude.Plan{}, nil
}
func (m *fakeMotor) SignOut(context.Context, string, string) error { return nil }

func (m *fakeMotor) Models(context.Context, string, string) ([]claude.Model, error) {
	return []claude.Model{{ID: "gpt-6.2-sol", Name: "GPT-6.2-Sol", Default: true, Efforts: []string{"low", "high"}}}, nil
}

func (m *fakeMotor) Run(_ context.Context, start claude.Start, _ claude.Shell) (SDKRun, error) {
	if m.down {
		return nil, fmt.Errorf("%w: connection refused", claude.ErrDown)
	}
	m.mu.Lock()
	n := len(m.starts)
	m.starts = append(m.starts, start)
	m.mu.Unlock()
	r := &fakeRun{t: m.t, out: make(chan claude.Frame, 64), in: make(chan any, 64), closed: make(chan struct{})}
	m.wg.Go(func() {
		defer close(r.out)
		m.play(n, r)
	})
	return r, nil
}

// started returns what each run began with, once all are over.
func (m *fakeMotor) started() []claude.Start {
	m.wg.Wait()
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.starts)
}

type (
	saidText  struct{ text string }
	gotResult struct {
		id     int
		text   string
		images []claude.Image
		failed bool
	}
	interrupted struct{}
	endOfRun    struct{}
)

type fakeRun struct {
	t      *testing.T
	out    chan claude.Frame
	in     chan any
	closed chan struct{}
	once   sync.Once
	err    error  // what Next answers when the play is over
	id     string // the SDK's session, S1 if not said
}

func (r *fakeRun) session() string {
	if r.id == "" {
		return "S1"
	}
	return r.id
}

func (r *fakeRun) Next(ctx context.Context) (claude.Frame, error) {
	select {
	case f, ok := <-r.out:
		if !ok {
			if r.err != nil {
				return claude.Frame{}, r.err
			}
			return claude.Frame{}, fmt.Errorf("%w: the run was cut", claude.ErrDown)
		}
		return f, nil
	case <-ctx.Done():
		return claude.Frame{}, ctx.Err()
	}
}

func (r *fakeRun) tell(v any) error {
	select {
	case r.in <- v:
		return nil
	case <-r.closed:
		return errors.New("closed")
	}
}

func (r *fakeRun) Say(_ context.Context, text string, _ []claude.Image) error {
	return r.tell(saidText{text})
}

func (r *fakeRun) Result(_ context.Context, id int, text string, images []claude.Image, failed bool) error {
	return r.tell(gotResult{id, text, images, failed})
}
func (r *fakeRun) Interrupt(context.Context) error { return r.tell(interrupted{}) }
func (r *fakeRun) End(context.Context) error       { return r.tell(endOfRun{}) }
func (r *fakeRun) Close()                          { r.once.Do(func() { close(r.closed) }) }

// next is what Nexus says next to the run; nil if it says nothing in time.
func (r *fakeRun) next() any {
	select {
	case v := <-r.in:
		return v
	case <-r.closed:
		return nil
	case <-time.After(10 * time.Second):
		r.t.Error("Nexus said nothing to the run in 10 seconds")
		return nil
	}
}

// heard is the text Nexus says next, which must be a text.
func (r *fakeRun) heard() string {
	v := r.next()
	s, ok := v.(saidText)
	if !ok {
		r.t.Errorf("Nexus said %#v to the run, want a text", v)
	}
	return s.text
}

// answered is the result Nexus gives next, which must be one.
func (r *fakeRun) answered() gotResult {
	v := r.next()
	g, ok := v.(gotResult)
	if !ok {
		r.t.Errorf("Nexus said %#v to the run, want a result", v)
	}
	return g
}

func (r *fakeRun) message(v any) { r.out <- claude.Frame{Type: "message", Message: llm.JSON(v)} }

type object = map[string]any

func textBlock(s string) object { return object{"type": "text", "text": s} }
func useBlock(id, name string, input object) object {
	return object{"type": "tool_use", "id": id, "name": name, "input": input}
}

// assistant says a piece of a call to the model.
func (r *fakeRun) assistant(id string, blocks ...object) {
	r.message(object{"type": "assistant", "session_id": r.session(), "parent_tool_use_id": nil, "message": object{
		"id": id, "role": "assistant", "content": blocks,
		"usage": object{"input_tokens": 10, "output_tokens": 7, "cache_read_input_tokens": 100, "cache_creation_input_tokens": 5},
	}})
}

// call asks Nexus to run one of its tools, as the SDK does, and returns
// what Nexus answers.
func (r *fakeRun) call(n int, use, name string, input object) gotResult {
	f := claude.Frame{Type: "call", ID: n, Name: name, Input: llm.JSON(input)}
	if use != "" {
		f.Meta = llm.JSON(object{"claudecode/toolUseId": use})
	}
	r.out <- f
	return r.answered()
}

// result says the model has nothing more to do, and returns what Nexus
// does about it: a text if it has something to ask, or ended.
func (r *fakeRun) result(text string) any {
	r.message(object{"type": "result", "subtype": "success", "is_error": false, "session_id": r.session(), "result": text})
	return r.next()
}

// onSDK gives the runner the fake motor, and an agent on an engine of the
// SDK, on a Claude plan.
func onSDK(t *testing.T, play func(n int, r *fakeRun)) (*Runner, *db.Queries, *pgxpool.Pool, *fakeMotor) {
	r, q, pool := setup(t, &llm.Fake{})
	motor := &fakeMotor{t: t, play: play}
	r.Motor = motor
	token := "plan-token"
	if err := q.CreateProvider(ctx, db.CreateProviderParams{Slug: "plano", Kind: "claude", Name: "Plano", ApiKey: &token}); err != nil {
		t.Fatal(err)
	}
	_, err := q.CreateEngine(ctx, db.CreateEngineParams{Slug: "sdk", Kind: "claude", Name: "SDK", ProviderSlug: "plano", Model: "opus", Effort: "high"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = q.CreateAgent(ctx, db.CreateAgentParams{Slug: "ana", Name: "Ana", Prompt: "You are ana.", EngineSlug: "sdk"})
	if err != nil {
		t.Fatal(err)
	}
	return r, q, pool, motor
}

// journal is what a turn's page shows: each message's role, its text or
// calls, a line each.
func journal(t *testing.T, pool *pgxpool.Pool) (out []string) {
	t.Helper()
	rows, err := pool.Query(ctx, "SELECT body, coalesce(tokens_in, -1), coalesce(tokens_cached, -1) FROM session_messages ORDER BY session_id, seq")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var body string
		var in, cached int
		if err := rows.Scan(&body, &in, &cached); err != nil {
			t.Fatal(err)
		}
		var m struct {
			Role      string         `json:"role"`
			Content   string         `json:"content"`
			ToolCalls []llm.ToolCall `json:"tool_calls"`
		}
		json.Unmarshal([]byte(body), &m)
		line := m.Role + ": " + strings.SplitN(m.Content, "\n", 2)[0]
		for _, c := range m.ToolCalls {
			line += " [" + c.Function.Name + " " + c.ID + "]"
		}
		if in >= 0 {
			line += fmt.Sprintf(" (%d tokens, %d cached)", in, cached)
		}
		out = append(out, line)
	}
	return out
}

// A turn on the SDK: Nexus says what arrived, runs the calls of its tools
// with its own journal, keeps what was said and done, and ends the turn when
// the model does; the next turn goes on with the SDK's conversation.
func TestDrive(t *testing.T) {
	var opening, second string
	r, q, pool, motor := onSDK(t, func(n int, run *fakeRun) {
		if n == 1 {
			second = run.heard()
			run.assistant("m3", textBlock("nothing to add"))
			run.result("nothing to add")
			return
		}
		opening = run.heard()
		run.message(object{"type": "system", "subtype": "init", "session_id": "S1"})
		run.assistant("m1", object{"type": "thinking", "thinking": "hm"})
		run.assistant("m1", textBlock("I answer."))
		run.assistant("m1", useBlock("tu1", "mcp__nexus__emit", object{"event_type": "chat", "context": "olá"}))
		if got := run.call(1, "tu1", "emit", object{"event_type": "chat", "context": "olá"}); !strings.HasPrefix(got.text, "ok, created event ") || got.failed {
			t.Errorf("emit answered %+v", got)
		}
		// What the SDK itself says of that result is not kept twice.
		run.message(object{"type": "user", "session_id": "S1", "parent_tool_use_id": nil, "message": object{"role": "user", "content": []object{
			{"type": "tool_result", "tool_use_id": "tu1", "content": "ok"}}}})
		// One of Claude Code's own tools, which ran where the agent works.
		// A call that begins with its reasoning counts as any other.
		run.assistant("m2", object{"type": "thinking", "thinking": "hm"})
		run.assistant("m2", useBlock("tu2", "Bash", object{"command": "ls"}))
		run.message(object{"type": "user", "session_id": "S1", "parent_tool_use_id": nil, "message": object{"role": "user", "content": []object{
			{"type": "tool_result", "tool_use_id": "tu2", "content": []object{textBlock("a.txt"), textBlock("b.txt")}}}}})
		// What a subagent says to itself is not the agent's.
		run.message(object{"type": "assistant", "session_id": "S1", "parent_tool_use_id": "tu9", "message": object{"id": "x", "content": []object{textBlock("inner")}}})
		run.assistant("m4", textBlock("done"))
		if got := run.result("done"); got != (endOfRun{}) {
			t.Errorf("after the result Nexus said %#v, want the end", got)
		}
	})
	asked := send(t, q, "ana", "oi")
	turn1(t, r, "ana")
	starts := motor.started()
	if len(starts) != 1 {
		t.Fatalf("%d runs, want 1", len(starts))
	}
	s := starts[0]
	if s.Agent != "ana" || s.Model != "opus" || s.Effort != "high" || s.Resume != "" || s.Place != nil ||
		len(s.Auth) != 1 || s.Auth["CLAUDE_CODE_OAUTH_TOKEN"] != "plan-token" {
		t.Errorf("the run began with %+v", s)
	}
	names := []string{}
	for _, tool := range s.Tools {
		names = append(names, tool.Name)
		if tool.Description == "" || !json.Valid(tool.Schema) || !strings.Contains(string(tool.Schema), `"type":"object"`) {
			t.Errorf("the tool %s went as %+v", tool.Name, tool)
		}
	}
	if !slices.Contains(names, "emit") || !slices.Contains(names, "fs_see") || slices.Contains(names, "fs_look") || slices.Contains(names, "ssh") {
		t.Errorf("tools = %v", names)
	}
	if !strings.HasPrefix(s.System, "# Nexus\n") || !strings.Contains(s.System, "call mcp__nexus__emit") || !strings.Contains(s.System, "You are ana.") ||
		strings.Contains(s.System, "Claude Code's own tools") {
		t.Errorf("the system prompt: %s", s.System)
	}
	if !strings.Contains(opening, "New events:") || !strings.Contains(opening, asked.ID) {
		t.Errorf("the opening: %s", opening)
	}

	if status, reason := lastTurn(t, pool, "ana"); status != "done" {
		t.Errorf("the turn is %s (%s)", status, reason)
	}
	var calls int
	var kind, session string
	err := pool.QueryRow(ctx, "SELECT t.calls, s.engine_kind, s.engine_session FROM turns t JOIN agent_sessions s ON s.id = t.session_id").Scan(&calls, &kind, &session)
	if err != nil || calls != 3 || kind != "claude" || session != "S1" {
		t.Errorf("calls = %d, kind = %s, session = %s, %v; want 3 calls to the model, on claude, in S1", calls, kind, session, err)
	}
	if out := created(t, pool, "ana"); len(out) != 1 || out[0].Context != "olá" || out[0].EventType != "chat" {
		t.Errorf("created = %+v", out)
	}
	if d := deliveryOf(t, get(t, q, asked.ID), "ana"); d.Status != "done" {
		t.Errorf("the event is %+v", d)
	}
	got := journal(t, pool)
	got[0] = strings.SplitN(got[0], " ", 2)[0]
	want := []string{
		"user:",
		"assistant: I answer. (115 tokens, 100 cached)",
		"assistant:  [emit tu1]",
		"tool: ok, created event " + created(t, pool, "ana")[0].ID,
		"assistant:  [Bash tu2] (115 tokens, 100 cached)",
		"tool: a.txt",
		"assistant: done (115 tokens, 100 cached)",
	}
	if !slices.Equal(got, want) {
		t.Errorf("the journal:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// The next turn goes on with the conversation the SDK keeps.
	tell(t, q, "ana", "and now?")
	turn1(t, r, "ana")
	starts = motor.started()
	if len(starts) != 2 || starts[1].Resume != "S1" || !strings.Contains(second, "and now?") {
		t.Errorf("the second run: %+v, told %q", starts, second)
	}
}

// What a call creates, it creates once, whatever order the SDK tells things
// in; and a person who got no answer is asked about, once.
func TestDriveNudgeAndOrder(t *testing.T) {
	var note string
	r, q, pool, _ := onSDK(t, func(_ int, run *fakeRun) {
		run.heard()
		run.assistant("m1", textBlock("Hello there!"))
		note, _ = func() (string, bool) { s, ok := run.result("Hello there!").(saidText); return s.text, ok }()
		// The call reaches Nexus before the message that made it.
		input := object{"event_type": "chat", "context": "Hello there!"}
		run.out <- claude.Frame{Type: "call", ID: 7, Name: "emit", Input: llm.JSON(input)}
		run.assistant("m2", useBlock("tu1", "mcp__nexus__emit", input))
		if got := run.answered(); got.id != 7 || !strings.HasPrefix(got.text, "ok, created event ") {
			t.Errorf("the call that came early answered %+v", got)
		}
		run.assistant("m3", textBlock("ok"))
		if got := run.result("ok"); got != (endOfRun{}) {
			t.Errorf("asked twice: %#v", got)
		}
	})
	send(t, q, "ana", "oi")
	turn1(t, r, "ana")
	if !strings.HasPrefix(note, nudged) || !strings.Contains(note, `"Hello there!"`) {
		t.Errorf("the note: %q", note)
	}
	if out := created(t, pool, "ana"); len(out) != 1 || out[0].Context != "Hello there!" {
		t.Errorf("created = %+v", out)
	}
	if status, reason := lastTurn(t, pool, "ana"); status != "done" {
		t.Errorf("the turn is %s (%s)", status, reason)
	}
}

// A turn told to stop interrupts the SDK and ends as stopped; a motor that
// is out makes the turn wait, and it goes on later.
// What a plan says of its limits is kept as it comes, and fails no turn.
func TestDriveLimits(t *testing.T) {
	soon := time.Now().Add(time.Hour).Unix()
	part := func(f float64) *float64 { return &f }
	r, q, _, _ := onSDK(t, func(_ int, run *fakeRun) {
		run.heard()
		for _, limits := range [][]claude.Limit{
			{{Name: "five_hour", Used: part(0.42), ResetsAt: soon}, {Name: "seven_day", Used: part(0.9), ResetsAt: soon}, {}},
			// Told again without the part used: the same limit keeps it, one that started over doesn't.
			{{Name: "five_hour", Status: "allowed", ResetsAt: soon + 1}, {Name: "seven_day", Status: "allowed_warning", ResetsAt: soon + 7*86400}},
			{{Name: "model:Fable", Status: "rejected"}},
		} {
			run.out <- claude.Frame{Type: "limits", Limits: limits}
		}
		run.assistant("m1", useBlock("tu1", "mcp__nexus__emit", object{"event_type": "chat", "context": "oi"}))
		run.call(1, "tu1", "emit", object{"event_type": "chat", "context": "oi"})
		run.assistant("m2", textBlock("ok"))
		// The calls told 14 written, before they ended; the turn tells all.
		run.message(object{"type": "result", "subtype": "success", "session_id": "S1", "result": "ok", "usage": object{"output_tokens": 900}})
		run.next()
	})
	send(t, q, "ana", "oi")
	turn1(t, r, "ana")
	got, err := q.ListLimits(ctx)
	if err != nil || len(got) != 3 {
		t.Fatalf("limits: %+v, %v", got, err)
	}
	if l := got[0]; l.ProviderSlug != "plano" || l.Name != "five_hour" || l.Used == nil || *l.Used != 0.42 || l.Status != "allowed" || l.ResetsAt.Unix() != soon+1 {
		t.Errorf("five hours: %+v", l)
	}
	if l := got[1]; l.Name != "model:Fable" || l.Status != "rejected" || l.ResetsAt != nil {
		t.Errorf("a model's: %+v", l)
	}
	if l := got[2]; l.Name != "seven_day" || l.Used != nil || l.Status != "allowed_warning" {
		t.Errorf("a week that started over: %+v", l)
	}
	spent, err := q.Spent(ctx, time.Now().Add(-time.Hour))
	if err != nil || len(spent) != 1 {
		t.Fatalf("spent: %+v, %v", spent, err)
	}
	if s := spent[0]; s.Agent != "ana" || s.Provider != "plano" || s.Turns != 1 || s.Calls != 2 || s.Read != 230 || s.Cached != 200 || s.Written != 900 {
		t.Errorf("spent: %+v", s)
	}
}

func TestDriveStopAndDown(t *testing.T) {
	var pool *pgxpool.Pool
	r, q, pool, motor := onSDK(t, func(n int, run *fakeRun) {
		said := run.heard()
		if n == 1 {
			if !strings.Contains(said, `"context":"again"`) {
				t.Errorf("after the motor came back the agent was told: %s", said)
			}
			run.assistant("m9", textBlock("back"))
			run.result("back")
			return
		}
		run.assistant("m1", useBlock("tu1", "Bash", object{"command": "sleep 600"}))
		if _, err := pool.Exec(ctx, "UPDATE turns SET stop = 'joao' WHERE status = 'running'"); err != nil {
			t.Error(err)
		}
		if got := run.next(); got != (interrupted{}) {
			t.Errorf("a turn told to stop said %#v to the run, want an interrupt", got)
		}
		run.message(object{"type": "result", "subtype": "error_during_execution", "is_error": true, "session_id": "S1", "errors": []string{"interrupted"}})
	})
	e := send(t, q, "ana", "work")
	turn1(t, r, "ana")
	if status, reason := lastTurn(t, pool, "ana"); status != "stopped" || reason != "stopped by joao" {
		t.Errorf("the turn is %s (%s)", status, reason)
	}
	if d := deliveryOf(t, get(t, q, e.ID), "ana"); d.Status != "done" {
		t.Errorf("the event of a stopped turn is %+v", d)
	}

	motor.down = true
	tell(t, q, "ana", "again")
	if again, err := r.Turn(ctx, "ana"); again || err != nil {
		t.Fatalf("Turn = %v, %v; want it to wait", again, err)
	}
	if status, reason := lastTurn(t, pool, "ana"); status != "waiting" || !strings.Contains(reason, "can't be reached") {
		t.Errorf("with the motor out, the turn is %s (%s)", status, reason)
	}
	motor.down = false
	if _, err := pool.Exec(ctx, "UPDATE turns SET retry_at = now() WHERE status = 'waiting'"); err != nil {
		t.Fatal(err)
	}
	again, err := r.Turn(ctx, "ana")
	if status, reason := lastTurn(t, pool, "ana"); status != "done" || !again || err != nil {
		t.Errorf("after the motor came back, the turn is %s (%s): %v, %v", status, reason, again, err)
	}
}

// A conversation the SDK can't find any more starts again, told so; and an
// account that refuses fails the turn with words that say what to check.
func TestDriveLostSessionAndRefusal(t *testing.T) {
	var told string
	refuse := false
	r, q, pool, motor := onSDK(t, func(n int, run *fakeRun) {
		text := run.heard()
		switch {
		case refuse:
			run.message(object{"type": "assistant", "session_id": "S3", "parent_tool_use_id": nil, "error": "authentication_failed",
				"message": object{"id": "e1", "content": []object{textBlock("Invalid API key")}}})
		case n == 1:
			run.err = &claude.Failure{Text: "Claude Code process exited with code 1\nNo conversation found with session ID: S1"}
		default:
			if n == 2 {
				told = text
			}
			run.id = fmt.Sprintf("S%d", n+1)
			run.message(object{"type": "system", "subtype": "init", "session_id": run.id})
			run.assistant(fmt.Sprintf("m%d", n), textBlock("fine"))
			run.result("fine")
		}
	})
	tell(t, q, "ana", "first")
	turn1(t, r, "ana")
	tell(t, q, "ana", "second")
	turn1(t, r, "ana")
	starts := motor.started()
	if len(starts) != 3 || starts[1].Resume != "S1" || starts[2].Resume != "" {
		t.Fatalf("the runs resumed %v", starts)
	}
	if !strings.HasPrefix(told, nexus+"The conversation you had before could not be found") || !strings.Contains(told, "second") {
		t.Errorf("told %q", told)
	}
	var session string
	if err := pool.QueryRow(ctx, "SELECT engine_session FROM agent_sessions WHERE closed_at IS NULL").Scan(&session); err != nil || session != "S3" {
		t.Errorf("the session is %s, %v; want S3", session, err)
	}

	refuse = true
	tell(t, q, "ana", "third")
	turn1(t, r, "ana")
	if status, reason := lastTurn(t, pool, "ana"); status != "failed" || !strings.Contains(reason, "authentication_failed") || !strings.Contains(reason, "check the provider's token") {
		t.Errorf("with a refused account, the turn is %s (%s)", status, reason)
	}
}

// Claude Code keeps at the top what it was told when the conversation began:
// what Nexus says there that changed since is told in a message, once.
func TestDrivePromptChanged(t *testing.T) {
	var heard []string
	var mu sync.Mutex
	r, q, pool, motor := onSDK(t, func(n int, run *fakeRun) {
		text := run.heard()
		mu.Lock()
		heard = append(heard, text)
		mu.Unlock()
		run.message(object{"type": "system", "subtype": "init", "session_id": "S1"})
		run.assistant(fmt.Sprintf("m%d", n), textBlock("fine"))
		run.result("fine")
	})
	sum := func() string {
		var s string
		if err := pool.QueryRow(ctx, "SELECT engine_prompt FROM agent_sessions WHERE closed_at IS NULL").Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	tell(t, q, "ana", "first")
	turn1(t, r, "ana")
	first := sum()
	if len(first) != 64 {
		t.Fatalf("the conversation's prompt was kept as %q", first)
	}
	if _, err := pool.Exec(ctx, "UPDATE agents SET prompt = 'You are ana, and you write poems.' WHERE slug = 'ana'"); err != nil {
		t.Fatal(err)
	}
	tell(t, q, "ana", "second")
	turn1(t, r, "ana")
	tell(t, q, "ana", "third")
	turn1(t, r, "ana")
	starts := motor.started()
	if len(starts) != 3 || starts[1].Resume != "S1" || !strings.Contains(starts[1].System, "you write poems") {
		t.Fatalf("the runs: %+v", starts)
	}
	if strings.Contains(heard[0], "What Nexus tells you") {
		t.Errorf("a new conversation was told of a change: %s", heard[0])
	}
	if h := heard[1]; !strings.Contains(h, "second") || !strings.Contains(h, nexus+"What Nexus tells you at the start of this conversation changed") ||
		!strings.Contains(h, "You are ana, and you write poems.") || !strings.Contains(h, "# Nexus\n") ||
		strings.Contains(h, "# Your files") || strings.Contains(h, "The ones at the top of this conversation are the current ones") {
		t.Errorf("after the change the run was told: %s", h)
	}
	if strings.Contains(heard[2], "What Nexus tells you") || !strings.Contains(heard[2], "third") {
		t.Errorf("the turn after was told again: %s", heard[2])
	}
	if s := sum(); s == first || len(s) != 64 {
		t.Errorf("the prompt's sum is %q, before %q", s, first)
	}
	notes := 0
	for _, line := range journal(t, pool) {
		if strings.HasPrefix(line, "user: "+nexus+"What Nexus tells you") {
			notes++
		}
	}
	if notes != 1 {
		t.Errorf("the journal has %d notes of the change, want 1", notes)
	}
}

// An agent moved to an engine of another kind starts a new session: a
// conversation is its engine's.
func TestDriveAfterAnotherKind(t *testing.T) {
	r, q, pool, motor := onSDK(t, func(_ int, run *fakeRun) {
		run.heard()
		run.assistant("m1", textBlock("here"))
		run.result("here")
	})
	// It was on Nexus's own engine, and had a conversation there.
	nexusEngine, err := q.CreateEngine(ctx, db.CreateEngineParams{Slug: "own", Kind: "nexus", Name: "Own", ProviderSlug: "fake", Model: "m1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE agents SET engine_slug = $1", nexusEngine.Slug); err != nil {
		t.Fatal(err)
	}
	tell(t, q, "ana", "before")
	turn1(t, r, "ana")
	if _, err := pool.Exec(ctx, "UPDATE agents SET engine_slug = 'sdk'"); err != nil {
		t.Fatal(err)
	}
	tell(t, q, "ana", "after")
	turn1(t, r, "ana")
	if starts := motor.started(); len(starts) != 1 || starts[0].Resume != "" {
		t.Fatalf("the runs: %+v", starts)
	}
	rows, err := pool.Query(ctx, "SELECT engine_kind || ' ' || (closed_at IS NULL)::text FROM agent_sessions ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var s string
		rows.Scan(&s)
		got = append(got, s)
	}
	if want := []string{"nexus false", "claude true"}; !slices.Equal(got, want) {
		t.Errorf("sessions = %v, want %v", got, want)
	}
}

// An agent on Codex runs in the motor on OpenAI's key, in the home of its
// provider, and never where it works: there it has Nexus's tools for its
// servers. Its conversation is Codex's, and one that Codex lost starts again.
func TestDriveCodex(t *testing.T) {
	r, q, pool, motor := onSDK(t, func(n int, run *fakeRun) {
		run.id = "T1"
		run.heard()
		switch n {
		case 0:
			run.message(object{"type": "system", "subtype": "init", "session_id": "T1"})
			run.assistant("c1_item_0", textBlock("Vou avisar."))
			run.assistant("c1_item_1", useBlock("c1_item_1", "mcp__nexus__emit", object{"event_type": "chat", "context": "oi"}))
			// Codex's call carries no name of its own: it is the call of that tool that waits.
			run.out <- claude.Frame{Type: "call", ID: 1, Name: "emit", Input: llm.JSON(object{"event_type": "chat", "context": "oi"})}
			if got := run.answered(); got.id != 1 || !strings.HasPrefix(got.text, "ok, created event ") {
				t.Errorf("emit answered %+v", got)
			}
			run.message(object{"type": "user", "session_id": "T1", "parent_tool_use_id": nil, "message": object{"role": "user", "content": []object{
				{"type": "tool_result", "tool_use_id": "c1_item_1", "content": "ok"}}}})
			run.assistant("c1_item_2", textBlock("Pronto."))
			run.result("Pronto.")
		case 1:
			// Its conversation is gone from where Codex kept it.
			run.message(object{"type": "result", "subtype": "error_during_execution", "is_error": true, "session_id": "T1",
				"errors": []string{"Codex Exec exited with code 1: Error: thread/resume: thread/resume failed: no rollout found for thread id T1 (code -32600)"}})
		default:
			run.assistant("c1_item_0", textBlock("De novo."))
			run.result("De novo.")
		}
	})
	key := "sk-openai"
	if err := q.CreateProvider(ctx, db.CreateProviderParams{Slug: "oai", Kind: "openai", Name: "OpenAI", ApiKey: &key}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateEngine(ctx, db.CreateEngineParams{Slug: "cdx", Kind: "codex", Name: "Codex", ProviderSlug: "oai", Model: "gpt-6.2-sol", Effort: "high"}); err != nil {
		t.Fatal(err)
	}
	// It works somewhere: Codex stays in the motor all the same.
	if err := q.CreateConnection(ctx, db.CreateConnectionParams{Slug: "box", Kind: "ssh", Name: "Box", Config: []byte(`{"host":"h","port":22,"user":"u","auth":"key"}`), Info: []byte(`{}`), Secret: "k", AllAgents: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE agents SET engine_slug = 'cdx', environment_slug = 'box', workdir = '/srv/app'"); err != nil {
		t.Fatal(err)
	}
	send(t, q, "ana", "oi")
	turn1(t, r, "ana")
	tell(t, q, "ana", "de novo")
	turn1(t, r, "ana")
	starts := motor.started()
	if len(starts) != 3 {
		t.Fatalf("%d runs, want 3", len(starts))
	}
	s := starts[0]
	if s.Kind != "codex" || s.Home != "oai" || s.Model != "gpt-6.2-sol" || s.Effort != "high" || s.Resume != "" || s.Place != nil ||
		len(s.Auth) != 1 || s.Auth["CODEX_API_KEY"] != "sk-openai" {
		t.Errorf("the run began with %+v", s)
	}
	if !strings.Contains(s.System, "Your place of work is box") || !strings.Contains(s.System, "/srv/app") || strings.Contains(s.System, "Claude Code") {
		t.Errorf("the system says: %s", s.System)
	}
	if starts[1].Resume != "T1" || starts[2].Resume != "" {
		t.Errorf("the runs went on with %q, then %q", starts[1].Resume, starts[2].Resume)
	}
	if status, reason := lastTurn(t, pool, "ana"); status != "done" {
		t.Errorf("the turn is %s (%s)", status, reason)
	}
	if out := created(t, pool, "ana"); len(out) != 1 || out[0].Context != "oi" {
		t.Errorf("created = %+v", out)
	}
	var kind, session string
	if err := pool.QueryRow(ctx, "SELECT engine_kind, engine_session FROM agent_sessions WHERE closed_at IS NULL").Scan(&kind, &session); err != nil || kind != "codex" || session != "T1" {
		t.Errorf("the session is of kind %s, %q: %v", kind, session, err)
	}
}

// On a ChatGPT plan, Codex runs with no key from Nexus: the sign-in is in
// the motor, in the provider's home. A plan that isn't signed in runs nothing.
func TestDriveCodexOnAPlan(t *testing.T) {
	r, q, pool, motor := onSDK(t, func(_ int, run *fakeRun) {
		run.heard()
		run.assistant("c1_item_0", textBlock("Oi."))
		run.result("Oi.")
	})
	if err := q.CreateProvider(ctx, db.CreateProviderParams{Slug: "gpt", Kind: "chatgpt", Name: "ChatGPT"}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateEngine(ctx, db.CreateEngineParams{Slug: "cdx", Kind: "codex", Name: "Codex", ProviderSlug: "gpt", Model: "gpt-6.2-sol"}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE agents SET engine_slug = 'cdx'"); err != nil {
		t.Fatal(err)
	}
	tell(t, q, "ana", "oi")
	if _, err := r.Turn(ctx, "ana"); err != nil {
		t.Fatal(err)
	}
	if status, reason := lastTurn(t, pool, "ana"); status != "failed" || !strings.Contains(reason, "isn't signed in") {
		t.Errorf("without a sign-in the turn is %s (%s)", status, reason)
	}
	mark := "signed in"
	if err := q.SetProviderKey(ctx, db.SetProviderKeyParams{Slug: "gpt", ApiKey: &mark}); err != nil {
		t.Fatal(err)
	}
	tell(t, q, "ana", "de novo")
	turn1(t, r, "ana")
	starts := motor.started()
	if len(starts) != 1 || starts[0].Kind != "codex" || starts[0].Home != "gpt" || len(starts[0].Auth) != 0 {
		t.Fatalf("the runs: %+v", starts)
	}
	if status, reason := lastTurn(t, pool, "ana"); status != "done" {
		t.Errorf("the turn is %s (%s)", status, reason)
	}
}

// On a Google AI plan, Antigravity runs in the motor, like Codex on a
// ChatGPT plan: no key from Nexus, the sign-in in the provider's home, the
// engine's instructions given along, and Nexus's tools by their prefix.
func TestDriveAntigravity(t *testing.T) {
	r, q, pool, motor := onSDK(t, func(_ int, run *fakeRun) {
		run.heard()
		run.assistant("a1_t1", textBlock("Oi."))
		run.result("Oi.")
	})
	if err := q.CreateProvider(ctx, db.CreateProviderParams{Slug: "google", Kind: "gemini", Name: "Gemini"}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateEngine(ctx, db.CreateEngineParams{Slug: "agy", Kind: "antigravity", Name: "Antigravity", ProviderSlug: "google", Model: "gemini-4-neon", Effort: "high", Instructions: "Seja breve."}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE agents SET engine_slug = 'agy'"); err != nil {
		t.Fatal(err)
	}
	tell(t, q, "ana", "oi")
	if _, err := r.Turn(ctx, "ana"); err != nil {
		t.Fatal(err)
	}
	if status, reason := lastTurn(t, pool, "ana"); status != "failed" || !strings.Contains(reason, "isn't signed in") {
		t.Errorf("without a sign-in the turn is %s (%s)", status, reason)
	}
	mark := "signed in"
	if err := q.SetProviderKey(ctx, db.SetProviderKeyParams{Slug: "google", ApiKey: &mark}); err != nil {
		t.Fatal(err)
	}
	tell(t, q, "ana", "de novo")
	turn1(t, r, "ana")
	starts := motor.started()
	if len(starts) != 1 {
		t.Fatalf("the runs: %+v", starts)
	}
	if s := starts[0]; s.Kind != "antigravity" || s.Home != "google" || len(s.Auth) != 0 || s.Model != "gemini-4-neon" || s.Effort != "high" ||
		s.Place != nil || s.Instructions != "Seja breve." || !strings.Contains(s.System, "mcp__nexus__emit") {
		t.Errorf("the run started with %+v", s)
	}
	if status, reason := lastTurn(t, pool, "ana"); status != "done" {
		t.Errorf("the turn is %s (%s)", status, reason)
	}
}

// An agent on OpenCode runs in the motor too, on the provider's own API,
// which OpenCode calls with its key. It has Nexus's tools by their own names,
// and the tokens of each call to the model come after what the model wrote.
func TestDriveOpenCode(t *testing.T) {
	r, q, pool, motor := onSDK(t, func(_ int, run *fakeRun) {
		run.id = "ses_1"
		run.heard()
		run.message(object{"type": "system", "subtype": "init", "session_id": "ses_1"})
		run.assistant("msg_1", textBlock("Vou avisar."))
		run.assistant("msg_1", useBlock("call_1", "mcp__nexus__emit", object{"event_type": "chat", "context": "oi"}))
		run.out <- claude.Frame{Type: "call", ID: 1, Name: "emit", Input: llm.JSON(object{"event_type": "chat", "context": "oi"}), Meta: llm.JSON(object{"toolUseId": "call_1"})}
		if got := run.answered(); got.id != 1 || !strings.HasPrefix(got.text, "ok, created event ") {
			t.Errorf("emit answered %+v", got)
		}
		usage := func(id string, in, cached, out int) {
			run.message(object{"type": "assistant", "session_id": "ses_1", "parent_tool_use_id": nil, "message": object{"id": id, "content": []object{},
				"usage": object{"input_tokens": in, "cache_read_input_tokens": cached, "output_tokens": out}}})
		}
		usage("msg_1:usage", 66, 64, 17)
		usage("msg_1:usage", 66, 64, 17) // said twice, it counts once
		run.assistant("msg_2", textBlock("Pronto."))
		usage("msg_2:usage", 30, 100, 5)
		run.result("Pronto.")
	})
	key := "sk-deep"
	if err := q.CreateProvider(ctx, db.CreateProviderParams{Slug: "deep", Kind: "deepseek", Name: "DeepSeek", ApiKey: &key}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateEngine(ctx, db.CreateEngineParams{Slug: "oc", Kind: "opencode", Name: "OpenCode", ProviderSlug: "deep", Model: "deepseek-v4", Effort: "high"}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE agents SET engine_slug = 'oc'"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE engines SET instructions = '  OWNER-INSTRUCTIONS  ' WHERE slug = 'oc'"); err != nil {
		t.Fatal(err)
	}
	send(t, q, "ana", "oi")
	turn1(t, r, "ana")
	starts := motor.started()
	if len(starts) != 1 {
		t.Fatalf("%d runs, want 1", len(starts))
	}
	s := starts[0]
	if s.Kind != "opencode" || s.Model != "deepseek-v4" || s.Effort != "high" || s.Place != nil || s.Home != "" ||
		s.Provider == nil || s.Provider.Kind != "compatible" || s.Provider.BaseURL != "https://api.deepseek.com" ||
		len(s.Auth) != 1 || s.Auth["key"] != "sk-deep" || s.Instructions != "OWNER-INSTRUCTIONS" || strings.Contains(s.System, "OWNER-INSTRUCTIONS") {
		t.Errorf("the run began with %+v, provider %+v", s, s.Provider)
	}
	if strings.Contains(s.System, "mcp__nexus__") || !strings.Contains(s.System, "speak to people only with emit, and in a question with question_say.") {
		t.Errorf("the system says: %s", s.System)
	}
	if status, reason := lastTurn(t, pool, "ana"); status != "done" {
		t.Errorf("the turn is %s (%s)", status, reason)
	}
	got := journal(t, pool)
	want := []string{
		"assistant: Vou avisar. (115 tokens, 100 cached)", // what the fake run says of every message it writes
		"assistant:  [emit call_1] (130 tokens, 64 cached)",
		"assistant: Pronto. (130 tokens, 100 cached)",
	}
	var said []string
	for _, line := range got {
		if strings.HasPrefix(line, "assistant:") {
			said = append(said, line)
		}
	}
	if !slices.Equal(said, want) {
		t.Errorf("the journal:\n%s\nwant:\n%s", strings.Join(said, "\n"), strings.Join(want, "\n"))
	}

	// On Anthropic's API it is told so, and needs no address.
	api := "sk-ant"
	if err := q.CreateProvider(ctx, db.CreateProviderParams{Slug: "api", Kind: "anthropic", Name: "API", ApiKey: &api}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE engines SET provider_slug = 'api', model = 'claude-sonnet-5-5' WHERE slug = 'oc'"); err != nil {
		t.Fatal(err)
	}
	tell(t, q, "ana", "de novo")
	if _, err := r.Turn(ctx, "ana"); err != nil {
		t.Fatal(err)
	}
	starts = motor.started()
	if last := starts[len(starts)-1]; last.Provider == nil || last.Provider.Kind != "anthropic" || last.Provider.BaseURL != "" || last.Auth["key"] != "sk-ant" {
		t.Errorf("on Anthropic's API the run began with %+v, provider %+v", last, last.Provider)
	}
}

// What the engine never read is told again when the turn goes on, and what
// it read is not: a restart loses no message.
func TestDriveTellsAgainWhatWasNotRead(t *testing.T) {
	var r *Runner
	var q *db.Queries
	var pool *pgxpool.Pool
	var motor *fakeMotor
	var cut context.CancelFunc
	var late, late2 db.EventFeed
	heard := make([]string, 5)
	// Nexus stops at the end of each of the first runs.
	stop := func(run *fakeRun) {
		cut()
		<-run.closed
	}
	r, q, pool, motor = onSDK(t, func(n int, run *fakeRun) {
		heard[n] = run.heard()
		switch n {
		case 0: // before the engine reads the opening
			stop(run)
		case 1: // after it read it, and before it reads what came meanwhile
			run.assistant("m1", useBlock("tu1", "mcp__nexus__fs_list", object{}))
			late = tell(t, q, "ana", "and this too")
			run.call(1, "tu1", "fs_list", object{})
			if said := run.heard(); !strings.Contains(said, late.ID) {
				t.Errorf("in the middle of the turn it was told: %s", said)
			}
			// The same call to the model goes on, which began before.
			run.assistant("m1", useBlock("tu2", "mcp__nexus__fs_list", object{}))
			run.call(2, "tu2", "fs_list", object{})
			stop(run)
		case 2: // after it read all
			run.assistant("m2", object{"type": "thinking", "thinking": "hm"})
			run.assistant("m2", useBlock("tu3", "mcp__nexus__fs_list", object{"prefix": "a"}))
			late2 = tell(t, q, "ana", "one more")
			run.call(3, "tu3", "fs_list", object{"prefix": "a"})
			run.heard()
			// Two calls to the model later, it read that for sure, though
			// each began with its reasoning.
			for i := range 2 {
				id := fmt.Sprintf("r%d", i)
				run.assistant(id, object{"type": "thinking", "thinking": "hm"})
				run.assistant(id, useBlock("tu"+id, "mcp__nexus__fs_list", object{"prefix": id}))
				run.call(4+i, "tu"+id, "fs_list", object{"prefix": id})
			}
			stop(run)
		case 3: // the engine lost the conversation
			run.err = &claude.Failure{Text: "No conversation found with session ID: S1"}
		case 4:
			run.id = "S2"
			run.assistant("m3", textBlock("done"))
			run.result("done")
		}
	})
	first := tell(t, q, "ana", "do this")
	for range 3 {
		turning, stop := context.WithCancel(ctx)
		cut = stop
		if _, err := r.Turn(turning, "ana"); !errors.Is(err, context.Canceled) {
			t.Fatalf("the turn that Nexus's stop cut answered %v", err)
		}
		stop()
	}
	turn1(t, r, "ana")
	if n := len(motor.started()); n != 5 {
		t.Fatalf("%d runs, want 5", n)
	}
	for n, want := range []struct{ first, late, note bool }{
		{true, false, false}, {true, false, true}, {false, true, true}, {false, false, true}, {true, true, true},
	} {
		if got := strings.Count(heard[n], first.ID); got > 1 || (got == 1) != want.first {
			t.Errorf("run %d was told the first event %d times: %s", n, got, heard[n])
		}
		if got := strings.Count(heard[n], late.ID); got > 1 || (got == 1) != want.late {
			t.Errorf("run %d was told the late event %d times: %s", n, got, heard[n])
		}
		if strings.Contains(heard[n], "This turn was interrupted") != want.note {
			t.Errorf("run %d: whether it was told of the interruption is not %v: %s", n, want.note, heard[n])
		}
	}
	if strings.Contains(heard[3], late2.ID) || !strings.Contains(heard[4], late2.ID) {
		t.Errorf("of what it read after its reasoning it was told: %s, and then: %s", heard[3], heard[4])
	}
	if status, reason := lastTurn(t, pool, "ana"); status != "done" {
		t.Errorf("the turn is %s (%s)", status, reason)
	}
}

// Codex and Antigravity read what Nexus says in the middle of a round only
// when the round is over.
func TestDriveRoundsTellAgain(t *testing.T) {
	var r *Runner
	var q *db.Queries
	var pool *pgxpool.Pool
	var cut context.CancelFunc
	var late db.EventFeed
	var again string
	r, q, pool, _ = onSDK(t, func(n int, run *fakeRun) {
		said := run.heard()
		if n == 1 {
			again = said
			run.assistant("m9", textBlock("done"))
			run.result("done")
			return
		}
		run.assistant("m1", useBlock("tu1", "mcp__nexus__fs_list", object{}))
		late = tell(t, q, "ana", "and this too")
		run.call(1, "tu1", "fs_list", object{})
		run.heard()
		for i := range 3 { // more of the same round
			run.assistant(fmt.Sprintf("m%d", i+2), textBlock("going on"))
		}
		run.message(object{"type": "result", "subtype": "success", "session_id": "S1", "result": "going on", "queued_turn_count": 1})
		for len(run.out) > 0 {
			time.Sleep(time.Millisecond)
		}
		cut()
		<-run.closed
	})
	key := "sk-openai"
	if err := q.CreateProvider(ctx, db.CreateProviderParams{Slug: "oai", Kind: "openai", Name: "OpenAI", ApiKey: &key}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateEngine(ctx, db.CreateEngineParams{Slug: "cdx", Kind: "codex", Name: "Codex", ProviderSlug: "oai", Model: "gpt-6.2-sol", Effort: "high"}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE agents SET engine_slug = 'cdx'"); err != nil {
		t.Fatal(err)
	}
	first := tell(t, q, "ana", "do this")
	turning, stop := context.WithCancel(ctx)
	defer stop()
	cut = stop
	if _, err := r.Turn(turning, "ana"); !errors.Is(err, context.Canceled) {
		t.Fatalf("the turn that Nexus's stop cut answered %v", err)
	}
	turn1(t, r, "ana")
	if strings.Contains(again, first.ID) || strings.Count(again, late.ID) != 1 {
		t.Errorf("when the turn went on it was told: %s", again)
	}
}

// Many equal calls in one reply aren't an agent going in circles: it had read
// no result yet. The same call reply after reply is.
func TestDriveSameCall(t *testing.T) {
	look := object{"path": "nothing.md"}
	replies, each := 1, sameStop+2
	r, q, pool, _ := onSDK(t, func(_ int, run *fakeRun) {
		run.heard()
		n := 0
		for reply := range replies {
			for range each {
				n++
				id := fmt.Sprintf("tu%d", n)
				run.assistant(fmt.Sprintf("m%d", reply), useBlock(id, "mcp__nexus__fs_read", look))
				run.call(n, id, "fs_read", look)
			}
		}
		if replies == 1 {
			run.assistant("end", textBlock("ok"))
			if _, asked := run.result("ok").(saidText); asked { // that it said nothing to who wrote
				run.assistant("end2", textBlock("ok"))
				run.result("ok")
			}
			return
		}
		if got := run.next(); got != (interrupted{}) {
			t.Errorf("going in circles, Nexus said %#v to the run, want an interrupt", got)
		}
		run.message(object{"type": "result", "subtype": "error_during_execution", "is_error": true, "session_id": "S1", "errors": []string{"interrupted"}})
	})
	send(t, q, "ana", "look")
	turn1(t, r, "ana")
	if status, reason := lastTurn(t, pool, "ana"); status != "done" {
		t.Errorf("many calls in one reply: %s, %s", status, reason)
	}
	replies, each = sameStop, 1
	send(t, q, "ana", "look again")
	turn1(t, r, "ana")
	if status, reason := lastTurn(t, pool, "ana"); status != "stopped" || !strings.Contains(reason, "the same call 6 times in a row") {
		t.Errorf("the same call in %d replies: %s, %s", sameStop, status, reason)
	}
}

// A turn waits for what passes, and says which it is: a server that failed
// isn't a machine without internet.
func TestRefusal(t *testing.T) {
	for _, c := range []struct {
		name, says, want string
		passes           bool
	}{
		{"server_error", "API Error: Can't reach the API server — check your internet or DNS (EAI_AGAIN)", "no connection", true},
		{"unreachable", "", "no connection", true},
		{"server_error", "API Error: 500 Internal server error", "529 server_error", true},
		{"overloaded", "", "529 overloaded", true},
		{"rate_limit", "", "429 rate limit", true},
		{"authentication_failed", "", "check the provider's token or key", false},
	} {
		err := refusal(c.name, c.says)
		if err == nil || !strings.Contains(err.Error(), c.want) || llm.Passing(err) != c.passes {
			t.Errorf("%s, %q: %v", c.name, c.says, err)
		}
	}
	if err := refusal("max_output_tokens", ""); err != nil {
		t.Errorf("what isn't a refusal: %v", err)
	}
}
