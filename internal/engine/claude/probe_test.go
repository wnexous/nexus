package claude

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"nexus/internal/connection/ssh"
)

// TestProbe talks to a real motor, named by NEXUS_TEST_ENGINE_URL and
// NEXUS_TEST_ENGINE_TOKEN, with the account NEXUS_TEST_ENGINE_AUTH names
// ("NAME=value"): it prints what the motor says. NEXUS_TEST_ENGINE_KIND
// names another kind of engine than Claude's, and NEXUS_TEST_ENGINE_PROVIDER
// the provider whose sign-in the motor keeps, for Codex and Antigravity. It
// is skipped without them.
func TestProbe(t *testing.T) {
	url, token := os.Getenv("NEXUS_TEST_ENGINE_URL"), os.Getenv("NEXUS_TEST_ENGINE_TOKEN")
	if url == "" {
		t.Skip("no motor to talk to")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	h := Host{URL: url, Token: token}
	v, err := h.Health(ctx)
	t.Logf("health: %+v, %v", v, err)
	auth := map[string]string{}
	if a := os.Getenv("NEXUS_TEST_ENGINE_AUTH"); a != "" {
		for i := range a {
			if a[i] == '=' {
				auth[a[:i]] = a[i+1:]
				break
			}
		}
	}
	start := Start{
		Agent: "probe", Model: os.Getenv("NEXUS_TEST_ENGINE_MODEL"), System: "You are a test. Follow the user's instruction exactly.",
		Resume: os.Getenv("NEXUS_TEST_ENGINE_RESUME"), Auth: auth,
		Kind: os.Getenv("NEXUS_TEST_ENGINE_KIND"), Home: os.Getenv("NEXUS_TEST_ENGINE_PROVIDER"), Effort: os.Getenv("NEXUS_TEST_ENGINE_EFFORT"),
		Instructions: os.Getenv("NEXUS_TEST_ENGINE_INSTRUCTIONS"),
		Tools:        []Tool{{Name: "echo", Description: "Returns the text it is given, reversed.", Schema: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}},"required":["text"]}`)}},
	}
	// With NEXUS_TEST_ENGINE_HOME, Claude Code runs "elsewhere": on this
	// machine, with that home, in its folder work, as it would over SSH.
	var shell Shell
	if home := os.Getenv("NEXUS_TEST_ENGINE_HOME"); home != "" {
		start.Place = &Place{Dir: "~/work"}
		shell = func(ctx context.Context, args []string, env map[string]string, stdin io.Reader, stdout io.Writer) (int, string, error) {
			t.Logf("spawn: %d args, env %v", len(args), slices.Sorted(maps.Keys(env)))
			var head strings.Builder
			for name, value := range env {
				head.WriteString(name + "=" + value + "\n")
			}
			head.WriteString("\n")
			cmd := exec.CommandContext(ctx, "sh", "-c", ssh.ClaudeCode("~/work", v.Claude, args))
			cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
			cmd.Dir = home
			cmd.Stdin = io.MultiReader(strings.NewReader(head.String()), stdin)
			cmd.Stdout = stdout
			var errs strings.Builder
			cmd.Stderr = &errs
			err := cmd.Run()
			if cmd.ProcessState != nil {
				return cmd.ProcessState.ExitCode(), errs.String(), nil
			}
			return -1, errs.String(), err
		}
	}
	run, err := h.Run(ctx, start, shell)
	if err != nil {
		t.Fatal(err)
	}
	defer run.Close()
	say := os.Getenv("NEXUS_TEST_ENGINE_SAY")
	if say == "" {
		say = "Call the echo tool with the text abc, then tell me what it returned, in five words or fewer."
	}
	if err := run.Say(ctx, say, nil); err != nil {
		t.Fatal(err)
	}
	for {
		f, err := run.Next(ctx)
		if err != nil {
			t.Logf("end: %v", err)
			return
		}
		switch f.Type {
		case "call":
			t.Logf("call %d %s %s meta=%s", f.ID, f.Name, f.Input, f.Meta)
			run.Result(ctx, f.ID, "cba", nil, false)
		case "message":
			text := string(f.Message)
			if len(text) > 700 {
				text = text[:700] + "…"
			}
			t.Logf("message: %s", text)
			var m struct{ Type string }
			json.Unmarshal(f.Message, &m)
			var top map[string]json.RawMessage
			json.Unmarshal(f.Message, &top)
			for _, k := range []string{"error", "is_error", "subtype", "api_error_status", "parent_tool_use_id", "errors", "result", "terminal_reason", "queued_turn_count"} {
				if v, ok := top[k]; ok {
					t.Logf("  %s = %s", k, v)
				}
			}
			if m.Type == "result" {
				run.End(ctx)
			}
		default:
			t.Logf("frame: %+v", f)
			if f.Type == "done" {
				return
			}
		}
	}
}
