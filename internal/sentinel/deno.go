package sentinel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Deno runs scripts with Deno. They may only use the network, not the disk,
// the environment or other programs, and not the addresses in DenyNet.
type Deno struct {
	Path    string   // of the program
	Cache   string   // where Deno keeps the packages scripts import
	DenyNet []string // hosts and networks scripts may not reach
}

// private are the networks of this machine and its neighbors: scripts only
// reach the internet. Deno also checks the address a name resolves to. Deno
// takes no IPv6 networks, only addresses: the sandbox's container (see
// docker-compose.yml) has no IPv6, and shares a network with Nexus alone.
var private = []string{
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12",
	"192.0.0.0/24", "192.168.0.0/16", "198.18.0.0/15", "240.0.0.0/4", "localhost", "[::1]", "[::]",
}

// Local is the Deno of this machine: NEXUS_DENO, or deno in the PATH, with
// its cache in NEXUS_DENO_DIR or a temporary folder.
func Local() Deno {
	d := Deno{Path: os.Getenv("NEXUS_DENO"), Cache: os.Getenv("NEXUS_DENO_DIR"), DenyNet: private}
	if d.Path == "" {
		d.Path = "deno"
	}
	if d.Cache == "" {
		d.Cache = filepath.Join(os.TempDir(), "nexus-deno")
	}
	return d
}

const (
	timeout   = time.Minute
	maxOutput = 1 << 20  // bytes of the output
	maxLog    = 16 << 10 // bytes of what a script prints
)

// Input is what a script gets.
type Input struct {
	Event   EventInput        `json:"event"`
	Last    *string           `json:"last"` // its last output; null at first
	Secrets map[string]string `json:"secrets"`
}

type EventInput struct {
	ID        string    `json:"id"`
	Type      string    `json:"type"`
	Context   string    `json:"context"`
	Source    string    `json:"source"`
	CreatedAt time.Time `json:"created_at"`
}

// main calls the script's function, and makes what it returns a text: ""
// for nothing, JSON if it isn't a text. What the script prints goes to
// stderr, the log, so that stdout has only the output.
const main = `import * as script from "./sentinel.ts";
const run = script.default;
for (const name of ["log", "info", "debug", "warn"]) console[name] = console.error;
let out;
try {
  if (typeof run !== "function") throw new Error("the script must have a function as its default export");
  const input = JSON.parse(await new Response(Deno.stdin.readable).text());
  const output = await run(input);
  out = { output: output == null ? "" : typeof output === "string" ? output : (JSON.stringify(output) ?? "") };
} catch (e) {
  out = { error: e instanceof Error ? (e.stack ?? e.message) : String(e) };
}
await Deno.stdout.write(new TextEncoder().encode(JSON.stringify(out)));
`

// Exec runs a script once and returns its output, "" for none. It returns
// what the script printed even when it fails.
func (d Deno) Exec(ctx context.Context, code string, in Input) (output, log string, err error) {
	if in.Secrets == nil {
		in.Secrets = map[string]string{}
	}
	// A secret's value doesn't leave in what the script returns or prints:
	// outputs become events, which everyone reads.
	defer func() {
		output, log = mask(output, in.Secrets), mask(log, in.Secrets)
		if err != nil {
			if masked := mask(err.Error(), in.Secrets); masked != err.Error() {
				err = errors.New(masked)
			}
		}
	}()
	input, err := json.Marshal(in)
	if err != nil {
		return "", "", err
	}
	dir, err := os.MkdirTemp("", "sentinel-")
	if err != nil {
		return "", "", err
	}
	defer os.RemoveAll(dir)
	for name, text := range map[string]string{"main.ts": main, "sentinel.ts": code} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			return "", "", err
		}
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	args := []string{"run", "--quiet", "--no-prompt", "--no-config", "--no-lock", "--allow-net",
		"--v8-flags=--max-old-space-size=256"}
	if len(d.DenyNet) > 0 {
		args = append(args, "--deny-net="+strings.Join(d.DenyNet, ","))
	}
	cmd := exec.CommandContext(ctx, d.Path, append(args, "main.ts")...)
	cmd.Dir = dir
	// Not Nexus's environment, which has its keys.
	cmd.Env = []string{"DENO_DIR=" + d.Cache, "HOME=" + d.Cache, "NO_COLOR=1", "DENO_NO_UPDATE_CHECK=1", "TZ=" + os.Getenv("TZ")}
	cmd.Stdin = bytes.NewReader(input)
	stdout, stderr := &capped{max: maxOutput}, &capped{max: maxLog}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.WaitDelay = 5 * time.Second
	runErr := cmd.Run()
	log = stderr.String()

	var out struct {
		Output string  `json:"output"`
		Error  *string `json:"error"`
	}
	switch {
	case ctx.Err() == context.DeadlineExceeded:
		return "", log, fmt.Errorf("the script ran for more than %s and was stopped", timeout)
	case stdout.over:
		return "", log, fmt.Errorf("the script returned more than %d bytes", maxOutput)
	case json.Unmarshal(stdout.Bytes(), &out) != nil:
		// It didn't start, as when it doesn't compile: Deno says why.
		if runErr == nil {
			runErr = errors.New("the script returned nothing")
		}
		return "", "", fmt.Errorf("%w: %s", runErr, strings.TrimSpace(denoError(log)))
	case out.Error != nil:
		return "", log, errors.New(*out.Error)
	}
	return out.Output, log, nil
}

// denoError drops the lines about downloads, which come before an error.
func denoError(log string) string {
	if i := strings.Index(log, "error:"); i >= 0 {
		return log[i:]
	}
	return log
}

// capped keeps up to max bytes.
type capped struct {
	bytes.Buffer
	max  int
	over bool
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.Len(); len(p) > room {
		c.over = true
		c.Buffer.Write(p[:max(room, 0)])
		return len(p), nil
	}
	return c.Buffer.Write(p)
}

// minMasked is the shortest secret value that is masked: a shorter one would
// be found by chance in ordinary text.
const minMasked = 6

// mask replaces the secrets' values in a text with their keys.
func mask(text string, secrets map[string]string) string {
	keys := make([]string, 0, len(secrets))
	for key, value := range secrets {
		if len(value) >= minMasked {
			keys = append(keys, key)
		}
	}
	// The longest first, in case one value is part of another.
	sort.Slice(keys, func(i, j int) bool {
		a, b := secrets[keys[i]], secrets[keys[j]]
		return len(a) > len(b) || len(a) == len(b) && keys[i] < keys[j]
	})
	for _, key := range keys {
		text = strings.ReplaceAll(text, secrets[key], "[secret "+key+"]")
	}
	return text
}
