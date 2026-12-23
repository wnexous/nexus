package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"

	"nexus/internal/connection/ssh"
	"nexus/internal/db"
	"nexus/internal/files"
	"nexus/internal/llm"
	"nexus/internal/wallet"
)

// The tools of SSH connections.

func (t *turn) sshServers(ctx context.Context) ([]db.Connection, error) {
	return t.q.AgentConnections(ctx, db.AgentConnectionsParams{Agent: t.agent, Kind: "ssh"})
}

func (t *turn) sshList(ctx context.Context) (string, error) {
	servers, err := t.sshServers(ctx)
	if err != nil {
		return "", err
	}
	if len(servers) == 0 {
		return "you may use no SSH server", nil
	}
	var sb strings.Builder
	for _, s := range servers {
		var c ssh.Config
		if err := json.Unmarshal(s.Config, &c); err != nil {
			return "", err
		}
		fmt.Fprintf(&sb, "%s: %s (%s@%s, port %d)\n", s.Slug, s.Name, c.User, c.Host, c.Port)
	}
	return sb.String(), nil
}

// ssh runs a command on a server, as a job there: by itself, in a folder of
// its own, so that it outlives this call, the turn and a restart of Nexus.
// The call waits for it a while; if it takes longer, or in the background,
// its result comes later as an event directed to the agent. The call's job
// is found again by where the call is in the conversation, so a call run
// again after an interruption never starts the command twice.
//
// It returns JSON, so that a command's output can't pass for something else.
func (t *turn) ssh(ctx context.Context, slug, command string, background bool, secrets []string) (string, error) {
	if strings.TrimSpace(command) == "" {
		return "error: command is required", nil
	}
	s, err := t.server(ctx, slug)
	if err != nil || s == nil {
		return fmt.Sprintf("error: there is no SSH server %q that you may use: ssh_list tells which you may", slug), err
	}
	// The keys it named, of its wallets: their values go in the command's
	// environment, and are hidden in what comes back.
	values, err := wallet.ForAgent(ctx, t.q, t.agent, secrets)
	var mistake wallet.Mistake
	if errors.As(err, &mistake) {
		return "error: " + err.Error(), nil
	} else if err != nil {
		return "", err
	}
	var key, turnID *string
	if t.key != "" {
		key = &t.key
	}
	if t.turnID != "" {
		turnID = &t.turnID
	}
	job, err := t.q.CreateJob(ctx, db.CreateJobParams{
		Agent: t.agent, TurnID: turnID, CallKey: key, Connection: s.Slug, Command: clean(command), Secrets: secrets, ParentIds: t.parents,
	})
	start := err == nil
	if errors.Is(err, pgx.ErrNoRows) && key != nil {
		// This call ran before: is its command on the server?
		if job, err = t.q.JobOfCall(ctx, *key); err != nil {
			return "", err
		}
		state, err := ssh.Wait(ctx, *s, job.ID, 0)
		if err != nil {
			return t.sshFailed(ctx, err)
		}
		start = state.Status == "none"
	} else if err != nil {
		return "", err
	}
	if start {
		// In the place where the agent works, a command starts in its folder.
		if me, err := t.q.GetAgent(ctx, t.agent); err != nil {
			return "", err
		} else if me.EnvironmentSlug != nil && *me.EnvironmentSlug == s.Slug {
			command = ssh.In(me.Workdir, command)
		}
		info, err := ssh.Start(ctx, *s, job.ID, command, values)
		if err := t.learned(s, info); err != nil {
			return "", err
		}
		if err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			if err := t.q.SetJob(ctx, db.SetJobParams{ID: job.ID, Status: "lost"}); err != nil {
				return "", err
			}
			return "error: " + wallet.Hide(err.Error(), values), nil
		}
		if len(secrets) > 0 {
			if err := t.q.SecretsUsed(ctx, db.SecretsUsedParams{By: "agent:" + t.agent, Names: secrets}); err != nil {
				return "", err
			}
		}
	}
	later := fmt.Sprintf("its result comes as an event ssh.%s.result directed to you. Don't run it again. If someone waits for it, tell them once that it will take a while. Meanwhile you may end your turn.", s.Slug)
	if background {
		if err := t.q.SetJob(ctx, db.SetJobParams{ID: job.ID, Status: "running"}); err != nil {
			return "", err
		}
		return fmt.Sprintf("started in the background, as job %s: %s", job.ID, later), nil
	}
	if err := t.q.SetJob(ctx, db.SetJobParams{ID: job.ID, Status: "waited"}); err != nil {
		return "", err
	}
	state, err := ssh.Wait(ctx, *s, job.ID, ssh.Foreground)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err() // the call goes on waiting when its turn does
		}
		// The connection failed, not the command: Nexus looks after it.
		if err := t.q.SetJob(ctx, db.SetJobParams{ID: job.ID, Status: "running"}); err != nil {
			return "", err
		}
		return fmt.Sprintf("error: the connection to %s failed while the command ran (%s). It may still be running there, as job %s: %s", s.Slug, clean(err.Error()), job.ID, later), nil
	}
	hide(&state, values)
	var last *string
	if state.LastLine != "" {
		last = &state.LastLine
	}
	switch state.Status {
	case "done":
		code := int32(state.ExitCode)
		if err := t.q.SetJob(ctx, db.SetJobParams{ID: job.ID, Status: "done", ExitCode: &code, LastLine: last}); err != nil {
			return "", err
		}
		return clean(string(llm.JSON(ssh.Result{ExitCode: state.ExitCode, Stdout: state.Stdout, Stderr: state.Stderr}))), nil
	case "running":
		if err := t.q.SetJob(ctx, db.SetJobParams{ID: job.ID, Status: "running", LastLine: last}); err != nil {
			return "", err
		}
		return fmt.Sprintf("still running after %s, as job %s: %s", ssh.Foreground, job.ID, later), nil
	}
	if err := t.q.SetJob(ctx, db.SetJobParams{ID: job.ID, Status: "lost"}); err != nil {
		return "", err
	}
	return "error: the command's process is gone and left no exit code: the server may have restarted, or something killed it. What it wrote is on the server, in ~/.nexus/jobs/" + job.ID, nil
}

