// Package claude is Nexus's side of the engine of kind claude: the Claude
// Agent SDK, which runs apart, in the motor (deploy/motor). For each turn of
// an agent Nexus opens a run there: it says who the agent is and what
// arrived, and gets what the model said and the tools of Nexus it called,
// whose results it sends back. The loop is the SDK's.
//
// An agent that works in an environment has Claude Code itself there: the
// motor asks for it to be started, and Nexus, which has the SSH, starts it
// and carries its input and output.
package claude

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// Host is the motor.
type Host struct {
	URL   string // like http://motor:9444; empty if there is none
	Token string
}

// ErrDown says that the motor can't be reached now: what was asked may be
// asked again later.
var ErrDown = errors.New("the motor, which runs the engines that aren't Nexus's own, can't be reached")

// Versions are what the motor is made of.
type Versions struct {
	SDK      string `json:"sdk"`
	Claude   string `json:"claude"`   // the Claude Code it carries, which an environment needs too
	Codex    string `json:"codex"`    // the Codex it carries; "" for a motor from before it had one
	OpenCode string `json:"opencode"` // the OpenCode it carries; "" for a motor from before it had one
	// Antigravity is the agy it carries; "" for a motor from before it had one.
	Antigravity string `json:"antigravity"`
	Runs        int    `json:"runs"` // the turns under way there
	// Errors are why an engine doesn't load there, by its kind: the motor
	// carries the newest of each, and one may have changed under it.
	Errors map[string]string `json:"errors"`
}

// Health asks the motor how it is.
func (h Host) Health(ctx context.Context) (Versions, error) {
	var v Versions
	if h.URL == "" {
		return v, fmt.Errorf("%w: none is set up (NEXUS_ENGINE_URL)", ErrDown)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(h.URL, "/")+"/v1/health", nil)
	if err != nil {
		return v, err
	}
	req.Header.Set("Authorization", "Bearer "+h.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return v, fmt.Errorf("%w: %v", ErrDown, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return v, fmt.Errorf("%w: it answered %s", ErrDown, resp.Status)
	}
	return v, json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&v)
}

// Model is a model that an engine in the motor knows: for Codex, the list
// its version carries, which is not what an account may use; for
// Antigravity, what the signed-in plan offers.
type Model struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Default bool     `json:"default"`
	Efforts []string `json:"efforts"`
}

// Models asks the motor which models an engine of a kind knows, for a
// provider (home): Codex's are the same for all.
func (h Host) Models(ctx context.Context, kind, home string) ([]Model, error) {
	var out []Model
	return out, h.ask(ctx, http.MethodGet, "/v1/"+kind+"/models?home="+url.QueryEscape(home), nil, &out)
}

// SignInCode is what a person needs to sign an engine in to a plan: a page of
// the plan's owner and, for Codex, a code to type there. With Paste, it is
// the other way: the page ends on a code that the person pastes back here.
type SignInCode struct {
	URL   string `json:"url"`
	Code  string `json:"code"`
	Paste bool   `json:"paste"`
}

// Account is whether an engine is signed in for a provider.
type Account struct {
	SignedIn bool   `json:"signed_in"`
	Status   string `json:"status"`  // in the engine's own words
	Signing  bool   `json:"signing"` // a sign-in was started and waits for the person
}

// SignIn starts the sign-in of a provider's plan in the motor, where what
// proves it stays: the engine's own sign-in, by a code.
func (h Host) SignIn(ctx context.Context, kind, home string) (SignInCode, error) {
	var out SignInCode
	return out, h.ask(ctx, http.MethodPost, "/v1/"+kind+"/login?home="+url.QueryEscape(home), nil, &out)
}

// PasteCode gives a sign-in under way the code that the plan's page ended on.
func (h Host) PasteCode(ctx context.Context, kind, home, code string) (Account, error) {
	var out Account
	return out, h.ask(ctx, http.MethodPost, "/v1/"+kind+"/login/code?home="+url.QueryEscape(home), map[string]string{"code": code}, &out)
}

