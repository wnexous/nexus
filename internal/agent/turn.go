package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nexus/internal/db"
	"nexus/internal/engine/claude"
	"nexus/internal/llm"
)

const (
	maxEvents = 20 // per turn, so that a long queue doesn't fill a message

	// summaryAt is how many tokens a conversation has when it is summed up
	// and replaced, for an agent that has no number of its own.
	summaryAt = 150_000
	// tokenBytes is how many bytes of a saved message count as a token,
	// where no provider counted them.
	tokenBytes = 4

	// maxStalled is how many times in a row a turn may be taken up without
	// adding a message before it is given up: something in it breaks Nexus.
	maxStalled = 3

	// A call repeated with the same result gets a warning at sameWarn times
	// in a row, and stops the turn at sameStop: the agent is going in circles.
	sameWarn, sameStop = 3, 6
)

// nexus starts what Nexus itself writes in a conversation, so that a model
// can tell it from what people and events say.
const nexus = "[Nexus] "

// summaryRequest asks for the summary that starts the next session. Echo
// answers it with text.
const summaryRequest = `Your session has grown too long. It ends now, and the next one starts with what you
write here, besides your files: nothing else of this conversation is kept. Write a summary for yourself,
as plain text and without calling tools:
- what you are doing and why, and exactly where you stopped: the step you just finished and the next one;
- what you started that may still be running, like a command in the background, with where its output
  goes, so that you don't start it again;
- what you already told each person, a line each, so that you don't tell them again, and what you promised;
- what was decided, and the requests still open and who made them;
- the paths, names and numbers you will need;
- what you learned about the people and agents you deal with.
Leave out what is in your files or no longer matters.`

// Turn goes on with an agent's open turn, or starts one with its new events,
// if any. It reports whether to call it again, because there may be more.
//
// A turn is saved as it happens: each message when it exists. So a turn that
// is interrupted, by a restart or by a provider that is out, goes on later
// from its last message, and one that fails keeps what it did.
func (r *Runner) Turn(ctx context.Context, slug string) (again bool, err error) {
	// One at a time for each agent: a turn that is running is not taken up
	// again by someone else.
	if _, busy := r.turns.LoadOrStore(slug, true); busy {
		return false, nil
	}
	defer r.turns.Delete(slug)
	q := db.New(r.Pool)
	agent, err := q.GetAgent(ctx, slug)
	if err != nil {
		return false, err
	}
	var engine db.Engine // none: the agent is unplugged, and begin leaves it
	if agent.EngineSlug != nil {
		if engine, err = q.GetEngine(ctx, *agent.EngineSlug); err != nil {
			return false, err
		}
	}
	run, err := r.begin(ctx, q, agent, engine)
	if run == nil {
		return errors.Is(err, errEnded), ignore(err, errEnded)
	}
	if err == nil && inMotor(run.engine.Kind) {
		err = run.drive(ctx)
	} else if err == nil {
		err = run.loop(ctx)
	}
	switch {
	case err == nil, errors.Is(err, errEnded):
		return true, nil
	case errors.Is(err, errOff):
		return false, nil // its agent was switched off: it goes on when it is on again
	case ctx.Err() != nil:
		// Nexus is stopping, which is not the turn's fault: it goes on at
		// the next start, and this start doesn't count against it.
		if err := q.UnstallTurn(context.WithoutCancel(ctx), run.turn.ID); err != nil {
			log.Printf("agent %s: %v", slug, err)
		}
		return false, ctx.Err()
	}
	return run.settle(ctx, err)
}

func ignore(err, what error) error {
	if errors.Is(err, what) {
		return nil
	}
	return err
}

var (
	// errEnded says that a turn ended as it was taken up, with nothing to run.
	errEnded = errors.New("the turn ended")
	// errOff says that the turn's agent was switched off.
	errOff = errors.New("the agent is off")
)

// run is a turn being run.
type run struct {
	r       *Runner
	q       *db.Queries
	agent   db.Agent
	engine  db.Engine // what makes it think: the model, and how
	turn    db.Turn
	session db.AgentSession
	set     toolset
	client  llm.Client
	current []promptFile
	seen    []byte            // the tools the session has now seen, for its row
	images  map[string]string // the images of the conversation, by id, as data URLs; "" if no longer kept

	messages []json.RawMessage // the session's, with the system prompt first
	seqs     []int32           // the seq of each of them; 0 for the system prompt
	seq      int32             // of the last one saved
	counted  int               // the conversation's tokens at the last call to the model, as its provider counted them, the reply included
	added    int               // the bytes saved since then, or all of them if no call was counted
	floor    int               // the tokens a summed up session started with: it can't get under them
	first    string            // what the turn's first message will say; "" once it is written
	retuned  string            // what to tell of the agent's changes since the session's last turn
	preamble string            // what Nexus says in front of the session's prompt, by the agent's grants
	t        *turn

	same      int    // how many times in a row the last call repeated
	lastCall  string // that call and its result
	lastReply string // the reply of the model that made it
}

// repeats counts how many times in a row the same call gave the same result.
// The images a call put in the conversation are part of its result: who
// looks at a video frame by frame reads the same words every time. What one
// reply of the model asks for many times counts once: it had read no result
// yet.
func (run *run) repeats(reply, name, arguments, result string, images []seenImage) {
	key := name + "\x00" + arguments + "\x00" + result
	for _, image := range images {
		key += "\x00" + image.ID
	}
	if key != run.lastCall {
		run.lastCall, run.same = key, 1
	} else if reply != run.lastReply {
		run.same++
	}
	run.lastReply = reply
}

