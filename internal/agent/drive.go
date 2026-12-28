package agent

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"nexus/internal/connection/ssh"
	"nexus/internal/db"
	"nexus/internal/engine"
	"nexus/internal/engine/claude"
	"nexus/internal/llm"
	providers "nexus/internal/provider"
)

// An agent on an engine of kind claude is driven, not looped: the loop is
// the Claude Agent SDK's, in the motor, and what Nexus does is what it does
// for any agent around that loop. It says what arrived, in the same words;
// it runs the calls of its own tools, with the same journal, so that what a
// call creates is created once; it keeps what was said and done, so that a
// turn reads the same on its page; and it stops, nudges and reviews by the
// same rules. What it doesn't do is keep the conversation the model reads,
// or sum it up: the SDK does both.

// Motor is where the engines that aren't Nexus's own run: the Claude Agent
// SDK, Codex, OpenCode and Antigravity. The sign-in of a person's plan is
// kept there, by the engine of a kind made for it, for a provider (home).
type Motor interface {
	Run(ctx context.Context, start claude.Start, shell claude.Shell) (SDKRun, error)
	Health(ctx context.Context) (claude.Versions, error)
	Models(ctx context.Context, kind, home string) ([]claude.Model, error)
	SignIn(ctx context.Context, kind, home string) (claude.SignInCode, error)
	PasteCode(ctx context.Context, kind, home, code string) (claude.Account, error)
	Account(ctx context.Context, kind, home string) (claude.Account, error)
	Limits(ctx context.Context, kind, home string) (claude.Plan, error)
	SignOut(ctx context.Context, kind, home string) error
}

// SDKRun is a run of the SDK for one turn: claude.Run is the real one.
type SDKRun interface {
	Next(ctx context.Context) (claude.Frame, error)
	Say(ctx context.Context, text string, images []claude.Image) error
	Result(ctx context.Context, id int, text string, images []claude.Image, failed bool) error
	Interrupt(ctx context.Context) error
	End(ctx context.Context) error
	Close()
}

// MotorAt is the motor at a URL, or nil if there is none.
func MotorAt(url, token string) Motor {
	if url == "" {
		return nil
	}
	return motorHost{claude.Host{URL: url, Token: token}}
}

type motorHost struct{ claude.Host }

func (m motorHost) Run(ctx context.Context, start claude.Start, shell claude.Shell) (SDKRun, error) {
	r, err := m.Host.Run(ctx, start, shell)
	if err != nil {
		return nil, err
	}
	return r, nil
}

const (
	// kindClaude is the kind of the engines that are the Claude Agent SDK,
	// kindCodex of those that are OpenAI's Codex, kindOpenCode of those
	// that are OpenCode, and kindAntigravity of Google's Antigravity.
	kindClaude      = "claude"
	kindCodex       = "codex"
	kindOpenCode    = "opencode"
	kindAntigravity = "antigravity"
	// nexusTool is what the SDK puts in front of the name of a tool of
	// Nexus's, which reaches the model as a tool of the MCP server "nexus".
	nexusTool = "mcp__nexus__"
	// builtinOutput is how much of the result of one of Claude Code's own
	// tools is kept in a turn's journal.
	builtinOutput = 20_000
	// interruptWait is how long a run that was told to stop has to say so.
	interruptWait = 30 * time.Second
	// lostSession is what Claude Code says of a conversation it can't find,
	// and lostThread what Codex says.
	lostSession = "No conversation found"
	lostThread  = "no rollout found"
)

// inMotor tells whether an engine of a kind runs in the motor.
func inMotor(kind string) bool { return engine.InMotor(kind) }

// withoutSide are the tools an agent on the SDK doesn't have: they ask the
// model apart, by its API, which a plan's token is not for, and the model
// sees an image itself with fs_see.
var withoutSide = []string{"fs_look"}

// sdkTools are the agent's tools as the SDK gets them.
func (run *run) sdkTools() ([]claude.Tool, error) {
	var out []claude.Tool
	for _, t := range run.set.tools {
		if slices.Contains(withoutSide, t.name) {
			continue
		}
		var def struct {
			Function struct {
				Description string          `json:"description"`
				Parameters  json.RawMessage `json:"parameters"`
			} `json:"function"`
		}
		if err := json.Unmarshal([]byte(t.def), &def); err != nil {
			return nil, fmt.Errorf("the tool %s: %w", t.name, err)
		}
		out = append(out, claude.Tool{Name: t.name, Description: def.Function.Description, Schema: def.Function.Parameters})
	}
	return out, nil
}

// sdkSystem is what the agent is told before anything, on the SDK: what
// Nexus tells any agent, how its tools are called here, and the session's
// own prompt.
func (run *run) sdkSystem(place *db.Connection, dir string) string {
	return run.sdkHead(place, dir) + run.session.System
}