// Account asks whether a provider is signed in.
func (h Host) Account(ctx context.Context, kind, home string) (Account, error) {
	var out Account
	return out, h.ask(ctx, http.MethodGet, "/v1/"+kind+"/account?home="+url.QueryEscape(home), nil, &out)
}

// Plan is how much of a person's plan is used, as its owner says now.
type Plan struct {
	SignedIn bool    `json:"signed_in"`
	Account  string  `json:"account"` // its email; "" if it wasn't told
	Limits   []Limit `json:"limits"`
}

// Limits asks how much of a provider's plan is used. No model is called.
func (h Host) Limits(ctx context.Context, kind, home string) (Plan, error) {
	var out Plan
	return out, h.ask(ctx, http.MethodGet, "/v1/"+kind+"/limits?home="+url.QueryEscape(home), nil, &out)
}

// SignOut forgets the sign-in of a provider.
func (h Host) SignOut(ctx context.Context, kind, home string) error {
	var out struct{}
	return h.ask(ctx, http.MethodPost, "/v1/"+kind+"/logout?home="+url.QueryEscape(home), nil, &out)
}

// ask asks the motor something that isn't a run.
func (h Host) ask(ctx context.Context, method, path string, in, out any) error {
	if h.URL == "" {
		return fmt.Errorf("%w: none is set up (NEXUS_ENGINE_URL)", ErrDown)
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	var send io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		send = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(h.URL, "/")+path, send)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+h.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrDown, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrDown, err)
	}
	if resp.StatusCode != http.StatusOK {
		var said struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(body, &said) == nil && said.Error != "" {
			return errors.New("the motor answered: " + said.Error)
		}
		return fmt.Errorf("%w: it answered %s", ErrDown, resp.Status)
	}
	return json.Unmarshal(body, out)
}

// Tool is one of Nexus's tools, as the model gets it.
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Schema      json.RawMessage `json:"schema"`
}

// Place is where an agent works, for one that works somewhere.
type Place struct {
	Dir string `json:"dir"` // the folder Claude Code is opened in; "" for the home
}

// Start is what a run begins with.
type Start struct {
	// Kind is the kind of the engine: "claude", which "" is too, "codex",
	// "opencode" or "antigravity".
	Kind string `json:"kind,omitempty"`
	// Provider is whose API the engine calls itself, for OpenCode, with the
	// key that Auth has as "key".
	Provider *Provider `json:"provider,omitempty"`
	// Home is where the motor keeps what is of the run's provider, for Codex
	// and Antigravity: the provider's slug.
	Home   string `json:"home,omitempty"`
	Agent  string `json:"agent"`
	Model  string `json:"model"`
	Effort string `json:"effort"`
	System string `json:"system"`
	// Instructions are what the engine's owner wrote for it, which take the
	// place of its maker's own (Claude Code's, Codex's); "" keeps those.
	Instructions string            `json:"instructions,omitempty"`
	Resume       string            `json:"resume"` // the SDK's session to go on with, or ""
	Auth         map[string]string `json:"auth"`   // the variables that say whose account the model runs on
	Tools        []Tool            `json:"tools"`
	Place        *Place            `json:"place"` // nil for an agent that works nowhere
}

// Provider is the API of a provider, for an engine that calls it itself.
type Provider struct {
	Kind    string `json:"kind"`               // "anthropic", or "compatible": one that speaks as OpenAI's chat completions do
	BaseURL string `json:"base_url,omitempty"` // of a compatible one
}

// Image is an image for the model.
type Image struct {
	MediaType string `json:"media_type"`
	Data      string `json:"data"` // in base64
}