// begin finds what the agent has to do: its open turn, if it is time to go on
// with it, or a new turn for the events in its inbox. A nil run means there
// is nothing to run; a run with an error is a turn that can't go on.
func (r *Runner) begin(ctx context.Context, q *db.Queries, agent db.Agent, engine db.Engine) (*run, error) {
	turn, err := q.OpenTurn(ctx, agent.Slug)
	resuming := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	run := &run{r: r, q: q, agent: agent, engine: engine, turn: turn}
	var events []db.Event
	switch {
	case resuming && turn.Stop != nil:
		// Asked to stop: that comes before anything else, and holds for an
		// agent that is off and for a turn that can't be set up.
		if err := run.end(ctx, "stopped", "stopped by "+*turn.Stop, "done"); err != nil {
			return nil, err
		}
		run.killJobs(ctx)
		return nil, errEnded
	case !agent.Enabled, engine.ProviderSlug == nil:
		// Off, or unplugged (without an engine, or on one without a
		// provider): what it has to do waits until it is on and plugged.
		return nil, nil
	case resuming && turn.Status == "waiting" && turn.RetryAt != nil && turn.RetryAt.After(time.Now()):
		return nil, nil // not yet
	case resuming:
		// The turn is taken up before anything that may fail, so that every
		// start counts and one that never gets anywhere ends.
		if run.turn, err = q.StartTurn(ctx, turn.ID); err != nil {
			return nil, err
		}
		if err := q.TouchEvents(ctx, &turn.ID); err != nil {
			return nil, err
		}
		if run.turn.Stalled > maxStalled {
			why := ""
			if turn.Reason != nil {
				why = ": " + *turn.Reason
			}
			return run, fmt.Errorf("the turn was taken up %d times without getting anywhere%s", maxStalled, why)
		}
	default:
		if events, err = q.Inbox(ctx, db.InboxParams{Agent: agent.Slug, MaxEvents: maxEvents}); err != nil || len(events) == 0 {
			return nil, err
		}
	}

	if err := run.setUp(ctx, resuming, &events); err != nil {
		if ctx.Err() != nil || errors.Is(err, errEnded) {
			return run, err
		}
		return nil, run.cantBegin(ctx, resuming, events, err)
	}
	if resuming {
		return run, run.resume(ctx, turn)
	}
	if err := run.start(ctx, events); err != nil {
		return nil, err // no turn was created: the events are still in the inbox
	}
	return run, nil
}

