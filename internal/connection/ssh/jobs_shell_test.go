package ssh

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The scripts of jobs are run here by a real shell, with a home of their
// own: what the fake server of sshtest only imitates.
func sh(t *testing.T, home, script, stdin string) string {
	t.Helper()
	cmd := exec.Command("sh", "-c", script)
	cmd.Env = append(os.Environ(), "HOME="+home)
	cmd.Stdin = strings.NewReader(stdin)
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	if err := cmd.Run(); err != nil {
		t.Fatalf("%v: %s %s", err, out.String(), errs.String())
	}
	return out.String()
}

// A command gets its environment as it is, whatever it has, and nothing on
// the server keeps it.
func TestJobEnvironment(t *testing.T) {
	home := t.TempDir()
	env := map[string]string{"A": "it's \"$HOME\" `date` \\0101 100%\n\n", "B_2": "ção\ttab", "C": ""}
	got := sh(t, home, fmt.Sprintf(startEnvScript, "env", JobDays), exports(env)+"printf '%s|%s|%s|%s' \"$A\" \"$B_2\" \"${C-unset}\" \"${e-unset}\"")
	if !strings.Contains(got, "nexus-job-started") {
		t.Fatalf("start: %q", got)
	}
	got = sh(t, home, fmt.Sprintf(waitScript, "env", 10, JobOutput, JobOutput/2-2000), "")
	if want := env["A"] + "|" + env["B_2"] + "||unset"; !strings.HasPrefix(got, "nexus-job-done 0\n") || section(got, "out") != want {
		t.Errorf("got %q, want %q", section(got, "out"), want)
	}
	kept, err := os.ReadFile(home + "/.nexus/jobs/env/cmd")
	if err != nil || !strings.HasPrefix(string(kept), "printf '%s|") {
		t.Errorf("the command kept there is %q, %v", kept, err)
	}
}

func TestJobScripts(t *testing.T) {
	home := t.TempDir()
	start := func(id, command string) {
		t.Helper()
		if got := sh(t, home, fmt.Sprintf(startScript, id, JobDays), command); !strings.Contains(got, "nexus-job-started") {
			t.Fatalf("start %s: %q", id, got)
		}
	}
	wait := func(id string, seconds int) string {
		t.Helper()
		return sh(t, home, fmt.Sprintf(waitScript, id, seconds, JobOutput, JobOutput/2-2000), "")
	}

	// It runs in the home, with quotes and lines as they are, and its exit code is kept.
	start("quick", "pwd\necho \"it's $((6*7))\" >&2\nexit 3")
	got := wait("quick", 10)
	if !strings.HasPrefix(got, "nexus-job-done 3\n") || section(got, "out") != home+"\n" || section(got, "err") != "it's 42\n" {
		t.Errorf("quick: %q", got)
	}
	if got := wait("nothing", 1); got != "nexus-job-none\n" {
		t.Errorf("no such job: %q", got)
	}

	// A long one is still running after the wait, outlives it, and can be killed with what it started.
	start("long", "echo began; sleep 300 & wait")
	began := time.Now()
	if got := wait("long", 1); !strings.HasPrefix(got, "nexus-job-running\n") || section(got, "out") != "began\n" || time.Since(began) > 5*time.Second {
		t.Errorf("long: %q after %s", got, time.Since(began))
	}
	if got := sh(t, home, fmt.Sprintf(killScript, "long"), ""); !strings.Contains(got, "nexus-job-killed") {
		t.Errorf("kill: %q", got)
	}
	if got := wait("long", 5); !strings.HasPrefix(got, "nexus-job-lost\n") && !strings.HasPrefix(got, "nexus-job-done ") {
		t.Errorf("after the kill: %q", got)
	}

	// Of a big output come its start and its end, and where the whole is.
	start("big", "i=0; while [ $i -lt 4000 ]; do echo \"line $i of the output\"; i=$((i+1)); done; echo the end")
	got = wait("big", 20)
	out := section(got, "out")
	if !strings.HasPrefix(got, "nexus-job-done 0\n") || !strings.HasPrefix(out, "line 0 of the output\n") || !strings.HasSuffix(out, "the end\n") ||
		!strings.Contains(out, "bytes cut here: the whole output is on the server, in "+home+"/.nexus/jobs/big/out") || len(out) > JobOutput {
		t.Errorf("big: %d bytes: %.300q ... %.200q", len(out), out, out[max(0, len(out)-200):])
	}
}