// Limit is what the plan a run is on said of one of its limits.
type Limit struct {
	Name     string   `json:"name"`      // five_hour, seven_day, or of one model: model:<its name>
	Used     *float64 `json:"used"`      // 0 to 1; nil if it wasn't told
	Status   string   `json:"status"`    // allowed, allowed_warning or rejected; "" if it wasn't told
	ResetsAt int64    `json:"resets_at"` // unix seconds; 0 if it wasn't told
}

// Frame is what the motor says: a message of the SDK ("message"), a call of
// one of Nexus's tools ("call"), what the plan said of its limits ("limits")
// or the end ("done").
type Frame struct {
	Type    string          `json:"type"`
	Message json.RawMessage `json:"message,omitempty"`
	ID      int             `json:"id,omitempty"`
	Name    string          `json:"name,omitempty"`
	Input   json.RawMessage `json:"input,omitempty"`
	Meta    json.RawMessage `json:"meta,omitempty"`
	Limits  []Limit         `json:"limits,omitempty"`

	Args   []string          `json:"args,omitempty"`
	Env    map[string]string `json:"env,omitempty"`
	Data   string            `json:"data,omitempty"`
	Signal string            `json:"signal,omitempty"`
	Error  string            `json:"error,omitempty"`
}

// Shell starts Claude Code where an agent works, with these arguments and
// variables, and runs it to its end: what it reads comes from stdin, and
// what it writes goes to stdout. It answers the exit code, and what was
// written to the errors; an error if it couldn't be started.
type Shell func(ctx context.Context, args []string, env map[string]string, stdin io.Reader, stdout io.Writer) (code int, stderr string, err error)

// Run is a run under way.
type Run struct {
	conn  *websocket.Conn
	shell Shell

	mu    sync.Mutex // one writer at a time
	stdin *io.PipeWriter
	kill  context.CancelFunc
	wg    sync.WaitGroup

	state  sync.Mutex
	failed error // why Claude Code couldn't be started where the agent works
}

func (r *Run) fail(err error) {
	r.state.Lock()
	defer r.state.Unlock()
	if r.failed == nil {
		r.failed = err
	}
}

func (r *Run) whyFailed() error {
	r.state.Lock()
	defer r.state.Unlock()
	return r.failed
}

// Run opens a run. shell is used only for an agent that works somewhere.
func (h Host) Run(ctx context.Context, start Start, shell Shell) (*Run, error) {
	if h.URL == "" {
		return nil, fmt.Errorf("%w: none is set up (NEXUS_ENGINE_URL)", ErrDown)
	}
	where := strings.TrimRight(h.URL, "/") + "/v1/run"
	if start.Kind == "codex" || start.Kind == "opencode" || start.Kind == "antigravity" {
		where = strings.TrimRight(h.URL, "/") + "/v1/" + start.Kind + "/run"
	}
	dial, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(dial, where, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": {"Bearer " + h.Token}},
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrDown, err)
	}
	conn.SetReadLimit(64 << 20)
	r := &Run{conn: conn, shell: shell}
	if err := r.send(ctx, struct {
		Type string `json:"type"`
		Start
	}{"start", start}); err != nil {
		conn.CloseNow()
		return nil, fmt.Errorf("%w: %v", ErrDown, err)
	}
	return r, nil
}

func (r *Run) send(ctx context.Context, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	return r.conn.Write(ctx, websocket.MessageText, data)
}

// Say tells the model something, as a person's message: it starts the
// model's work, or joins it if the model is at work.
func (r *Run) Say(ctx context.Context, text string, images []Image) error {
	return r.send(ctx, map[string]any{"type": "say", "text": text, "images": images})
}

// Result answers a call.
func (r *Run) Result(ctx context.Context, id int, text string, images []Image, failed bool) error {
	return r.send(ctx, map[string]any{"type": "result", "id": id, "text": text, "images": images, "error": failed})
}

// Interrupt stops what the model is doing: the run then tells how it ended.
func (r *Run) Interrupt(ctx context.Context) error {
	return r.send(ctx, map[string]string{"type": "interrupt"})
}