// sdkHead is what comes before the session's own prompt, on the SDK.
func (run *run) sdkHead(place *db.Connection, dir string) string {
	var sb strings.Builder
	sb.WriteString(run.preamble)
	prefix := nexusTool
	if run.engine.Kind == kindOpenCode {
		prefix = "" // there the model has Nexus's tools by their own names
	} else {
		sb.WriteString("Here your Nexus tools have the prefix " + nexusTool + ": where a text says emit, call " + nexusTool + "emit, and the same for the others.\n")
	}
	if !run.agent.Service {
		sb.WriteString("What you write as text is shown to who watches you work, as you go, and reaches no one else: speak to people only with " + prefix + "emit, and in a question with " + prefix + "question_say.\n")
	}
	if place != nil {
		where := "its home"
		if dir != "" {
			where = "the folder " + oneLine(dir)
		}
		fmt.Fprintf(&sb, "You run on %s, in %s, with Claude Code's tools for the work on that machine: Bash, Read, Edit, Write, Glob, Grep. "+
			"For everything else Nexus's tools come first, and are the only way:\n"+
			"- A web page: Nexus's browser (%[3]sbrowser_open, then browser_read, browser_click, browser_type, browser_mouse, browser_see), which the owner sees and can take over, "+
			"or %[3]sweb_fetch to just read one. Never install, run or look for a browser of that machine's own (Playwright, Puppeteer, Selenium, Chrome, Chromium): it is refused.\n"+
			"- Notes and memory: Nexus's files (%[3]sfs_read, %[3]sfs_write, %[3]sfs_append), not files on that machine.\n"+
			"- A plan of the work: %[3]splan. Work for someone else, or to hand over: %[3]stask_save or an event to another agent.\n"+
			"- Images and files for people: put them in Nexus's files (%[3]sssh_download, or %[3]sfs_write) and send them with %[3]semit.\n",
			place.Slug, where, nexusTool)
	}
	sb.WriteString("\n")
	return sb.String()
}

// promptSum is the sum of what Nexus says at the start of a conversation of
// the SDK: the engine's instructions, if its owner wrote any, and the system.
func promptSum(instructions, system string) string {
	sum := sha256.Sum256([]byte(instructions + "\x00" + system))
	return hex.EncodeToString(sum[:])
}

// promptChanged starts that note.
const promptChanged = nexus + "What Nexus tells you at the start of this conversation changed"

// promptNote tells the model what Nexus says at the start of its
// conversation now, when that changed since the conversation began: Claude
// Code keeps the words it began with at the top, and they can't change
// there. The files stay out: they are told apart when they change.
func (run *run) promptNote(place *db.Connection, dir, instructions string) string {
	own := run.session.System
	if i := strings.Index(own, filesTitle); i >= 0 {
		own = own[:i]
	}
	text := run.sdkHead(place, dir) + own
	if instructions != "" {
		text = instructions + "\n\n" + text
	}
	return promptChanged + " since it began, and the version at the top is the old one. " +
		"This is how it reads now, and it counts over the one at the top, from now on, even where you did otherwise before:\n\n" + text
}

// place is where the agent works, if it works somewhere it may use now.
func (run *run) place(ctx context.Context) (*db.Connection, string, error) {
	if run.agent.EnvironmentSlug == nil || run.agent.Service {
		return nil, "", nil
	}
	servers, err := run.q.AgentConnections(ctx, db.AgentConnectionsParams{Agent: run.agent.Slug, Kind: "ssh"})
	if err != nil {
		return nil, "", err
	}
	for _, s := range servers {
		if s.Slug == *run.agent.EnvironmentSlug {
			return &s, run.agent.Workdir, nil
		}
	}
	return nil, "", fmt.Errorf("the environment %s, where the agent works, is off: turn it on, or take the agent out of it", *run.agent.EnvironmentSlug)
}

