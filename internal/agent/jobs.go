package agent

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5"

	"nexus/internal/connection/ssh"
	"nexus/internal/db"
	"nexus/internal/llm"
	"nexus/internal/wallet"
)

const (
	// jobsEvery is how often Nexus looks at the jobs that run by themselves.
	jobsEvery = 30 * time.Second
	// jobLife is how long a job may run before Nexus kills it.
	jobLife = 24 * time.Hour
	// jobLook is how long a look at a job, or a kill, may take.
	jobLook = time.Minute
)

// watchJobs looks after the jobs that run by themselves, until ctx is done:
// when one ends, its result becomes an event for the agent that started it.
// It starts by looking, so a job that ended while Nexus was down is found.
func (r *Runner) watchJobs(ctx context.Context) {
	for {
		if err := r.lookAtJobs(ctx); err != nil && ctx.Err() == nil {
			log.Printf("jobs: %v", err)
		}
		if err := r.fireWakes(ctx); err != nil && ctx.Err() == nil {
			log.Printf("wake-ups: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(jobsEvery):
		}
	}
}

// lookAtJobs looks once at every job that runs by itself.
func (r *Runner) lookAtJobs(ctx context.Context) error {
	q := db.New(r.Pool)
	jobs, err := q.OpenJobs(ctx)
	if err != nil {
		return err
	}
	for _, job := range jobs {
		if err := r.lookAtJob(ctx, q, job); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// The server may be out of reach for now: the job is looked at again later.
			log.Printf("job %s on %s: %v", job.ID, job.Connection, err)
		}
	}
	return nil
}

func (r *Runner) lookAtJob(ctx context.Context, q *db.Queries, job db.Job) error {
	server, err := q.GetConnection(ctx, job.Connection)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, jobLook)
	defer cancel()
	state, err := ssh.Wait(ctx, server, job.ID, 0)
	if err != nil {
		return err
	}
	values, err := wallet.Values(ctx, q, job.Secrets)
	if err != nil {
		return err
	}
	hide(&state, values)
	var last *string
	if state.LastLine != "" {
		last = &state.LastLine
	}
	result := map[string]any{
		"job": job.ID, "connection": job.Connection, "command": middle(job.Command, 300, 300), "seconds": int(time.Since(job.StartedAt).Seconds()),
	}
	set := db.SetJobParams{ID: job.ID, LastLine: last}
	switch {
	case state.Status == "done":
		code := int32(state.ExitCode)
		set.Status, set.ExitCode = "done", &code
		result["exit_code"], result["stdout"], result["stderr"] = state.ExitCode, state.Stdout, state.Stderr
	case state.Status == "running" && time.Since(job.StartedAt) < jobLife:
		set.Status = "running"
		return q.SetJob(ctx, set)
	case state.Status == "running":
		if err := ssh.Kill(ctx, server, job.ID); err != nil {
			return err
		}
		set.Status = "killed"
		result["error"] = fmt.Sprintf("killed: it ran for %s, the most a command may. What it wrote is on the server, in ~/.nexus/jobs/%s", jobLife, job.ID)
		result["stdout"], result["stderr"] = state.Stdout, state.Stderr
	case state.Status == "none" && job.Status == "starting":
		// It never got to the server, and the turn that would start it ended.
		set.Status = "lost"
		return q.SetJob(ctx, set)
	default: // lost, or gone from the server
		set.Status = "lost"
		result["error"] = "lost: the command's process is gone and left no exit code. The server may have restarted, or something killed it. What it wrote is on the server, in ~/.nexus/jobs/" + job.ID
		result["stdout"], result["stderr"] = state.Stdout, state.Stderr
	}
	// The event first: if the job's row then fails to change, the next look
	// tries again, and the event, which has the job as its key, is not doubled.
	dedupe := "job:" + job.ID
	_, err = q.CreateEvent(ctx, db.CreateEventParams{
		EventType: "ssh." + job.Connection + ".result", Source: "ssh:" + job.Connection, Context: clean(string(llm.JSON(result))),
		Agents: []string{job.AgentSlug}, ParentIds: job.ParentIds, Dedupe: &dedupe,
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	return q.SetJob(ctx, set)
}

// killJobs ends the jobs a turn started that still run: the turn was stopped.
func (run *run) killJobs(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), jobLook)
	defer cancel()
	jobs, err := run.q.TurnJobs(ctx, &run.turn.ID)
	if err != nil {
		log.Printf("agent %s: the jobs of its turn: %v", run.agent.Slug, err)
		return
	}
	for _, job := range jobs {
		server, err := run.q.GetConnection(ctx, job.Connection)
		if err == nil {
			err = ssh.Kill(ctx, server, job.ID)
		}
		if err == nil {
			err = run.q.SetJob(ctx, db.SetJobParams{ID: job.ID, Status: "killed"})
		}
		if err != nil {
			// It stays as it is: Nexus goes on looking after it.
			log.Printf("agent %s: killing job %s on %s: %v", run.agent.Slug, job.ID, job.Connection, err)
		}
	}
}