// End says that nothing more will be said: the run ends when the model does.
func (r *Run) End(ctx context.Context) error {
	return r.send(ctx, map[string]string{"type": "end"})
}

// Next waits for what the motor says next. What is about starting Claude
// Code elsewhere is dealt with here and not returned. An error ends the run.
func (r *Run) Next(ctx context.Context) (Frame, error) {
	for {
		_, data, err := r.conn.Read(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return Frame{}, ctx.Err()
			}
			if why := r.whyFailed(); why != nil {
				return Frame{}, why
			}
			return Frame{}, fmt.Errorf("%w: the run was cut (%v)", ErrDown, err)
		}
		var f Frame
		if err := json.Unmarshal(data, &f); err != nil {
			return Frame{}, fmt.Errorf("the motor said something else: %.200s", data)
		}
		switch f.Type {
		case "spawn":
			r.spawn(ctx, f)
		case "proc_in":
			if chunk, err := base64.StdEncoding.DecodeString(f.Data); err == nil && r.stdin != nil {
				r.stdin.Write(chunk)
			}
		case "proc_end":
			if r.stdin != nil {
				r.stdin.Close()
			}
		case "proc_kill":
			if r.kill != nil {
				r.kill()
			}
		case "error":
			if why := r.whyFailed(); why != nil {
				return Frame{}, why
			}
			return Frame{}, &Failure{f.Error}
		default:
			return f, nil
		}
	}
}

// Failure is a run that the SDK ended with an error.
type Failure struct{ Text string }

func (f *Failure) Error() string { return "the engine failed in the motor: " + f.Text }

// NotStarted is Claude Code that ended badly where the agent works: it
// couldn't be started there (96: the agent's folder isn't there; 97: Claude
// Code isn't installed; 98: it is too old), or it stopped by itself.
type NotStarted struct {
	Code   int
	Stderr string
}

func (n *NotStarted) Error() string {
	why := strings.TrimSpace(n.Stderr)
	if r := []rune(why); len(r) > 600 {
		why = "…" + string(r[len(r)-600:])
	}
	switch n.Code {
	case 96:
		return "Claude Code can't start where the agent works: " + why
	case 97, 98:
		return "Claude Code can't start where the agent works: " + why + ". Install the engine there, on the Ambientes page (Instalar motor)"
	}
	return fmt.Sprintf("Claude Code stopped where the agent works (exit %d): %s", n.Code, why)
}

// spawn starts Claude Code where the agent works, and carries what it
// writes to the motor until it ends.
func (r *Run) spawn(ctx context.Context, f Frame) {
	if r.shell == nil || r.stdin != nil {
		r.send(ctx, map[string]any{"type": "proc_exit", "code": 126})
		return
	}
	in, stdin := io.Pipe()
	procCtx, kill := context.WithCancel(ctx)
	r.stdin, r.kill = stdin, kill
	r.wg.Go(func() {
		defer kill()
		defer in.Close()
		code, stderr, err := r.shell(procCtx, f.Args, f.Env, in, writer(func(p []byte) error {
			return r.send(ctx, map[string]string{"type": "proc_out", "data": base64.StdEncoding.EncodeToString(p)})
		}))
		switch {
		case err != nil && ctx.Err() == nil:
			r.fail(fmt.Errorf("Claude Code couldn't be started where the agent works: %w", err))
			code = 255
		case code != 0 && procCtx.Err() == nil:
			r.fail(&NotStarted{code, stderr})
		}
		r.send(context.WithoutCancel(ctx), map[string]any{"type": "proc_exit", "code": code})
	})
}

type writer func(p []byte) error

func (w writer) Write(p []byte) (int, error) {
	if err := w(p); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Close ends the run, whatever it is at: Claude Code stops with it.
func (r *Run) Close() {
	if r.kill != nil {
		r.kill()
	}
	r.conn.Close(websocket.StatusNormalClosure, "")
	r.wg.Wait()
}