// drive is the turn of an agent on the SDK.
func (run *run) drive(ctx context.Context) error {
	if run.turn.ID == "" {
		return nil // the session closed as the turn began
	}
	if run.r.Motor == nil {
		return fmt.Errorf("an engine of kind %s runs in the motor, which isn't set up here: Nexus needs NEXUS_ENGINE_URL and the motor it names", run.engine.Kind)
	}
	// What to say first: the turn's opening, or, for a turn that goes on,
	// what the engine didn't read before it stopped, and the note that says
	// it was interrupted, which is the last thing saved.
	opening := run.first
	if opening != "" {
		if err := run.say(ctx); err != nil {
			return err
		}
	} else if told, err := run.told(ctx); err != nil {
		return err
	} else if told != "" {
		opening = told
	} else {
		note := nexus + "This turn goes on now."
		if err := run.append(ctx, llm.User(note), nil); err != nil {
			return err
		}
		opening = note
	}
	err := run.driveOnce(ctx, opening)
	if err != nil && run.session.EngineSession != "" && (strings.Contains(err.Error(), lostSession) || strings.Contains(err.Error(), lostThread)) && ctx.Err() == nil {
		// The conversation isn't where the SDK kept it: a motor that lost
		// its disk, or an agent that now works elsewhere. It starts again
		// there, told so, with its files as they are.
		log.Printf("agent %s: its conversation in the SDK is gone, it starts another: %v", run.agent.Slug, err)
		if err := run.q.SetEngineSession(ctx, db.SetEngineSessionParams{ID: run.session.ID, EngineSession: ""}); err != nil {
			return err
		}
		run.session.EngineSession = ""
		told, err := run.told(ctx) // all of the turn: the new conversation has none of it
		if err != nil {
			return err
		}
		note := nexus + "The conversation you had before could not be found where it was kept, so you start afresh here. Your files and your memory are as you left them: read what you need."
		if err := run.append(ctx, llm.User(note), nil); err != nil {
			return err
		}
		return run.driveOnce(ctx, note+"\n\n"+told)
	}
	return err
}

// told is what Nexus told the model in this turn that the engine's
// conversation is not known to have: all of it, if the conversation is new.
func (run *run) told(ctx context.Context) (string, error) {
	fresh := run.session.EngineSession == ""
	after := run.session.EngineHeard
	if fresh {
		after = 0
	}
	texts, err := run.q.TurnTold(ctx, db.TurnToldParams{TurnID: &run.turn.ID, After: after})
	if err != nil {
		return "", err
	}
	if fresh {
		// A new conversation begins with what Nexus says now.
		texts = slices.DeleteFunc(texts, func(text string) bool { return strings.HasPrefix(text, promptChanged) })
	}
	if len(texts) > 1 {
		// It may have read some of it and stopped before it wrote a word.
		texts = append(texts, nexus+"Some of this may be in the conversation already: an event with the same id is the same event, told again.")
	}
	return strings.Join(texts, "\n\n"), nil
}

// use is a call the model made: where it is in the conversation, which is
// what names what it creates, and whether its result is known.
type use struct {
	name, input string
	reply       string // the reply of the model it came in
	nexus       bool   // one of Nexus's tools, which Nexus runs; else Claude Code's
	at          int32
	index       int
	answered    bool
}

// driven is a run under way.
type driven struct {
	run     *run
	sdk     SDKRun
	uses    map[string]*use
	order   []string        // the ids of the uses, as they came
	waiting []claude.Frame  // calls that came before the message that made them
	begun   map[string]bool // the calls to the model that said something
	counted map[string]bool // those whose tokens are kept
	said    int32           // where the last thing the model wrote or called is kept; 0 if it wrote nothing yet
	wrote   int             // tokens its calls told as written since the last result
	wroteAt int32           // where the last of those is kept
	stopped string          // why the run was told to stop; "" if it wasn't
	off     bool            // the agent was switched off
	unread  []unread
}

// unread is a message that Nexus said to the engine and that the engine is
// not known to have read.
type unread struct {
	seq   int32
	calls int // how many calls to the model must begin until it is sure
}

// A message said to an engine that waits is read by the next call to the
// model. One said while it works may have come just after a call began, and
// is sure to be read only by the one after; Codex and Antigravity read it
// when their round is over, which no call tells.
const (
	atOnce     = 1
	whileWorks = 2
	afterRound = math.MaxInt
)

// say says to the engine what the session has as its last message.
func (d *driven) say(ctx context.Context, text string, calls int) error {
	if err := d.sdk.Say(ctx, text, nil); err != nil {
		return fmt.Errorf("%w: %v", claude.ErrDown, err)
	}
	d.unread = append(d.unread, unread{d.run.seq, calls})
	return nil
}

// called counts a call to the model, which read what waited for it.
func (d *driven) called(ctx context.Context) error {
	n := 0
	for i := range d.unread {
		if d.unread[i].calls--; d.unread[i].calls <= 0 && n == i {
			n++
		}
	}
	return d.read(ctx, n)
}

// read keeps that the engine read the first n of the messages it had not.
func (d *driven) read(ctx context.Context, n int) error {
	if n <= 0 {
		return nil
	}
	heard := d.unread[n-1].seq
	d.unread = d.unread[n:]
	return d.run.q.SetEngineHeard(ctx, db.SetEngineHeardParams{ID: d.run.session.ID, EngineHeard: heard})
}