// setUp gets what a turn needs to run: the agent's prompt files and tools,
// its session with its messages, and its model.
func (run *run) setUp(ctx context.Context, resuming bool, events *[]db.Event) (err error) {
	r, q, agent := run.r, run.q, run.agent
	if run.current, err = r.promptFiles(ctx, q, agent.Slug); err != nil {
		return err
	}
	// The agent's tools, by what it was granted: they come from the code at
	// each call, and the session only remembers which it last saw.
	servers, err := q.AgentConnections(ctx, db.AgentConnectionsParams{Agent: agent.Slug, Kind: "ssh"})
	if err != nil {
		return err
	}
	var grants []string
	if len(servers) > 0 {
		grants = append(grants, "ssh")
	}
	if r.Browsers != nil {
		browsers, err := q.AgentBrowsers(ctx, agent.Slug)
		if err != nil {
			return err
		}
		if len(browsers) > 0 {
			grants = append(grants, "browser")
		}
	}
	if r.Phones != nil {
		phones, err := q.AgentPhones(ctx, agent.Slug)
		if err != nil {
			return err
		}
		if len(phones) > 0 {
			grants = append(grants, "phone")
		}
	}
	wallets, err := q.AgentWallets(ctx, agent.Slug)
	if err != nil {
		return err
	}
	if len(wallets) > 0 {
		grants = append(grants, "wallet")
	}
	if access, err := q.AgentCanvas(ctx, agent.Slug); err == nil {
		grants = append(grants, "canvas")
		if access.CanChange {
			grants = append(grants, "canvas.change")
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if agent.Service {
		grants = []string{serving} // and nothing else, whatever it was granted
	}
	run.set = toolsFor(grants...)
	if run.preamble, err = PreambleOf(ctx, q, agent.Slug, r.Browsers != nil); err != nil {
		return err
	}
	if run.seen, err = json.Marshal(run.set.seen); err != nil {
		return err
	}
	if resuming {
		run.session, err = q.GetSession(ctx, run.turn.SessionID)
		if err == nil && run.session.ClosedAt != nil {
			// Someone started a new session: the turn's events go to it.
			if err := run.giveBack(ctx, "a new session was started"); err != nil {
				return err
			}
			return errEnded
		}
	} else {
		run.session, err = openSession(ctx, q, agent, run.engine, run.current, run.seen)
	}
	if err != nil {
		return err
	}
	if run.session.EngineKind != run.engine.Kind {
		// The agent is on an engine of another kind now, and a conversation
		// is its engine's: this one ends, and what there is to do goes to
		// a new one. The agent's files are what it keeps.
		if resuming {
			if err := run.giveBack(ctx, "the agent is on an engine of another kind now"); err != nil {
				return err
			}
			return errEnded
		}
		if err := q.CloseSessionByID(ctx, run.session.ID); err != nil {
			return err
		}
		if run.session, err = openSession(ctx, q, agent, run.engine, run.current, run.seen); err != nil {
			return err
		}
	}
	if run.retuned, err = run.retune(ctx); err != nil {
		return err
	}
	if err := run.load(ctx); err != nil {
		return err
	}
	sdk := inMotor(run.engine.Kind) // the SDK calls the model itself
	if !sdk {
		provider, err := q.GetProvider(ctx, run.session.ProviderSlug)
		if err != nil {
			return err
		}
		connected, err := r.Connect(provider, run.session.ID)
		if err != nil {
			return err
		}
		// A model's server that is busy for a moment is tried again in place.
		run.client = llm.Retry{Client: connected}
	}
	if resuming {
		if *events, err = q.TurnEvents(ctx, &run.turn.ID); err != nil {
			return err
		}
	}
	run.t = newTurn(q, r.Files, agent.Slug, *events)
	run.t.files.ReadOnly = readOnly(run.current) // the memories plugged into it to read only
	run.t.tools = run.set
	if agent.Service {
		run.t.service = true
		run.t.files.Bounded = true
		for _, f := range run.current {
			if f.card != "" && !slices.Contains(run.t.files.Only, f.card) {
				run.t.files.Only = append(run.t.files.Only, f.card)
			}
		}
		run.t.files.ReadOnly = run.t.files.Only
	}
	run.t.handler = r.API
	run.t.index = r.Index
	run.t.browsers = r.Browsers
	run.t.phones = r.Phones
	run.t.background = func(f func()) { r.workers.Go(f) }
	run.t.look = func(ctx context.Context, question, mediaType, name string, data []byte) (string, error) {
		reply, err := run.client.Chat(ctx, llm.Request{
			Model: run.session.Model, Effort: run.session.Effort,
			Messages: []json.RawMessage{llm.Look(question, mediaType, name, data)},
		})
		if err == nil && strings.TrimSpace(reply.Content) == "" {
			err = errors.New("the model answered nothing")
		}
		return reply.Content, err
	}
	if sdk {
		// No call apart to ask about an image: the model sees it itself.
		run.t.sees = true
		run.t.look = func(context.Context, string, string, string, []byte) (string, error) {
			return "", errors.New("this engine has no call apart to ask about a file: see an image yourself with fs_see")
		}
	}
	return nil
}

// cantBegin is for a turn that could not be set up, for a reason that may
// pass, like the files being out, or not, like a provider that is gone. An
// open turn is tried again in a minute, and ends after maxStalled tries; new
// events are tried again after 1m, 2m, 4m... and wait as pending after 8.
func (run *run) cantBegin(ctx context.Context, resuming bool, events []db.Event, cause error) error {
	reason := clean(cause.Error())
	log.Printf("agent %s: its turn can't begin: %v", run.agent.Slug, cause)
	if resuming {
		if run.turn.Stalled < maxStalled {
			return run.q.DelayTurn(ctx, db.DelayTurnParams{ID: run.turn.ID, Reason: reason})
		}
		if err := run.end(ctx, "failed", reason, "pending"); err != nil {
			return err
		}
		run.notice(ctx, "failed", failed(run.agent.Name, reason))
		return errEnded
	}
	first := false
	for _, e := range events {
		attempts, err := run.q.FailDelivery(ctx, db.FailDeliveryParams{EventID: e.ID, Agent: run.agent.Slug, Error: reason})
		if err != nil {
			return err
		}
		first = first || attempts == 1
	}
	if first && !fromNexus(events) {
		run.r.notice(ctx, run.agent.Slug, "failed", Words{
			EN: fmt.Sprintf("%s couldn't start its turn: %s. It tries again by itself, waiting longer each time, up to 8 times.", run.agent.Name, reason),
			PT: fmt.Sprintf("%s não conseguiu começar o turno: %s. Tenta de novo sozinho, cada vez mais devagar, até 8 vezes.", run.agent.Name, reason),
		})
	}
	return nil
}

// failed tells a person that an agent's turn failed, and what became of it.
func failed(name, reason string) Words {
	return Words{
		EN: fmt.Sprintf("%s failed: %s. What it did is saved, and the events wait as pending.", name, reason),
		PT: fmt.Sprintf("%s falhou: %s. O que ele fez ficou guardado, e os eventos esperam como pendentes.", name, reason),
	}
}

// fromNexus tells whether every event is something Nexus itself told: a turn
// about those tells nothing more, or an agent that listens to them and fails
// would be told of its own failure for ever.
func fromNexus(events []db.Event) bool {
	for _, e := range events {
		if e.Source != "nexus" {
			return false
		}
	}
	return len(events) > 0
}

// notice tells a person about the turn, unless the turn is itself about
// what Nexus told.
func (run *run) notice(ctx context.Context, kind string, text Words) {
	if run.t != nil && fromNexus(run.t.events) {
		log.Printf("agent %s: %s (not told: the turn is about a notice)", run.agent.Slug, text.EN)
		return
	}
	run.r.notice(ctx, run.agent.Slug, kind, text)
}

// head is what comes before the session's own prompt: the engine's
// instructions, if its owner wrote any, and what Nexus says by the agent's
// grants. An engine's instructions count from the next call to the model.
func (run *run) head() string {
	if text := strings.TrimSpace(run.engine.Instructions); text != "" {
		return text + "\n\n" + run.preamble
	}
	return run.preamble
}

// load reads the session's saved messages.
func (run *run) load(ctx context.Context) error {
	saved, err := run.q.SessionMessages(ctx, run.session.ID)
	if err != nil {
		return err
	}
	run.messages, run.seqs = []json.RawMessage{llm.System(run.head() + run.session.System)}, []int32{0}
	run.seq, run.counted, run.added = 0, 0, 0
	for _, m := range saved {
		body := json.RawMessage(m.Body)
		if m.Seq <= run.session.PlainUntil {
			body = plain(body) // another model wrote it
		}
		run.messages, run.seqs = append(run.messages, body), append(run.seqs, m.Seq)
		run.seq = m.Seq
		run.count(body, m.TokensIn, m.TokensOut)
	}
	return nil
}

// count takes a saved message into the size of the conversation. A model's
// reply comes with what its provider counted for the whole conversation, and
// that is the size from there on; what follows it is counted by its bytes.
func (run *run) count(message json.RawMessage, in, out *int32) {
	if in != nil && *in > 0 {
		run.counted, run.added = int(*in), 0
		if out != nil {
			run.counted += int(*out)
		}
		return
	}
	run.added += cost(message)
}

// tokens is the size of the conversation: what a provider last counted, and
// an estimate of what was added since.
func (run *run) tokens() int { return run.counted + run.added/tokenBytes }

// limit is how many tokens the conversation may have before it is summed up.
func (run *run) limit() int {
	if at := int(run.engine.SummaryAt); at > 0 {
		return at
	}
	return summaryAt
}

// opening is what a turn's first message says: what changed since the
// session's last turn, whether these events were given before, and the events.
func (run *run) opening(ctx context.Context, events []db.Event) (string, error) {
	before := map[string]string{}
	if err := json.Unmarshal(run.session.ToolsSeen, &before); err != nil {
		return "", err
	}
	if len(before) == 0 {
		before = seenIn(run.session.Tools) // a session from before the registry
	}
	ids := make([]string, len(events))
	for i, e := range events {
		ids[i] = e.ID
	}
	tried, err := run.q.TriedBefore(ctx, db.TriedBeforeParams{Agent: run.agent.Slug, Ids: ids, ThisTurn: run.turn.ID})
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	clock, err := run.clock(ctx)
	if err != nil {
		return "", err
	}
	sb.WriteString(clock)
	sb.WriteString(run.retuned)
	sb.WriteString(run.set.changed(before))
	sb.WriteString(changes(run.session.Files, run.current, run.agent.Slug))
	for _, t := range tried {
		// The same events again: what the agent did then is above, in the session.
		fmt.Fprintf(&sb, "%sYou were given some of these events before, in a turn that %s. What you did then is in this conversation: go on from there, and don't repeat what already went out.\n\n",
			nexus, ended(t.Status, t.Reason))
	}
	if run.agent.Service {
		// It has no plan, tasks nor questions.
		sb.WriteString(run.describe(ctx, events))
		sb.WriteString(run.recall(ctx, events))
		return sb.String(), nil
	}
	sb.WriteString(planNote(run.agent.Plan))
	tasks, err := run.q.OpenTasks(ctx, run.agent.Slug)
	if err != nil {
		return "", err
	}
	sb.WriteString(tasksNote(tasks))
	questions, err := run.q.OpenQuestions(ctx, run.agent.Slug)
	if err != nil {
		return "", err
	}
	sb.WriteString(questionsNote(questions, run.agent.Slug))
	sb.WriteString(run.describe(ctx, events))
	sb.WriteString(run.recall(ctx, events))
	return sb.String(), nil
}

// start creates the turn for new events.
func (run *run) start(ctx context.Context, events []db.Event) (err error) {
	if run.first, err = run.opening(ctx, events); err != nil {
		return err
	}
	ids := make([]string, len(events))
	for i, e := range events {
		ids[i] = e.ID
	}
	return pgx.BeginFunc(ctx, run.r.Pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		if _, err := q.LockSession(ctx, run.session.ID); errors.Is(err, pgx.ErrNoRows) {
			return nil // closed this instant: the next look at the inbox opens another
		} else if err != nil {
			return err
		}
		turn, err := q.CreateTurn(ctx, db.CreateTurnParams{Agent: run.agent.Slug, SessionID: run.session.ID})
		if err != nil {
			return err
		}
		run.turn = turn
		return q.TakeEvents(ctx, db.TakeEventsParams{TurnID: &turn.ID, Agent: run.agent.Slug, Ids: ids})
	})
}

// ended says how a turn ended, for the model.
func ended(status, reason string) string {
	what := map[string]string{"failed": "failed", "stopped": "was stopped"}[status]
	if reason != "" {
		what += " (" + reason + ")"
	}
	return what
}

// resume takes up a turn that was interrupted. The conversation says where it
// was: if the model's last calls have no results, they are answered first, by
// what each one does to the world.
func (run *run) resume(ctx context.Context, was db.Turn) error {
	last, err := run.q.LastMessageAt(ctx, &run.turn.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		// It stopped before its first message: say it now.
		run.first, err = run.opening(ctx, run.t.events)
		return err
	} else if err != nil {
		return err
	}
	calls, at := openCalls(run.messages)
	if inMotor(run.engine.Kind) {
		calls = nil // the SDK has the conversation, and answers what it left open
	}
	for n, open := range calls {
		tool := toolNamed(open.call.Function.Name)
		var result string
		if n == 0 && tool != nil && tool.effectOf(open.call.Function.Arguments) == outside {
			result = nexus + "interrupted: Nexus stopped while this call ran, so its result was lost. It may or may not have happened. " +
				tool.check + " Don't just run it again."
		} else if result, err = run.call(ctx, open.call, run.seqs[at], open.index); err != nil {
			// Calls run one at a time, so only the first without a result
			// can have started; and to read, to do the same again or to do
			// what happens once is safe to repeat. Each call keeps the
			// place it had in its message: that is its key.
			return err
		}
		if err := run.append(ctx, run.result(open.call.ID, result), nil); err != nil {
			return err
		}
	}
	why := "Nexus restarted"
	if was.Status == "waiting" && was.Reason != nil {
		why = "the model's provider was out: " + *was.Reason
	}
	return run.append(ctx, llm.User(fmt.Sprintf("%s%sThis turn was interrupted %s ago (%s) and goes on now, at %s. Time has passed: what you were waiting for may have changed.",
		run.retuned, nexus, time.Since(last).Round(time.Second), why, time.Now().In(time.Local).Format("Monday 2006-01-02 15:04 (UTC-07:00)"))), nil)
}

// openCall is a tool call with no result yet, and its place in its message.
type openCall struct {
	call  llm.ToolCall
	index int
}

// openCalls returns the tool calls of the last assistant message that have no
// result yet, in order, and where that message is among the messages.
func openCalls(messages []json.RawMessage) (calls []openCall, at int) {
	answered := map[string]bool{}
	for i := len(messages) - 1; i > 0; i-- {
		var m struct {
			Role       string         `json:"role"`
			ToolCallID string         `json:"tool_call_id"`
			ToolCalls  []llm.ToolCall `json:"tool_calls"`
		}
		if json.Unmarshal(messages[i], &m) != nil {
			return nil, 0
		}
		switch m.Role {
		case "tool":
			answered[m.ToolCallID] = true
		case "assistant":
			for index, call := range m.ToolCalls {
				if !answered[call.ID] {
					calls = append(calls, openCall{call, index})
				}
			}
			return calls, i
		default:
			return nil, 0 // a user message: nothing is open
		}
	}
	return nil, 0
}

// append saves a message of the turn, at once, and with it what also must
// happen or not at all. It fails if the session was closed meanwhile.
func (run *run) append(ctx context.Context, message json.RawMessage, also func(q *db.Queries) error, meta ...db.AddMessageParams) error {
	p := db.AddMessageParams{}
	if len(meta) > 0 {
		p = meta[0]
	}
	p.SessionID, p.Seq, p.Body, p.TurnID = run.session.ID, run.seq+1, string(message), &run.turn.ID
	err := pgx.BeginFunc(ctx, run.r.Pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		if _, err := q.LockSession(ctx, run.session.ID); errors.Is(err, pgx.ErrNoRows) {
			return errSessionClosed
		} else if err != nil {
			return err
		}
		if err := q.AddMessage(ctx, p); err != nil {
			return err
		}
		if also != nil {
			return also(q)
		}
		return nil
	})
	if err != nil {
		return err
	}
	run.seq++
	run.count(message, p.TokensIn, p.TokensOut)
	run.messages, run.seqs = append(run.messages, message), append(run.seqs, run.seq)
	return nil
}

