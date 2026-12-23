package ssh

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"nexus/internal/db"
)

// A job is a command that runs on the server by itself, detached from the
// connection that started it, in a folder of its own: ~/.nexus/jobs/<id>,
// with the command in cmd, its outputs in out and err, its process in pid
// and, once it ends, its exit code in exit. So a command outlives the
// connection, a restart of Nexus and its own turn, and whoever comes later
// finds how it went.

const (
	// JobOutput is how much of each output of a job comes back: all of it up
	// to this, or else its start and its end, where errors usually are. The
	// whole stays in the job's folder.
	JobOutput = 20_000
	// JobDays is how long a job's folder stays on the server.
	JobDays = 7

	jobAnswer = 64 << 10 // the most a script of jobs answers
)

// Foreground is how long a command is waited for before it is left to run
// by itself. A variable, for tests.
var Foreground = Timeout

var jobID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// JobState is how a job is.
type JobState struct {
	// Status is "done" (it ended: ExitCode says how), "running", "lost" (its
	// process is gone and left no exit code, as after the server restarted)
	// or "none" (there is no such job on the server).
	Status   string
	ExitCode int
	Stdout   string
	Stderr   string
	LastLine string // the last line it wrote, to either output
	Info     json.RawMessage
}

// The scripts start with a line that says what they do: a comment for the
// shell, and what sshtest answers by.
const (
	startScript = `# nexus-job start %[1]s
` + startBody

	// The same for a command that gets secrets: they come as the first line,
	// which sets them, so that no file, argument or log there has them.
	startEnvScript = `# nexus-job start %[1]s env
IFS= read -r e && eval "$e" || exit 1
unset e
` + startBody

	startBody = `d="$HOME/.nexus/jobs/%[1]s" && mkdir -p "$d" && cat >"$d/cmd" && cd "$d" || exit 1
find "$HOME/.nexus/jobs" -mindepth 1 -maxdepth 1 -mtime +%[2]d -exec rm -rf {} + 2>/dev/null
command -v nohup >/dev/null 2>&1 || { echo "nohup: not found" >&2; exit 1; }
s=; command -v setsid >/dev/null 2>&1 && s=setsid
$s nohup sh -c 'echo $$ >"$0/pid"; cd "$HOME"; sh "$0/cmd" >"$0/out" 2>"$0/err"; echo $? >"$0/exit"' "$d" </dev/null >/dev/null 2>&1 &
i=0; while [ ! -s "$d/pid" ] && [ $i -lt 50 ]; do sleep 0.1; i=$((i+1)); done
[ -s "$d/pid" ] && echo nexus-job-started`

	waitScript = `# nexus-job wait %[1]s %[2]d
d="$HOME/.nexus/jobs/%[1]s"
[ -d "$d" ] || { echo nexus-job-none; exit 0; }
alive() { kill -0 "$(cat "$d/pid" 2>/dev/null)" 2>/dev/null; }
i=0; while [ ! -f "$d/exit" ] && [ $i -lt %[2]d ] && alive; do sleep 1; i=$((i+1)); done
if [ -f "$d/exit" ]; then echo "nexus-job-done $(cat "$d/exit")"
elif alive; then echo nexus-job-running
else sleep 1; if [ -f "$d/exit" ]; then echo "nexus-job-done $(cat "$d/exit")"; else echo nexus-job-lost; fi; fi
for f in out err; do
  n=$(wc -c <"$d/$f" 2>/dev/null || echo 0); n=$((n+0))
  echo "nexus-job-$f"
  if [ "$n" -le %[3]d ]; then cat "$d/$f" 2>/dev/null
  else head -c %[4]d "$d/$f"; printf '\n[... %%s bytes cut here: the whole output is on the server, in %%s ...]\n' "$((n-2*%[4]d))" "$d/$f"; tail -c %[4]d "$d/$f"; fi
  echo; echo "nexus-job-end-$f"
done`

	killScript = `# nexus-job kill %[1]s
d="$HOME/.nexus/jobs/%[1]s"; p="$(cat "$d/pid" 2>/dev/null)"
[ -n "$p" ] && { kill -TERM -- "-$p" 2>/dev/null || kill -TERM "$p" 2>/dev/null; }
echo nexus-job-killed`
)