// A command made to start in a folder starts there, in a real shell, with
// the job's own script around it; and says so when the folder isn't there.
func TestIn(t *testing.T) {
	home := t.TempDir()
	odd := home + "/it's a shop"
	if err := os.MkdirAll(odd+"/sub", 0o755); err != nil {
		t.Fatal(err)
	}
	wait := func(id string) string {
		t.Helper()
		return sh(t, home, fmt.Sprintf(waitScript, id, 10, JobOutput, JobOutput/2-2000), "")
	}
	for id, tt := range map[string]struct{ dir, want string }{
		"home":     {"", home},
		"tilde":    {"~", home},
		"absolute": {odd, odd},
		"in-home":  {"~/it's a shop/sub", odd + "/sub"},
		"relative": {"it's a shop", odd},
	} {
		if got := sh(t, home, fmt.Sprintf(startScript, id, JobDays), In(tt.dir, "pwd\nexit 3")); !strings.Contains(got, "nexus-job-started") {
			t.Fatalf("start %s: %q", id, got)
		}
		if got := wait(id); !strings.HasPrefix(got, "nexus-job-done 3\n") || section(got, "out") != tt.want+"\n" {
			t.Errorf("%s: in %q, %q; want %s", id, tt.dir, got, tt.want)
		}
	}
	sh(t, home, fmt.Sprintf(startScript, "gone", JobDays), In("/no/such/folder", "echo ran"))
	if got := wait("gone"); !strings.HasPrefix(got, "nexus-job-done 1\n") || section(got, "out") != "" ||
		!strings.Contains(section(got, "err"), "nexus: the folder this agent works in, /no/such/folder, isn't on this server") {
		t.Errorf("a folder that isn't there: %q", got)
	}
	if In("", "x") != "x" {
		t.Error("no folder changed the command")
	}
	for dir, ok := range map[string]bool{"": true, "~/a b": true, "/srv/app": true, "a\nb": false, " a": false, strings.Repeat("a", 501): false, "a\x00": false} {
		if err := CheckDir(dir); (err == nil) != ok {
			t.Errorf("CheckDir(%q) = %v", dir, err)
		}
	}
}

// The command that starts Claude Code runs it in the agent's folder, with
// the variables it read from its input and what is left of that input, and
// says why when it can't.
func TestClaudeCode(t *testing.T) {
	home := t.TempDir()
	work := home + "/the shop"
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	// Only the tools the command needs: this machine may have a Claude Code.
	bin := t.TempDir()
	for _, tool := range []string{"sh", "cut", "sort", "head", "cat", "sleep"} {
		path, err := exec.LookPath(tool)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path, bin+"/"+tool); err != nil {
			t.Fatal(err)
		}
	}
	try := func(script, stdin string) (string, int) {
		t.Helper()
		cmd := exec.Command("sh", "-c", script)
		cmd.Env = []string{"HOME=" + home, "PATH=" + bin}
		cmd.Dir = home // where an SSH session starts
		cmd.Stdin = strings.NewReader(stdin)
		out, _ := cmd.CombinedOutput()
		return string(out), cmd.ProcessState.ExitCode()
	}
	if out, code := try(ClaudeCode("~/the shop", "2.1.300", nil), "\n"); code != 97 || !strings.Contains(out, "isn't installed") {
		t.Errorf("without Claude Code: %d, %q", code, out)
	}
	fake := "#!/bin/sh\nif [ \"$1\" = --version ]; then echo \"2.1.346 (Claude Code)\"; exit 0; fi\n" +
		"echo \"token=$TOKEN odd=$ODD dir=$(pwd)\"; for a in \"$@\"; do echo \"arg=$a\"; done; cat; exit 7\n"
	if err := os.MkdirAll(home+"/.local/bin", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(home+"/.local/bin/claude", []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	out, code := try(ClaudeCode("~/the shop", "2.1.300", []string{"--print", "it's $HOME", ""}), "TOKEN=s3cret\nODD=a b=c 'd'\n\n{\"type\":\"user\"}\n")
	want := "token=s3cret odd=a b=c 'd' dir=" + work + "\narg=--print\narg=it's $HOME\narg=\n{\"type\":\"user\"}\n"
	if code != 7 || out != want {
		t.Errorf("ran: %d\n%q\nwant\n%q", code, out, want)
	}
	if out, code := try(ClaudeCode("", "", nil), "\n"); code != 7 || !strings.Contains(out, "dir="+home+"\n") {
		t.Errorf("in the home: %d, %q", code, out)
	}
	if out, code := try(ClaudeCode("/no/such", "", nil), "\n"); code != 96 || !strings.Contains(out, "/no/such, isn't on this server") {
		t.Errorf("no folder: %d, %q", code, out)
	}
	if out, code := try(ClaudeCode("", "2.2.0", nil), "\n"); code != 98 || !strings.Contains(out, "is 2.1.346, older than 2.2.0") {
		t.Errorf("an old one: %d, %q", code, out)
	}
	if _, code := try(ClaudeCode("", "2.1.346", nil), "\n"); code != 7 {
		t.Errorf("the same version: %d", code)
	}
	if _, code := try(ClaudeCode("", "2.1.99", nil), "\n"); code != 7 {
		t.Errorf("a newer one, by number and not by letters: %d", code)
	}
}

// Claude Code stops when the connection it was started on is gone: it would
// go on with its turn by itself, while Nexus goes on with it in another.
func TestClaudeCodeHungUp(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	if err := os.MkdirAll(home+"/.local/bin", 0o755); err != nil {
		t.Fatal(err)
	}
	// It works on whatever becomes of its input, as Claude Code does.
	fake := "#!/bin/sh\necho $$ > \"$HOME/pid.new\"; mv \"$HOME/pid.new\" \"$HOME/pid\"\nwhile :; do sleep 0.2; done\n"
	if err := os.WriteFile(home+"/.local/bin/claude", []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	// The outer shell stands for the server's side of the connection.
	cmd := exec.Command("sh", "-c", `sh -c "$1" <&3 3<&- & wait`, "sshd", ClaudeCode("", "", nil))
	cmd.Env = append(os.Environ(), "HOME="+home)
	in, stdin, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	cmd.ExtraFiles = []*os.File{in}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	in.Close()
	stdin.WriteString("\n")
	pid := 0
	for end := time.Now().Add(10 * time.Second); pid == 0 && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if data, err := os.ReadFile(home + "/pid"); err == nil {
			fmt.Sscan(string(data), &pid)
		}
	}
	if pid == 0 {
		cmd.Process.Kill()
		t.Fatal("it didn't start")
	}
	defer syscall.Kill(pid, syscall.SIGKILL)
	time.Sleep(1500 * time.Millisecond)
	if err := syscall.Kill(pid, 0); err != nil {
		t.Fatalf("it stopped with its connection open: %v", err)
	}
	cmd.Process.Kill()
	cmd.Wait()
	for end := time.Now().Add(8 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it goes on without its connection")
		}
	}
}