// loop is the turn: the model is called, its tools run, and what arrives
// meanwhile joins, until the model has nothing more to do.
func (run *run) loop(ctx context.Context) error {
	if run.turn.ID == "" {
		return nil // the session closed as the turn began
	}
	for {
		turn, err := run.q.GetTurn(ctx, run.turn.ID)
		if err != nil {
			return err
		}
		run.turn = turn
		if turn.Stop != nil {
			return run.stop(ctx, "stopped by "+*turn.Stop, "done")
		}
		if agent, err := run.q.GetAgent(ctx, run.agent.Slug); err != nil {
			return err
		} else if !agent.Enabled {
			return errOff
		}
		// A session is summed up when it passes its limit. When a turn
		// starts, two thirds of it are enough: a summary there loses no
		// work under way, and spares one in the middle of the turn.
		full := run.limit()
		if run.first != "" {
			full = full * 2 / 3
		}
		if run.tokens() >= run.floor+full {
			if err := run.compact(ctx, false); err != nil {
				return err
			}
		}
		if err := run.say(ctx); err != nil {
			return err
		}

		if err := run.doing(ctx, "model"); err != nil {
			return err
		}
		began := time.Now()
		reply, err := run.chat(ctx)
		if err != nil && tooLarge(err) && ctx.Err() == nil {
			// The conversation no longer fits the model: sum it up and try once more.
			if err := run.compact(ctx, true); err != nil {
				return err
			}
			reply, err = run.chat(ctx)
		}
		if err != nil {
			return err
		}
		message := reply.Raw
		if len(reply.ToolCalls) == 0 {
			// Its text is only kept in the session: agents speak by emitting.
			if message, err = llm.NotEmpty(reply); err != nil {
				return err
			}
		}
		took := int32(time.Since(began).Milliseconds())
		in, out, cached := int32(reply.Usage.In), int32(reply.Usage.Out), int32(reply.Usage.Cached)
		err = run.append(ctx, message, func(q *db.Queries) error { return q.TurnCalled(ctx, run.turn.ID) },
			db.AddMessageParams{TookMs: &took, TokensIn: &in, TokensOut: &out, TokensCached: &cached})
		if err != nil {
			return err
		}
		run.turn.Calls++
		if len(reply.ToolCalls) == 0 {
			// Before it ends in silence: did it mean to answer who wrote?
			note, err := run.nudge(ctx, reply)
			if err != nil {
				return err
			}
			var asked func(q *db.Queries) error
			if note == "" {
				// And before a long one ends: is what it delivered right?
				if note, err = run.review(ctx); err != nil {
					return err
				}
				if note != "" {
					asked = func(q *db.Queries) error { return q.TurnReviewed(ctx, run.turn.ID) }
				}
			}
			if note == "" {
				return run.finish(ctx)
			}
			if err := run.append(ctx, llm.User(note), asked); err != nil {
				return err
			}
			run.turn.Reviewed = run.turn.Reviewed || asked != nil
			continue
		}

		at := run.seq
		for i, call := range reply.ToolCalls {
			began := time.Now()
			result, err := run.call(ctx, call, at, i)
			if err != nil {
				return err
			}
			took := int32(time.Since(began).Milliseconds())
			message := run.result(call.ID, result)
			if err := run.append(ctx, message, nil, db.AddMessageParams{TookMs: &took}); err != nil {
				return err
			}
			run.repeats(strconv.Itoa(int(at)), call.Function.Name, call.Function.Arguments, result, imagesOf(message))
		}
		if run.same >= sameStop {
			last := reply.ToolCalls[len(reply.ToolCalls)-1]
			return run.stop(ctx, fmt.Sprintf("it made the same call %d times in a row with the same result: %s", run.same, brief(last)), "pending")
		}

		// Events that arrived meanwhile join the turn, up to its limit, so
		// that the agent sees them while it works.
		var note strings.Builder
		if run.same >= sameWarn {
			fmt.Fprintf(&note, "%sYou made the same call %d times in a row and got the same result. Calling it again will not change it, and stops your turn after %d: do something else, or end your turn. If you wait for something, set a wake before you end it, to look again later.\n\n", nexus, run.same, sameStop)
		}
		var ids []string
		if more := maxEvents - len(run.t.events); more > 0 {
			arrived, err := run.q.Inbox(ctx, db.InboxParams{Agent: run.agent.Slug, MaxEvents: int32(more)})
			if err != nil {
				return err
			}
			if len(arrived) > 0 {
				run.t.take(arrived)
				for _, e := range arrived {
					ids = append(ids, e.ID)
				}
				note.WriteString("While you worked, more arrived. " + run.describe(ctx, arrived))
			}
		}
		if note.Len() > 0 {
			err := run.append(ctx, llm.User(note.String()), func(q *db.Queries) error {
				if len(ids) == 0 {
					return nil
				}
				return q.TakeEvents(ctx, db.TakeEventsParams{TurnID: &run.turn.ID, Agent: run.agent.Slug, Ids: ids})
			})
			if err != nil {
				return err
			}
		}
	}
}