// exports is a line for a shell that sets the variables. Each byte goes as
// its number, which any shell's own printf turns back, so that a value may
// have quotes and lines, and x keeps the lines at its end.
func exports(env map[string]string) string {
	var sb strings.Builder
	for _, key := range slices.Sorted(maps.Keys(env)) {
		fmt.Fprintf(&sb, `%[1]s="$(printf '%%bx' '`, key)
		for _, b := range []byte(env[key]) {
			fmt.Fprintf(&sb, `\0%03o`, b)
		}
		fmt.Fprintf(&sb, `')"; %[1]s="${%[1]s%%x}"; export %[1]s; `, key)
	}
	return sb.String() + "\n"
}

// Start starts a command as the job id, which must be new to the server,
// with env in its environment. It answers once the command is running, not
// when it ends.
func Start(ctx context.Context, c db.Connection, id, command string, env map[string]string) (json.RawMessage, error) {
	if !jobID.MatchString(id) {
		return nil, fmt.Errorf("%q can't name a job", id)
	}
	script := startScript
	if len(env) > 0 {
		script, command = startEnvScript, exports(env)+command
	}
	r, err := run(ctx, c, fmt.Sprintf(script, id, JobDays), strings.NewReader(command), nil, Timeout)
	if err != nil {
		return r.Info, err
	}
	if r.ExitCode != 0 || !strings.Contains(r.Stdout, "nexus-job-started") {
		return r.Info, fmt.Errorf("the server can't run the command by itself (it needs sh, nohup and a home where files can be written): %s",
			strings.TrimSpace(r.Stderr+" "+r.Stdout))
	}
	return r.Info, nil
}

// Wait waits up to limit for the job to end, and answers how it is then.
func Wait(ctx context.Context, c db.Connection, id string, limit time.Duration) (JobState, error) {
	if !jobID.MatchString(id) {
		return JobState{}, fmt.Errorf("%q can't name a job", id)
	}
	out := &limited{max: jobAnswer}
	script := fmt.Sprintf(waitScript, id, int(limit.Seconds()), JobOutput, JobOutput/2-2000)
	r, err := run(ctx, c, script, nil, out, limit+30*time.Second)
	state := JobState{Info: r.Info}
	if err != nil {
		return state, err
	}
	status, rest, _ := strings.Cut(string(out.data), "\n")
	switch fields := strings.Fields(status); {
	case len(fields) == 2 && fields[0] == "nexus-job-done":
		state.Status = "done"
		if state.ExitCode, err = strconv.Atoi(fields[1]); err != nil {
			state.ExitCode = -1
		}
	case status == "nexus-job-running", status == "nexus-job-lost", status == "nexus-job-none":
		state.Status = strings.TrimPrefix(status, "nexus-job-")
	default:
		return state, fmt.Errorf("the server answered something else about the job: %.200s %s", out.data, r.Stderr)
	}
	state.Stdout, state.Stderr = section(rest, "out"), section(rest, "err")
	for _, text := range []string{state.Stderr, state.Stdout} {
		// Progress often comes on one line, rewritten with \r.
		lines := strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '\r' })
		if len(lines) > 0 && state.LastLine == "" {
			state.LastLine = strings.TrimSpace(lines[len(lines)-1])
		}
	}
	return state, nil
}

// section is one of the outputs in what the wait script answered.
func section(answer, name string) string {
	_, after, ok := strings.Cut(answer, "nexus-job-"+name+"\n")
	if !ok {
		return ""
	}
	if i := strings.LastIndex(after, "\nnexus-job-end-"+name); i >= 0 {
		after = after[:i]
	}
	return after
}

// Kill ends a job's process, and those it started.
func Kill(ctx context.Context, c db.Connection, id string) error {
	if !jobID.MatchString(id) {
		return fmt.Errorf("%q can't name a job", id)
	}
	r, err := run(ctx, c, fmt.Sprintf(killScript, id), nil, nil, Timeout)
	if err == nil && !strings.Contains(r.Stdout, "nexus-job-killed") {
		err = errors.New(strings.TrimSpace(r.Stderr + " " + r.Stdout))
	}
	return err
}