func (run *run) driveOnce(ctx context.Context, opening string) error {
	tools, err := run.sdkTools()
	if err != nil {
		return err
	}
	codex, opencode, antigravity := run.engine.Kind == kindCodex, run.engine.Kind == kindOpenCode, run.engine.Kind == kindAntigravity
	claudeCode := !codex && !opencode && !antigravity
	var place *db.Connection
	var dir string
	if claudeCode {
		// Codex, OpenCode and Antigravity run in the motor, wherever their
		// agent works: there the agent has Nexus's tools for its servers, as
		// on Nexus's own engine.
		if place, dir, err = run.place(ctx); err != nil {
			return err
		}
	}
	provider, err := run.q.GetProvider(ctx, run.session.ProviderSlug)
	if err != nil {
		return err
	}
	signIn := providers.Kinds[provider.Kind].SignIn
	switch {
	case provider.ApiKey == nil && signIn:
		return fmt.Errorf("provider %s isn't signed in: sign in on the Providers page", provider.Slug)
	case provider.ApiKey == nil:
		return fmt.Errorf("provider %s has no key", provider.Slug)
	}
	auth := map[string]string{"ANTHROPIC_API_KEY": *provider.ApiKey}
	switch {
	case signIn:
		auth = map[string]string{} // the sign-in is in the motor, in the provider's home
	case opencode:
		auth = map[string]string{"key": *provider.ApiKey} // OpenCode itself calls the provider with it
	case codex:
		auth = map[string]string{"CODEX_API_KEY": *provider.ApiKey}
	case provider.Kind == "claude":
		auth = map[string]string{"CLAUDE_CODE_OAUTH_TOKEN": *provider.ApiKey}
	}
	start := claude.Start{
		Agent: run.agent.Slug, Model: run.session.Model, Effort: run.session.Effort,
		System: run.sdkSystem(place, dir), Resume: run.session.EngineSession, Auth: auth, Tools: tools,
		Instructions: strings.TrimSpace(run.engine.Instructions),
	}
	if codex || antigravity {
		start.Kind, start.Home = run.engine.Kind, provider.Slug
	}
	if opencode {
		k := providers.Kinds[provider.Kind]
		start.Kind, start.Provider = kindOpenCode, &claude.Provider{Kind: "compatible", BaseURL: k.BaseURL}
		if k.Anthropic {
			start.Provider = &claude.Provider{Kind: "anthropic"}
		}
	}
	var shell claude.Shell
	if place != nil {
		start.Place = &claude.Place{Dir: dir}
		atLeast := ""
		if v, err := run.r.Motor.Health(ctx); err == nil {
			atLeast = v.Claude
		}
		server := *place
		shell = func(ctx context.Context, args []string, env map[string]string, stdin io.Reader, stdout io.Writer) (int, string, error) {
			// The variables go first, a line each, and never on the command line.
			var head strings.Builder
			for _, name := range slices.Sorted(maps.Keys(env)) {
				head.WriteString(name + "=" + env[name] + "\n")
			}
			head.WriteString("\n")
			r, err := ssh.Stream(ctx, server, ssh.ClaudeCode(dir, atLeast, args), io.MultiReader(strings.NewReader(head.String()), stdin), stdout)
			if r.Info != nil {
				run.t.learned(&server, r.Info)
			}
			return r.ExitCode, r.Stderr, err
		}
	}
	// Claude Code records what it is told at the start of a conversation and
	// keeps it at the top (see deploy/motor), so that the cache holds from
	// one turn to the next: what Nexus says there that changed since is told
	// in a message.
	sum := ""
	if claudeCode {
		sum = promptSum(start.Instructions, start.System)
		if run.session.EngineSession != "" && run.session.EnginePrompt != "" && run.session.EnginePrompt != sum {
			note := run.promptNote(place, dir, start.Instructions)
			if err := run.append(ctx, llm.User(note), nil); err != nil {
				return err
			}
			opening += "\n\n" + note
		}
	}
	if err := run.doing(ctx, "model"); err != nil {
		return err
	}
	sdk, err := run.r.Motor.Run(ctx, start, shell)
	if err != nil {
		return err
	}
	defer sdk.Close()
	d := &driven{run: run, sdk: sdk, uses: map[string]*use{}, begun: map[string]bool{}, counted: map[string]bool{}}
	if err := d.say(ctx, opening, atOnce); err != nil {
		return err
	}
	if sum != run.session.EnginePrompt {
		if err := run.q.SetEnginePrompt(ctx, db.SetEnginePromptParams{ID: run.session.ID, EnginePrompt: sum}); err != nil {
			return err
		}
		run.session.EnginePrompt = sum
	}
	return d.listen(ctx)
}