func (run *run) chat(ctx context.Context) (llm.Reply, error) {
	messages, err := run.expand(ctx, wire(run.messages))
	if err != nil {
		return llm.Reply{}, err
	}
	return run.client.Chat(ctx, llm.Request{
		Model: run.session.Model, Effort: run.session.Effort,
		Tools: json.RawMessage(run.set.defs), Messages: messages,
	})
}

// say writes the turn's first message, if it wasn't yet, with what the
// session now knows of its files and tools.
func (run *run) say(ctx context.Context) error {
	if run.first == "" {
		return nil
	}
	err := run.append(ctx, llm.User(run.first), func(q *db.Queries) error {
		if err := q.SetSessionFiles(ctx, db.SetSessionFilesParams{ID: run.session.ID, Files: versions(run.current)}); err != nil {
			return err
		}
		return q.SetSessionTools(ctx, db.SetSessionToolsParams{ID: run.session.ID, ToolsSeen: run.seen})
	})
	if err == nil {
		run.first = ""
	}
	return err
}

// call runs one of the model's tool calls. What goes wrong on our side is
// told to the model as the call's result, and the turn goes on: only what
// stops Nexus itself ends it.
func (run *run) call(ctx context.Context, call llm.ToolCall, at int32, index int) (result string, err error) {
	if err := run.doing(ctx, brief(call)); err != nil {
		return "", err
	}
	// What the call creates is created once, whatever happens: it carries
	// where in the conversation the call is, which no provider's id is sure to.
	run.t.key, run.t.turnID = fmt.Sprintf("%d:%d:%d", run.session.ID, at, index), run.turn.ID
	defer func() {
		if p := recover(); p != nil {
			log.Printf("agent %s: %s panicked: %v", run.agent.Slug, call.Function.Name, p)
			result, err = "error: this call broke something in Nexus, which is not your fault. Don't repeat it as it is.", nil
		}
	}()
	result, err = run.t.call(ctx, call)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		log.Printf("agent %s: %s: %v", run.agent.Slug, call.Function.Name, err)
		return "error: " + clean(err.Error()) + " (a failure of Nexus, not yours: try again later, or do without it)", nil
	}
	return result, nil
}

