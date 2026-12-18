// Package cron creates events at set times, which go to the agents
// subscribed to their types. It never calls an agent itself.
package cron

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/robfig/cron/v3"

	"nexus/internal/db"
)

var parser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

// Parse reads a 5-field expression, in local time.
func Parse(expression string) (cron.Schedule, error) {
	if strings.Contains(expression, "=") { // TZ=..., which can make the parser panic
		return nil, errors.New("a time zone isn't allowed")
	}
	return parser.Parse(expression)
}

// Run fires the crons that are due, every minute, until ctx is done. They are
// read each time, so changes need no reload.
func Run(ctx context.Context, pool *pgxpool.Pool) error {
	last := time.Now().Add(-time.Minute) // for what came due in a short restart
	for {
		now := time.Now()
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(now.Truncate(time.Minute).Add(time.Minute).Sub(now)):
		}
		now = time.Now()
		if err := fireDue(ctx, pool, last, now); err != nil {
			log.Printf("crons: %v", err)
			continue // they are still due next time
		}
		last = now
	}
}

// fireDue fires each enabled cron due after last and until now, once, unless
// it already ran.
func fireDue(ctx context.Context, pool *pgxpool.Pool, last, now time.Time) error {
	crons, err := db.New(pool).ListCrons(ctx)
	if err != nil {
		return err
	}
	for _, c := range crons {
		if !c.Enabled {
			continue
		}
		schedule, err := Parse(c.Expression)
		if err != nil {
			log.Printf("cron %s: %v", c.Slug, err)
			continue
		}
		from := last
		if c.LastRunAt != nil && c.LastRunAt.After(from) {
			from = c.LastRunAt.Local()
		}
		if next := schedule.Next(from); next.IsZero() || next.After(now) {
			continue
		}
		if err := Fire(ctx, pool, c); err != nil {
			return err
		}
	}
	return nil
}

// Fire creates the cron's event now. When an agent runs it, its parents are
// the events of the agent's turn.
func Fire(ctx context.Context, pool *pgxpool.Pool, c db.Cron, parents ...string) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		_, err := q.CreateEvent(ctx, db.CreateEventParams{
			EventType: c.EventType,
			Context:   c.Description,
			Source:    "cron:" + c.Slug,
			ParentIds: parents,
		})
		if err != nil {
			return err
		}
		return q.CronRan(ctx, c.Slug)
	})
}
