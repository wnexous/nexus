// Package agent runs the agents. Each one has a single long session: its
// events come in as messages, and it uses tools until it has nothing more to
// do. Then the turn's messages and deliveries are saved at once.
package agent

import (
	"context"
	"errors"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nexus/internal/browser"
	"nexus/internal/db"
	"nexus/internal/files"
	"nexus/internal/index"
	"nexus/internal/phone"
)

// lockID is the Postgres advisory lock held by the one running core.
const lockID = 0x6e65787573 // "nexus"

// poll is how often to look for events without being notified: it finds
// retries that came due.
const poll = time.Minute

// Runner runs every agent that has events, each in its own goroutine.
type Runner struct {
	Pool     *pgxpool.Pool
	Connect  Connect
	Files    files.Store      // nil if it isn't set up
	API      http.Handler     // the web app's, which agents use as people do; nil if it isn't set up
	Index    *index.Index     // of what the files say, for fs_search; nil if it isn't set up
	Browsers *browser.Manager // the browsers agents drive; nil if there are none
	Phones   *phone.Manager   // the phones agents drive; nil if they aren't set up
	Motor    Motor            // where the Claude Agent SDK runs, for the engines of that kind; nil if there is none

	workers sync.WaitGroup
	mu      sync.Mutex
	running map[string]bool // by agent; true: look at its inbox once more
	turns   sync.Map        // the agents with a turn being run now
}

// Run runs the agents until ctx is done. It fails if another core is running
// or if it loses its connection, and with it the lock.
func (r *Runner) Run(ctx context.Context) error {
	err := r.run(ctx)
	if ctx.Err() != nil {
		return nil
	}
	return err
}

func (r *Runner) run(ctx context.Context) error {
	// Not from the pool: the lock lasts as long as this connection.
	conn, err := pgx.ConnectConfig(ctx, r.Pool.Config().ConnConfig.Copy())
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	var locked bool
	if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", int64(lockID)).Scan(&locked); err != nil {
		return err
	}
	if !locked {
		return errors.New("another nexus is already running on this database")
	}
	if _, err := conn.Exec(ctx, "LISTEN events; LISTEN agents"); err != nil {
		return err
	}

	r.running = map[string]bool{}
	workCtx, stop := context.WithCancel(ctx)
	defer r.workers.Wait() // before conn closes and frees the lock
	defer stop()
	r.workers.Go(func() { r.watchJobs(workCtx) })
	for {
		if err := r.dispatch(workCtx); err != nil && ctx.Err() == nil {
			log.Printf("agents: %v", err)
		}
		wait, cancel := context.WithTimeout(ctx, poll)
		_, err := conn.WaitForNotification(wait)
		timedOut := wait.Err() != nil
		cancel()
		if err != nil && (!timedOut || ctx.Err() != nil) {
			return err
		}
	}
}

// dispatch starts a worker for each agent with events. If it already has one,
// that worker looks at the inbox once more before it stops.
func (r *Runner) dispatch(ctx context.Context) error {
	slugs, err := db.New(r.Pool).AgentsWithEvents(ctx)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, slug := range slugs {
		if _, ok := r.running[slug]; ok {
			r.running[slug] = true
			continue
		}
		r.running[slug] = false
		r.workers.Go(func() { r.work(ctx, slug) })
	}
	return nil
}

func (r *Runner) work(ctx context.Context, slug string) {
	for {
		again, err := r.Turn(ctx, slug)
		if err != nil && ctx.Err() == nil {
			log.Printf("agent %s: %v", slug, err)
		}
		if again && ctx.Err() == nil {
			continue
		}
		r.mu.Lock()
		if !r.running[slug] || err != nil || ctx.Err() != nil {
			delete(r.running, slug)
			r.mu.Unlock()
			return
		}
		r.running[slug] = false
		r.mu.Unlock()
	}
}