// doing says what the turn is at, for whoever watches.
func (run *run) doing(ctx context.Context, what string) error {
	return run.q.TurnDoing(ctx, db.TurnDoingParams{ID: run.turn.ID, Doing: &what})
}

// brief is a tool call in a line: its name and its main arguments.
func brief(call llm.ToolCall) string {
	var args map[string]any
	json.Unmarshal([]byte(call.Function.Arguments), &args)
	parts := []string{call.Function.Name}
	for _, name := range []string{"connection", "method", "command", "path", "url", "file", "prefix", "event_type", "event_id"} {
		if v, ok := args[name].(string); ok && v != "" {
			parts = append(parts, v)
		}
	}
	if paths, ok := args["paths"].([]any); ok {
		for _, v := range paths {
			if v, ok := v.(string); ok {
				parts = append(parts, v)
			}
		}
	}
	line := strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
	if r := []rune(line); len(r) > 160 {
		line = string(r[:160]) + "…"
	}
	return clean(line)
}

// finish ends a turn that went well: the events it still has are done.
func (run *run) finish(ctx context.Context) error {
	return pgx.BeginFunc(ctx, run.r.Pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		if err := q.FinishEvents(ctx, &run.turn.ID); err != nil {
			return err
		}
		if err := q.EndTurn(ctx, db.EndTurnParams{ID: run.turn.ID, Status: "done"}); err != nil {
			return err
		}
		if run.t.newSession {
			return q.CloseSessionByID(ctx, run.session.ID)
		}
		return nil
	})
}

// stop ends a turn that someone, or Nexus, stopped: the session is told, and
// the turn's events get the reason, as done or as pending.
func (run *run) stop(ctx context.Context, reason, events string) error {
	if run.first != "" {
		run.first = "" // it never spoke: there is nobody to tell
	} else if err := run.append(ctx, llm.User(nexus+"This turn was stopped: "+reason+"."), nil); err != nil {
		return err
	}
	if err := run.end(ctx, "stopped", reason, events); err != nil {
		return err
	}
	run.killJobs(ctx) // what the turn left running stops with it
	if events == "pending" {
		run.notice(ctx, "failed", Words{
			EN: fmt.Sprintf("%s stopped: %s.", run.agent.Name, reason),
			PT: fmt.Sprintf("%s parou: %s.", run.agent.Name, reason),
		})
	}
	return nil
}

// end closes the turn, and sets its events aside with the reason.
func (run *run) end(ctx context.Context, status, reason, events string) error {
	return pgx.BeginFunc(ctx, run.r.Pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		if err := q.SetAsideEvents(ctx, db.SetAsideEventsParams{TurnID: &run.turn.ID, Status: events, Reason: clean(reason)}); err != nil {
			return err
		}
		return q.EndTurn(ctx, db.EndTurnParams{ID: run.turn.ID, Status: status, Reason: &reason})
	})
}

// giveBack ends a turn whose session is gone: its events wait for the next.
func (run *run) giveBack(ctx context.Context, reason string) error {
	return pgx.BeginFunc(ctx, run.r.Pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		if err := q.ReleaseEvents(ctx, &run.turn.ID); err != nil {
			return err
		}
		return q.EndTurn(ctx, db.EndTurnParams{ID: run.turn.ID, Status: "stopped", Reason: &reason})
	})
}