// Installing Claude Code runs Anthropic's installer for a version, and says
// which is there after it; and says what the server lacks, if it can't.
func TestInstallClaudeCode(t *testing.T) {
	home := t.TempDir()
	bin := t.TempDir()
	for _, tool := range []string{"sh", "bash", "cut", "tail", "cat", "mkdir", "chmod"} {
		path, err := exec.LookPath(tool)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path, bin+"/"+tool); err != nil {
			t.Fatal(err)
		}
	}
	try := func(script string) (string, int) {
		t.Helper()
		cmd := exec.Command("sh", "-c", script)
		cmd.Env = []string{"HOME=" + home, "PATH=" + bin}
		cmd.Dir = home
		out, _ := cmd.CombinedOutput()
		return string(out), cmd.ProcessState.ExitCode()
	}
	if out, code := try(ClaudeCodeVersion()); out != "" || code != 0 {
		t.Errorf("with none: %q, %d", out, code)
	}
	if out, code := try(InstallClaudeCode("2.1.346")); code != 90 || !strings.Contains(out, "curl is needed") {
		t.Errorf("without curl: %d, %q", code, out)
	}
	// What stands for the installer: it says where it was asked for, and
	// answers a script that installs the version it is given.
	fake := "#!/bin/sh\necho \"$@\" >\"$HOME/asked\"\ncat <<'EOF'\nmkdir -p \"$HOME/.local/bin\"\n" +
		"printf '#!/bin/sh\\necho \"%s (Claude Code)\"\\n' \"$1\" >\"$HOME/.local/bin/claude\"\nchmod +x \"$HOME/.local/bin/claude\"\necho \"installed $1\"\nEOF\n"
	if err := os.WriteFile(bin+"/curl", []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	out, code := try(InstallClaudeCode("2.1.346"))
	asked, _ := os.ReadFile(home + "/asked")
	if code != 0 || out != "installed 2.1.346\n2.1.346 (Claude Code)\n" || strings.TrimSpace(string(asked)) != "-fsSL https://claude.ai/install.sh" {
		t.Errorf("installed: %d, %q, asked %q", code, out, asked)
	}
	if out, _ := try(ClaudeCodeVersion()); out != "2.1.346\n" {
		t.Errorf("the version after: %q", out)
	}
	for _, tt := range []struct {
		have, want string
		ok         bool
	}{
		{"2.1.346", "2.1.346", true}, {"2.1.347", "2.1.346", true}, {"2.2.0", "2.1.346", true}, {"2.1.99", "2.1.346", false},
		{"2.1.1000", "2.1.346", true}, {"", "2.1.346", false}, {"2.1", "2.1.346", false}, {"x.y.z", "2.1.346", false}, {"3", "2.1.346", true}, {"1", "2.1.346", false},
	} {
		if got := AtLeast(tt.have, tt.want); got != tt.ok {
			t.Errorf("AtLeast(%q, %q) = %v", tt.have, tt.want, got)
		}
	}
}