// hide takes the values of secrets out of what a command wrote.
func hide(state *ssh.JobState, values map[string]string) {
	for _, text := range []*string{&state.Stdout, &state.Stderr, &state.LastLine} {
		*text = wallet.Hide(*text, values)
	}
}

// walletList tells an agent the keys it may use, and how: never a value.
func (t *turn) walletList(ctx context.Context) (string, error) {
	wallets, err := t.q.AgentWallets(ctx, t.agent)
	if err != nil {
		return "", err
	}
	if len(wallets) == 0 {
		return "you are in no wallet: a person puts you in one", nil
	}
	keys, err := t.q.ListSecrets(ctx)
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	for _, w := range wallets {
		fmt.Fprintf(&sb, "%s: %s", w.Slug, oneLine(w.Name))
		if w.Description != "" {
			fmt.Fprintf(&sb, " (%s)", oneLine(w.Description))
		}
		sb.WriteString("\n")
		none := true
		for _, k := range keys {
			if k.WalletSlug == w.Slug {
				fmt.Fprintf(&sb, "- %s/%s\n", w.Slug, k.Key)
				none = false
			}
		}
		if none {
			sb.WriteString("- no keys yet\n")
		}
	}
	return sb.String(), nil
}

// sshFailed is a call that could not reach the server.
func (t *turn) sshFailed(ctx context.Context, err error) (string, error) {
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return "error: " + clean(err.Error()), nil
}

// server is an SSH server the agent may use, or nil.
func (t *turn) server(ctx context.Context, slug string) (*db.Connection, error) {
	servers, err := t.sshServers(ctx)
	if err != nil {
		return nil, err
	}
	for _, s := range servers {
		if s.Slug == slug {
			return &s, nil
		}
	}
	return nil, nil
}

// learned saves the server's key, the first time.
func (t *turn) learned(s *db.Connection, info json.RawMessage) error {
	if info == nil {
		return nil
	}
	return t.q.SetConnectionInfo(context.Background(), db.SetConnectionInfoParams{Slug: s.Slug, Info: info})
}

func (t *turn) sshUpload(ctx context.Context, slug, file, path string) (string, error) {
	s, err := t.server(ctx, slug)
	if err != nil || s == nil {
		return fmt.Sprintf("error: there is no SSH server %q that you may use", slug), err
	}
	f, err := t.files.Open(ctx, file)
	if err != nil {
		return t.file("", err)
	}
	defer f.Close()
	r, err := ssh.UploadFrom(ctx, *s, path, f, f.Size)
	if err := t.learned(s, r.Info); err != nil {
		return "", err
	}
	switch {
	case err != nil && ctx.Err() != nil:
		return "", ctx.Err()
	case err != nil:
		return "error: " + err.Error(), nil
	case r.ExitCode != 0:
		return "error: the copy failed: " + string(llm.JSON(r)), nil
	}
	return fmt.Sprintf("ok, %d bytes copied to %s on %s", f.Size, path, slug), nil
}

// downloadMost is the largest file ssh_download brings: a test lowers it.
var downloadMost int64 = files.MaxLarge

func (t *turn) sshDownload(ctx context.Context, slug, path, file string) (string, error) {
	s, err := t.server(ctx, slug)
	if err != nil || s == nil {
		return fmt.Sprintf("error: there is no SSH server %q that you may use", slug), err
	}
	// Through a file of this machine: a long video isn't held whole.
	kept, err := os.CreateTemp("", "nexus-download-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(kept.Name())
	defer kept.Close()
	size, r, err := ssh.DownloadTo(ctx, *s, path, kept, downloadMost)
	if err := t.learned(s, r.Info); err != nil {
		return "", err
	}
	switch {
	case err != nil && ctx.Err() != nil:
		return "", ctx.Err()
	case err != nil:
		return "error: " + err.Error(), nil
	case r.ExitCode != 0:
		return "error: the copy failed: " + string(llm.JSON(r)), nil
	}
	head := make([]byte, 512)
	n, _ := kept.ReadAt(head, 0)
	if _, err := kept.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	kind := files.TypeOf(file, head[:n])
	version, err := t.files.Keep(ctx, file, kept, size, kind)
	ok := fmt.Sprintf("ok, %d bytes in %s, version %s", size, file, version)
	if size > files.MaxSize && strings.HasPrefix(kind, "text/") {
		ok += fmt.Sprintf(". It is text of more than %d bytes: fs_read reads it only by lines, and fs_append and fs_write don't change it. To keep writing in it, split it", files.MaxSize)
	}
	return t.file(ok, err)
}