// settle decides what becomes of a turn that could not go on.
func (run *run) settle(ctx context.Context, cause error) (again bool, err error) {
	switch {
	case errors.Is(cause, errSessionClosed):
		// Someone started a new session: the same events go to it.
		return true, run.giveBack(ctx, "a new session was started")
	case llm.Passing(cause), errors.Is(cause, claude.ErrDown):
		// The provider is out, after the tries in place: nothing is lost, and
		// the turn goes on by itself later.
		turn, err := run.q.WaitTurn(ctx, db.WaitTurnParams{ID: run.turn.ID, Reason: clean(cause.Error())})
		if err != nil {
			return false, err
		}
		log.Printf("agent %s: waiting for its provider: %v", run.agent.Slug, cause)
		if err := run.q.TouchEvents(ctx, &run.turn.ID); err != nil {
			return false, err
		}
		if turn.Waits == 1 && turn.Stop == nil {
			why, at := clean(cause.Error()), turn.RetryAt.Local().Format("15:04")
			run.notice(ctx, "waiting", Words{
				EN: fmt.Sprintf("%s is waiting for the provider (%s). Nothing was lost: it tries again by itself at %s.", run.agent.Name, why, at),
				PT: fmt.Sprintf("%s tá esperando o provider (%s). Nada se perdeu: tenta de novo sozinho às %s.", run.agent.Name, why, at),
			})
		}
		return false, nil
	}
	// Anything else will not pass by itself: the turn fails once, keeping
	// what it did, and its events wait for someone to give them again.
	log.Printf("agent %s: turn failed: %v", run.agent.Slug, cause)
	reason := clean(cause.Error())
	if err := run.end(ctx, "failed", reason, "pending"); err != nil {
		return false, err
	}
	run.notice(ctx, "failed", failed(run.agent.Name, reason))
	return true, nil
}

// tooLarge tells whether a provider refused a request for its size.
func tooLarge(err error) bool {
	var status *llm.StatusError
	if errors.As(err, &status) && status.Code == 413 {
		return true
	}
	text := strings.ToLower(err.Error())
	for _, sign := range []string{"context length", "context window", "maximum context", "too many tokens", "prompt is too long", "context_length_exceeded", "request too large"} {
		if strings.Contains(text, sign) {
			return true
		}
	}
	return false
}

// compact sums the session up and goes on in a new one, which starts with
// the summary and what the turn is about. If the summary fails, the turn goes
// on as it is, unless it must: then that is the turn's failure.
func (run *run) compact(ctx context.Context, must bool) error {
	if calls, _ := openCalls(run.messages); len(calls) > 0 {
		return nil // not in the middle of a round of tools
	}
	if err := run.doing(ctx, "summary"); err != nil {
		return err
	}
	history := run.messages
	if must {
		// The model took less than this: half of it, the newest, is summed up.
		size := 0
		for _, m := range history {
			size += len(m)
		}
		history = tail(history, size/2)
	}
	history, err := run.expand(ctx, wire(append(slices.Clip(history), llm.User(summaryRequest))))
	if err != nil {
		return err
	}
	summary, err := summarize(ctx, run.client, run.session, run.set, history)
	if err != nil {
		if must || run.tokens() >= run.floor+run.limit()*3/2 || ctx.Err() != nil {
			return fmt.Errorf("summing up the session: %w", err)
		}
		log.Printf("agent %s: summing up the session: %v", run.agent.Slug, err)
		return nil
	}
	text := "Your summary of your earlier session:\n\n" + strings.TrimSpace(summary) + "\n\n"
	if run.first != "" {
		text += run.first
	} else {
		if agent, err := run.q.GetAgent(ctx, run.agent.Slug); err == nil {
			text += planNote(agent.Plan) // as it is now: the turn may have changed it
		}
		recap, err := run.recap(ctx)
		if err != nil {
			return err
		}
		text += recap + midTurn + " about the events below, which you already read: your summary says what you did about them. Go on from where you were. " + run.describe(ctx, run.t.events)
	}
	var next db.AgentSession
	err = pgx.BeginFunc(ctx, run.r.Pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		if _, err := q.LockSession(ctx, run.session.ID); errors.Is(err, pgx.ErrNoRows) {
			return errSessionClosed
		} else if err != nil {
			return err
		}
		if err := q.CloseSessionByID(ctx, run.session.ID); err != nil {
			return err
		}
		// The new session keeps the model. Its prompt has the files as they
		// are now, and only changes if they did, so the cache still serves it.
		if next, err = q.CreateSession(ctx, db.CreateSessionParams{
			AgentSlug: run.session.AgentSlug, System: system(run.agent, run.current), Tools: allTools.defs, ToolsSeen: run.seen,
			ProviderSlug: run.session.ProviderSlug, Model: run.session.Model, Effort: run.session.Effort, Files: versions(run.current),
			EngineKind: run.session.EngineKind,
		}); err != nil {
			return err
		}
		if err := q.AddMessage(ctx, db.AddMessageParams{SessionID: next.ID, Seq: 1, Body: string(llm.User(text)), TurnID: &run.turn.ID}); err != nil {
			return err
		}
		return q.MoveTurn(ctx, db.MoveTurnParams{ID: run.turn.ID, SessionID: next.ID})
	})
	if err != nil {
		return err
	}
	run.session, run.first = next, ""
	run.messages, run.seqs = []json.RawMessage{llm.System(run.head() + next.System), llm.User(text)}, []int32{0, 1}
	run.seq, run.counted, run.added = 1, 0, len(text)
	run.floor = run.tokens() // what the turn is about may be long by itself
	return nil
}

// tail keeps the system prompt and the last messages that fit in a size,
// starting at a user message, for a summary that must fit.
func tail(messages []json.RawMessage, size int) []json.RawMessage {
	from := len(messages)
	for i := len(messages) - 1; i > 0 && size > 0; i-- {
		size -= len(messages[i])
		var m struct {
			Role string `json:"role"`
		}
		if json.Unmarshal(messages[i], &m) == nil && m.Role == "user" {
			from = i
		}
	}
	if from >= len(messages) {
		return messages[:1]
	}
	return append([]json.RawMessage{messages[0]}, messages[from:]...)
}

func openSession(ctx context.Context, q *db.Queries, agent db.Agent, engine db.Engine, files []promptFile, seen []byte) (db.AgentSession, error) {
	session, err := q.OpenSession(ctx, agent.Slug)
	if !errors.Is(err, pgx.ErrNoRows) {
		return session, err
	}
	return q.CreateSession(ctx, db.CreateSessionParams{
		AgentSlug:    agent.Slug,
		System:       system(agent, files),
		Tools:        allTools.defs, // history, not read again: what the agent has is in tools_seen
		ToolsSeen:    seen,
		ProviderSlug: *engine.ProviderSlug, // plugged: begin leaves an unplugged agent
		Model:        engine.Model,
		Effort:       engine.Effort,
		Files:        versions(files),
		EngineKind:   engine.Kind,
	})
}

