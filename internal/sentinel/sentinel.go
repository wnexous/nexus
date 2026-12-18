// Package sentinel runs sentinels: scripts kept in the database, with no
// model, that run for each event of the types they subscribe to and create
// events when something changes. To run every so often, one subscribes to
// a cron's events.
//
// A script exports a function. It gets {event, last, secrets}: the event, its
// last output (null at first) and the secrets it may read. What it returns is
// its output: a text, or JSON if it returns something else; nothing is "".
// A sentinel that fires on "output" creates an event every time there is
// one; on "change", when it differs from the last, but not the first time.
// Its events are of the type it was given, sentinel.<slug> by default, and
// don't come back to it.
package sentinel

import (
	"context"
	"errors"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nexus/internal/db"
)

// poll is how often to look for events without being told, as for retries.
const poll = 30 * time.Second

// Runner runs the sentinels with events, one event at a time each.
type Runner struct {
	Pool *pgxpool.Pool
	Deno Executor // Deno here, or a sandbox of its own

	mu      sync.Mutex
	running map[string]bool // true: look for events again before stopping
	workers sync.WaitGroup
}

// Run runs sentinels until ctx is done.
func (r *Runner) Run(ctx context.Context) error {
	err := r.run(ctx)
	if ctx.Err() != nil {
		return nil
	}
	return err
}

func (r *Runner) run(ctx context.Context) error {
	// Not from the pool, which it would keep one less.
	conn, err := pgx.ConnectConfig(ctx, r.Pool.Config().ConnConfig.Copy())
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	if _, err := conn.Exec(ctx, "LISTEN events"); err != nil {
		return err
	}

	r.running = map[string]bool{}
	defer r.workers.Wait()
	for {
		if err := r.dispatch(ctx); err != nil && ctx.Err() == nil {
			log.Printf("sentinels: %v", err)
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

// dispatch starts a worker for each sentinel with events.
func (r *Runner) dispatch(ctx context.Context) error {
	slugs, err := db.New(r.Pool).SentinelsWithEvents(ctx)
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
		ran, err := r.RunNext(ctx, slug)
		if err != nil && ctx.Err() == nil {
			log.Printf("sentinel %s: %v", slug, err)
		}
		if ran && err == nil {
			continue
		}
		r.mu.Lock()
		again := r.running[slug] && err == nil
		if again {
			r.running[slug] = false
		} else {
			delete(r.running, slug)
		}
		r.mu.Unlock()
		if !again {
			return
		}
	}
}

// RunNext runs a sentinel for its oldest event, if it is on and has one.
func (r *Runner) RunNext(ctx context.Context, slug string) (ran bool, err error) {
	q := db.New(r.Pool)
	s, err := q.GetSentinel(ctx, slug)
	if err != nil || !s.Enabled {
		return false, err
	}
	event, err := q.NextSentinelEvent(ctx, slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	secrets, err := Secrets(ctx, q, s.Secrets)
	if err != nil {
		return false, err
	}
	output, printed, err := r.Deno.Exec(ctx, s.Code, Input{
		Event:   EventInput{ID: event.ID, Type: event.EventType, Context: event.Context, Source: event.Source, CreatedAt: event.CreatedAt},
		Last:    s.LastOutput,
		Secrets: secrets,
	})
	if ctx.Err() != nil {
		return false, ctx.Err() // it runs again after the restart
	}
	printed = clean(printed)
	if err == nil {
		err = pgx.BeginFunc(ctx, r.Pool, func(tx pgx.Tx) error {
			return save(ctx, db.New(tx), s, event, clean(output), printed)
		})
		if err == nil {
			return true, nil
		}
	}
	return true, q.SentinelFailed(ctx, db.SentinelFailedParams{Slug: slug, EventID: event.ID, Error: clean(err.Error()), Log: printed})
}

// Fires says whether a sentinel creates an event for an output.
func Fires(s db.Sentinel, output string) bool {
	if output == "" {
		return false
	}
	return s.Fires == "output" || s.LastOutput != nil && *s.LastOutput != output
}

// save keeps a run's output, and creates its event if it fires.
func save(ctx context.Context, q *db.Queries, s db.Sentinel, parent db.Event, output, printed string) error {
	if Fires(s, output) {
		_, err := q.CreateEvent(ctx, db.CreateEventParams{
			EventType: s.EventType, Context: output, Source: "sentinel:" + s.Slug, ParentIds: []string{parent.ID},
		})
		if err != nil {
			return err
		}
	}
	return q.SentinelRan(ctx, db.SentinelRanParams{Slug: s.Slug, EventID: parent.ID, Output: &output, Log: printed})
}

// Secrets returns the values of the secrets with these keys; those that
// don't exist are left out.
func Secrets(ctx context.Context, q *db.Queries, keys []string) (map[string]string, error) {
	rows, err := q.SecretsByKey(ctx, keys)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, row := range rows {
		out[row.Key] = row.Value
	}
	return out, nil
}

// clean makes text fit in Postgres.
func clean(s string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s, "\uFFFD"), "\x00", "")
}