// listen takes what the run says until the turn ends. Between two things it
// says, it looks at whether the turn was told to stop.
func (d *driven) listen(ctx context.Context) error {
	type said struct {
		frame claude.Frame
		err   error
	}
	readCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	frames := make(chan said)
	go func() {
		for {
			f, err := d.sdk.Next(readCtx)
			select {
			case frames <- said{f, err}:
			case <-readCtx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	var deadline <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline:
			return d.ended(ctx) // it never said it stopped: it is stopped all the same
		case <-tick.C:
			if d.stopped == "" && !d.off {
				if err := d.look(ctx); err != nil {
					return err
				}
				if d.stopped != "" || d.off {
					if err := d.sdk.Interrupt(ctx); err != nil {
						return d.ended(ctx)
					}
					deadline = time.After(interruptWait)
				}
			}
		case s := <-frames:
			if s.err != nil {
				if d.stopped != "" || d.off {
					return d.ended(ctx)
				}
				return s.err
			}
			done, err := d.take(ctx, s.frame)
			if err != nil || done {
				return err
			}
		}
	}
}

// look reads whether the turn was told to stop, or its agent switched off.
func (d *driven) look(ctx context.Context) error {
	run := d.run
	turn, err := run.q.GetTurn(ctx, run.turn.ID)
	if err != nil {
		return err
	}
	calls := run.turn.Calls
	run.turn = turn
	run.turn.Calls = max(calls, turn.Calls)
	if turn.Stop != nil {
		d.stopped = "stopped by " + *turn.Stop
		return nil
	}
	agent, err := run.q.GetAgent(ctx, run.agent.Slug)
	if err != nil {
		return err
	}
	d.off = !agent.Enabled
	return nil
}

// ended closes a run that was told to stop.
func (d *driven) ended(ctx context.Context) error {
	if d.off && d.stopped == "" {
		return errOff
	}
	return d.run.stop(ctx, d.stopped, "done")
}

// sdkMessage is a message of the SDK, as far as Nexus reads it.
type sdkMessage struct {
	Type      string   `json:"type"`
	Subtype   string   `json:"subtype"`
	SessionID string   `json:"session_id"`
	Parent    *string  `json:"parent_tool_use_id"`
	Error     string   `json:"error"`
	IsError   bool     `json:"is_error"`
	Result    string   `json:"result"`
	Errors    []string `json:"errors"`
	Queued    int      `json:"queued_turn_count"`
	Status    *int     `json:"api_error_status"`
	// Usage is of a result: all that the turn spent. Claude's SDK tells
	// what a call wrote before the call ends, so only this has it whole.
	Usage struct {
		Out int `json:"output_tokens"`
	} `json:"usage"`
	Message struct {
		ID      string          `json:"id"`
		Content json.RawMessage `json:"content"`
		Usage   struct {
			In      int `json:"input_tokens"`
			Out     int `json:"output_tokens"`
			Read    int `json:"cache_read_input_tokens"`
			Written int `json:"cache_creation_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

// block is a piece of a message's content.
type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
}

// take deals with one thing the run said. done says that the turn ended.
func (d *driven) take(ctx context.Context, f claude.Frame) (done bool, err error) {
	run := d.run
	switch f.Type {
	case "call":
		if id := d.useOf(f); id != "" {
			return false, d.call(ctx, f, id)
		}
		d.waiting = append(d.waiting, f) // its message comes next
		return false, nil
	case "done":
		// The run ended without saying how the turn did.
		if d.stopped != "" || d.off {
			return true, d.ended(ctx)
		}
		return true, fmt.Errorf("the engine (%s) ended the run before the turn did", engine.Kinds[run.engine.Kind].Name)
	case "limits":
		d.limits(ctx, f.Limits)
		return false, nil
	case "message":
	default:
		return false, nil
	}
	var m sdkMessage
	if err := json.Unmarshal(f.Message, &m); err != nil {
		return false, nil // something newer than this: not for Nexus
	}
	if m.SessionID != "" && m.SessionID != run.session.EngineSession {
		if err := run.q.SetEngineSession(ctx, db.SetEngineSessionParams{ID: run.session.ID, EngineSession: m.SessionID}); err != nil {
			return false, err
		}
		run.session.EngineSession = m.SessionID
	}
	if m.Parent != nil {
		return false, nil // what a subagent says to itself stays there
	}
	switch m.Type {
	case "assistant":
		if err := d.assistant(ctx, m); err != nil {
			return false, err
		}
		// The calls that were waiting for this message.
		waiting := d.waiting
		d.waiting = nil
		for _, w := range waiting {
			id := d.useOf(w)
			if id == "" {
				d.waiting = append(d.waiting, w)
				continue
			}
			if err := d.call(ctx, w, id); err != nil {
				return false, err
			}
		}
		return false, nil
	case "user":
		return false, d.results(ctx, m)
	case "result":
		return d.result(ctx, m)
	}
	return false, nil
}

// limits keeps what the plan said of its limits, for people to see. No turn
// fails for it.
func (d *driven) limits(ctx context.Context, limits []claude.Limit) {
	for _, l := range limits {
		if err := KeepLimit(ctx, d.run.q, d.run.session.ProviderSlug, l); err != nil && ctx.Err() == nil {
			log.Printf("agent %s: keeping the limit %s of %s: %v", d.run.session.AgentSlug, l.Name, d.run.session.ProviderSlug, err)
		}
	}
}

// KeepLimit keeps what a provider's plan said of one of its limits.
func KeepLimit(ctx context.Context, q *db.Queries, provider string, l claude.Limit) error {
	if l.Name == "" {
		return nil
	}
	set := db.SetLimitParams{ProviderSlug: provider, Name: l.Name, Used: l.Used, Status: l.Status}
	if l.ResetsAt > 0 {
		at := time.Unix(l.ResetsAt, 0)
		set.ResetsAt = &at
	}
	return q.SetLimit(ctx, set)
}

// refusal is what went wrong with a call to the model, by the name the engine
// gives it and what it says of it; nil for what is no refusal.
func refusal(name, says string) error {
	text := "the model's provider answered " + name
	switch name {
	case "rate_limit":
		return &llm.StatusError{Status: "429 rate limit (the plan's or the key's limit was reached)", Code: http.StatusTooManyRequests, Body: text}
	case "overloaded", "server_error", "unreachable":
		// Claude Code has one name for its servers failing and for not reaching them.
		if name == "unreachable" || strings.Contains(says, "Can't reach the API server") {
			return &llm.StatusError{Status: "no connection", Code: http.StatusServiceUnavailable,
				Body: "the model's provider can't be reached: the server of Nexus's engines may be without internet"}
		}
		return &llm.StatusError{Status: "529 " + name, Code: 529, Body: text}
	case "max_output_tokens", "unknown":
		return nil
	}
	return errors.New(text + ": check the provider's token or key, and its account")
}

// assistant keeps what the model said and called, and counts the call to it.
func (d *driven) assistant(ctx context.Context, m sdkMessage) error {
	run := d.run
	var blocks []block
	json.Unmarshal(m.Message.Content, &blocks)
	if id := m.Message.ID; m.Error != "" || id != "" && !d.begun[id] && len(blocks) > 0 {
		// It answered, if only with its reasoning or a refusal: it read what
		// waited. What has no blocks only tells tokens.
		d.begun[id] = true
		if err := d.called(ctx); err != nil {
			return err
		}
	}
	if m.Error != "" {
		// The model's account or its servers refused: some of it passes.
		var says strings.Builder
		for _, b := range blocks {
			says.WriteString(b.Text)
		}
		if err := refusal(m.Error, says.String()); err != nil {
			return err
		}
	}
	var text []string
	var calls []llm.ToolCall
	var ids []string
	for _, b := range blocks {
		switch b.Type {
		case "text":
			if strings.TrimSpace(b.Text) != "" {
				text = append(text, b.Text)
			}
		case "tool_use":
			call := llm.ToolCall{ID: b.ID, Type: "function"}
			call.Function.Name = strings.TrimPrefix(b.Name, nexusTool)
			call.Function.Arguments = string(b.Input)
			calls = append(calls, call)
			ids = append(ids, b.ID)
			d.uses[b.ID] = &use{reply: cmp.Or(m.Message.ID, b.ID), name: call.Function.Name, input: compact(b.Input), nexus: strings.HasPrefix(b.Name, nexusTool), index: len(calls) - 1}
			d.order = append(d.order, b.ID)
		}
	}
	// One call to the model may come in pieces: it counts once, and its
	// tokens go with the first piece that is kept.
	first := m.Message.ID != "" && !d.counted[m.Message.ID]
	if len(text) == 0 && len(calls) == 0 {
		// Only its reasoning, which stays with the SDK: the call counts with
		// the piece that comes next. Or, with no blocks, the tokens of a call
		// whose engine tells them when it ends, after what it wrote: they go
		// with the last of that.
		if u := m.Message.Usage; len(blocks) == 0 && first && d.said > 0 && u.In+u.Out+u.Read+u.Written > 0 {
			d.counted[m.Message.ID] = true
			d.wrote, d.wroteAt = d.wrote+u.Out, d.said
			in, out, cached := int32(u.In+u.Read+u.Written), int32(u.Out), int32(u.Read)
			return run.q.SetMessageTokens(ctx, db.SetMessageTokensParams{SessionID: run.session.ID, Seq: d.said, TokensIn: &in, TokensOut: &out, TokensCached: &cached})
		}
		return nil
	}
	message := map[string]any{"role": "assistant", "content": strings.Join(text, "\n\n")}
	if len(calls) > 0 {
		message["tool_calls"] = calls
	}
	var meta db.AddMessageParams
	var also func(q *db.Queries) error
	if first {
		d.counted[m.Message.ID] = true
		u := m.Message.Usage
		in, out, cached := int32(u.In+u.Read+u.Written), int32(u.Out), int32(u.Read)
		meta = db.AddMessageParams{TokensIn: &in, TokensOut: &out, TokensCached: &cached}
		also = func(q *db.Queries) error { return q.TurnCalled(ctx, run.turn.ID) }
	}
	if err := run.append(ctx, llm.JSON(message), also, meta); err != nil {
		return err
	}
	d.said = run.seq
	if first {
		d.wrote, d.wroteAt = d.wrote+m.Message.Usage.Out, run.seq
	}
	for _, id := range ids {
		d.uses[id].at = run.seq
	}
	if first {
		run.turn.Calls++
	}
	if len(calls) == 0 {
		return run.doing(ctx, "model")
	}
	return nil
}

func compact(raw json.RawMessage) string {
	var buf bytes.Buffer
	if json.Compact(&buf, raw) != nil {
		return string(raw)
	}
	return buf.String()
}

// useOf finds which of the model's calls a call that reached Nexus is: by
// the id the SDK gave it, or else the first of that tool, with those
// arguments, that has no result yet. "" if its message has not come.
func (d *driven) useOf(f claude.Frame) string {
	var meta map[string]any
	json.Unmarshal(f.Meta, &meta)
	for _, key := range []string{"claudecode/toolUseId", "toolUseId", "tool_use_id"} {
		if id, _ := meta[key].(string); id != "" {
			if u := d.uses[id]; u != nil && !u.answered {
				return id
			}
			return ""
		}
	}
	name, input := strings.TrimPrefix(f.Name, nexusTool), compact(f.Input)
	loose := ""
	for _, id := range d.order {
		u := d.uses[id]
		if u.answered || !u.nexus || u.name != name {
			continue
		}
		if u.input == input {
			return id
		}
		if loose == "" {
			loose = id
		}
	}
	return loose
}

// call runs a call of one of Nexus's tools, keeps its result and answers it.
func (d *driven) call(ctx context.Context, f claude.Frame, id string) error {
	run, u := d.run, d.uses[id]
	u.answered = true
	call := llm.ToolCall{ID: id, Type: "function"}
	call.Function.Name, call.Function.Arguments = u.name, string(f.Input)
	began := time.Now()
	result, err := run.call(ctx, call, u.at, u.index)
	if err != nil {
		return err
	}
	took := int32(time.Since(began).Milliseconds())
	message := run.result(id, result)
	images, err := run.sdkImages(ctx, message)
	if err != nil {
		return err
	}
	if err := run.append(ctx, message, nil, db.AddMessageParams{TookMs: &took}); err != nil {
		return err
	}
	if err := d.sdk.Result(ctx, f.ID, result, images, strings.HasPrefix(result, "error:")); err != nil {
		return fmt.Errorf("%w: %v", claude.ErrDown, err)
	}
	run.repeats(u.reply, u.name, u.input, result, imagesOf(message))
	if run.same >= sameStop && d.stopped == "" {
		// Going in circles: the run is told to stop, and the turn ends as one that was stopped.
		d.stopped = fmt.Sprintf("it made the same call %d times in a row with the same result: %s", run.same, brief(call))
		if err := d.sdk.Interrupt(ctx); err != nil {
			return run.stop(ctx, d.stopped, "pending")
		}
		return nil
	}
	if err := run.doing(ctx, "model"); err != nil {
		return err
	}
	return d.arrived(ctx)
}

// sdkImages are the images a result put in the conversation, for the model.
func (run *run) sdkImages(ctx context.Context, message json.RawMessage) ([]claude.Image, error) {
	seen := imagesOf(message)
	if len(seen) == 0 {
		return nil, nil
	}
	ids := make([]string, len(seen))
	for i, s := range seen {
		ids[i] = s.ID
	}
	rows, err := run.q.SeenImages(ctx, ids)
	if err != nil {
		return nil, err
	}
	var out []claude.Image
	for _, id := range ids {
		for _, r := range rows {
			if r.ID == id {
				out = append(out, claude.Image{MediaType: "image/jpeg", Data: base64.StdEncoding.EncodeToString(r.Data)})
			}
		}
	}
	return out, nil
}

// arrived tells the model of the events that came while it worked, which
// join the turn, up to its limit.
func (d *driven) arrived(ctx context.Context) error {
	run := d.run
	more := maxEvents - len(run.t.events)
	if more <= 0 || len(d.waiting) > 0 {
		return nil
	}
	arrived, err := run.q.Inbox(ctx, db.InboxParams{Agent: run.agent.Slug, MaxEvents: int32(more)})
	if err != nil || len(arrived) == 0 {
		return err
	}
	run.t.take(arrived)
	ids := make([]string, len(arrived))
	for i, e := range arrived {
		ids[i] = e.ID
	}
	note := "While you worked, more arrived. " + run.describe(ctx, arrived)
	err = run.append(ctx, llm.User(note), func(q *db.Queries) error {
		return q.TakeEvents(ctx, db.TakeEventsParams{TurnID: &run.turn.ID, Agent: run.agent.Slug, Ids: ids})
	})
	if err != nil {
		return err
	}
	calls := whileWorks
	if run.engine.Kind == kindCodex || run.engine.Kind == kindAntigravity {
		calls = afterRound
	}
	return d.say(ctx, note, calls)
}

// results keeps the results of Claude Code's own tools, which ran where the
// agent works: those of Nexus's tools were kept as they were answered.
func (d *driven) results(ctx context.Context, m sdkMessage) error {
	var blocks []block
	if json.Unmarshal(m.Message.Content, &blocks) != nil {
		return nil // a plain text: what Nexus itself said
	}
	for _, b := range blocks {
		u := d.uses[b.ToolUseID]
		if b.Type != "tool_result" || u == nil || u.answered {
			continue
		}
		u.answered = true
		text := flat(b.Content)
		if r := []rune(text); len(r) > builtinOutput {
			text = string(r[:builtinOutput/2]) + fmt.Sprintf("\n[... %d characters cut here, in what Nexus keeps: the model got all of it ...]\n", len(r)-builtinOutput) + string(r[len(r)-builtinOutput/2:])
		}
		if err := d.run.append(ctx, llm.ToolResult(b.ToolUseID, clean(text)), nil); err != nil {
			return err
		}
	}
	return d.run.doing(ctx, "model")
}

// flat is the text of a tool's result, which is a text or pieces of content.
func flat(content json.RawMessage) string {
	var text string
	if json.Unmarshal(content, &text) == nil {
		return text
	}
	var parts []block
	if json.Unmarshal(content, &parts) != nil {
		return string(content)
	}
	var out []string
	for _, p := range parts {
		switch p.Type {
		case "text":
			out = append(out, p.Text)
		case "image":
			out = append(out, "(an image)")
		default:
			out = append(out, "("+p.Type+")")
		}
	}
	return strings.Join(out, "\n")
}

// result is the model having nothing more to do: the turn ends, unless
// Nexus has something to ask first, or more is waiting to be read.
func (d *driven) result(ctx context.Context, m sdkMessage) (done bool, err error) {
	run := d.run
	if more := m.Usage.Out - d.wrote; more > 0 && d.wroteAt > 0 {
		if err := run.q.AddMessageWritten(ctx, db.AddMessageWrittenParams{SessionID: run.session.ID, Seq: d.wroteAt, More: int32(more)}); err != nil {
			return true, err
		}
	}
	d.wrote, d.wroteAt = 0, 0
	if d.stopped != "" || d.off {
		if strings.HasPrefix(d.stopped, "it made the same call") {
			return true, run.stop(ctx, d.stopped, "pending")
		}
		return true, d.ended(ctx)
	}
	if m.Subtype != "success" || m.IsError {
		why := strings.Join(m.Errors, "; ")
		if why == "" {
			why = m.Result
		}
		if m.Status != nil && *m.Status > 0 {
			// The API's own answer: whether it passes is read from its code.
			return true, &llm.StatusError{Status: fmt.Sprintf("%d", *m.Status), Code: *m.Status, Body: clean(why)}
		}
		return true, fmt.Errorf("the engine (%s) ended the turn with %s: %s", engine.Kinds[run.engine.Kind].Name, m.Subtype, clean(why))
	}
	if err := d.read(ctx, len(d.unread)-m.Queued); err != nil {
		return true, err
	}
	if m.Queued > 0 {
		return false, nil // what Nexus said meanwhile is read next
	}
	// Before it ends in silence: did it mean to answer who wrote? And
	// before a long one ends: is what it delivered right?
	note, err := run.nudge(ctx, llm.Reply{Content: m.Result})
	if err != nil {
		return true, err
	}
	var asked func(q *db.Queries) error
	if note == "" {
		if note, err = run.review(ctx); err != nil {
			return true, err
		}
		if note != "" {
			asked = func(q *db.Queries) error { return q.TurnReviewed(ctx, run.turn.ID) }
		}
	}
	if note != "" {
		if err := run.append(ctx, llm.User(note), asked); err != nil {
			return true, err
		}
		run.turn.Reviewed = run.turn.Reviewed || asked != nil
		if err := d.say(ctx, note, atOnce); err != nil {
			return true, err
		}
		return false, run.doing(ctx, "model")
	}
	d.sdk.End(ctx)
	return true, run.finish(ctx)
}