// summarize asks the model to sum up a session, given its messages as they
// go to a model, with the request for the summary at the end.
func summarize(ctx context.Context, client llm.Client, session db.AgentSession, set toolset, messages []json.RawMessage) (string, error) {
	reply, err := client.Chat(ctx, llm.Request{
		Model:    session.Model,
		Effort:   session.Effort,
		Tools:    json.RawMessage(set.defs),
		Messages: messages,
	})
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(reply.Content) == "" {
		return "", errors.New("the model wrote no summary")
	}
	return reply.Content, nil
}

var errSessionClosed = errors.New("the session was closed during the turn")

// wire is the conversation as it goes to a model. What is saved is what
// happened; what is sent must also be something every provider takes: no
// two user messages in a row (some refuse that), and no call of a tool left
// without a result (all refuse that). The same messages always give the same
// bytes, so a provider's cache still serves them.
func wire(messages []json.RawMessage) []json.RawMessage {
	type head struct {
		Role       string          `json:"role"`
		Content    json.RawMessage `json:"content"`
		ToolCallID string          `json:"tool_call_id"`
		ToolCalls  []llm.ToolCall  `json:"tool_calls"`
	}
	out := make([]json.RawMessage, 0, len(messages))
	var open []string // calls waiting for their results, in order
	text, joined := "", false
	answer := func() {
		for _, id := range open {
			out = append(out, llm.ToolResult(id, nexus+"no result was kept for this call: it was interrupted. It may or may not have happened."))
		}
		open = nil
	}
	for _, raw := range messages {
		var m head
		if json.Unmarshal(raw, &m) != nil {
			out, joined = append(out, raw), false
			continue
		}
		if m.Role == "tool" {
			for i, id := range open {
				if id == m.ToolCallID {
					open = append(open[:i], open[i+1:]...)
					out, joined = append(out, raw), false
					break
				}
			}
			continue // a result that no call asked for is not sent
		}
		answer()
		var said string
		if m.Role == "user" && json.Unmarshal(m.Content, &said) == nil {
			if joined {
				text += "\n\n" + said
				out[len(out)-1] = llm.User(text)
			} else {
				text, joined = said, true
				out = append(out, raw)
			}
			continue
		}
		joined = false
		for _, call := range m.ToolCalls {
			open = append(open, call.ID)
		}
		out = append(out, raw)
	}
	answer()
	return out
}

// person is who made an event, as an agent is told: what their profile says.
type person struct {
	Handle string `json:"handle"`
	Name   string `json:"name,omitempty"`
	Bio    string `json:"bio,omitempty"`
}

// maxBio is the most of a profile's bio an event carries.
const maxBio = 500

// describe turns events into a message, with the profile of each person who
// made one, so that the agent knows who wrote.
func (run *run) describe(ctx context.Context, events []db.Event) string {
	people := map[string]*person{}
	for _, e := range events {
		if e.Person == "" || people[e.Person] != nil {
			continue
		}
		people[e.Person] = &person{Handle: e.Person}
		if p, err := run.q.GetProfile(ctx, e.Person); err == nil {
			people[e.Person] = &person{Handle: p.Handle, Name: p.Name, Bio: short(strings.TrimSpace(p.Bio), maxBio)}
		}
	}
	return describe(events, people)
}

// describe turns events into a message. JSON keeps an event's text from
// passing for another event.
func describe(events []db.Event, people map[string]*person) string {
	var sb strings.Builder
	sb.WriteString("New events:\n")
	for _, e := range events {
		sb.Write(llm.JSON(struct {
			ID      string  `json:"id"`
			Type    string  `json:"type"`
			Source  string  `json:"source"`
			Person  *person `json:"person,omitempty"`
			At      string  `json:"at"`
			Context string  `json:"context"`
		}{e.ID, e.EventType, e.Source, people[e.Person], e.CreatedAt.In(time.Local).Format(time.RFC3339), e.Context})) // the zone of the clock line
		sb.WriteByte('\n')
	}
	return sb.String()
}

// notice tells of something about an agent that a person should know: an
// event nexus.agent.<slug>.<kind>, in the person's words, for whoever
// listens; and, if the setting alerts_whatsapp says where, the same sentence
// on WhatsApp, sent by Nexus itself, since the agent may be the one that
// can't speak. It is in Nexus's language.
func (r *Runner) notice(ctx context.Context, slug, kind string, text Words) {
	q := db.New(r.Pool)
	Notice(ctx, q, slug, kind, text.In(Language(ctx, q)))
}

// Notice tells a person something about an agent, as the runner does.
func Notice(ctx context.Context, q *db.Queries, slug, kind, text string) {
	ctx = context.WithoutCancel(ctx)
	_, err := q.CreateEvent(ctx, db.CreateEventParams{
		EventType: "nexus.agent." + slug + "." + kind, Context: clean(text), Source: "nexus",
	})
	if err != nil {
		log.Printf("agent %s: notice %s: %v", slug, kind, err)
	}
	settings, err := q.ListSettings(ctx)
	if err != nil {
		log.Printf("agent %s: notice %s: %v", slug, kind, err)
		return
	}
	for _, s := range settings {
		number, to, ok := strings.Cut(s.Value, ":")
		if s.Key != "alerts_whatsapp" || !ok {
			continue
		}
		_, err := q.CreateEvent(ctx, db.CreateEventParams{
			EventType: "whatsapp." + strings.TrimSpace(number) + ".send", Source: "nexus",
			Context: string(llm.JSON(map[string]string{"to": strings.TrimSpace(to), "text": nexus + clean(text)})),
		})
		if err != nil {
			log.Printf("agent %s: notice %s on WhatsApp: %v", slug, kind, err)
		}
	}
}

// clean drops NUL, which Postgres text can't hold.
func clean(s string) string { return strings.ReplaceAll(s, "\x00", "") }
