package cron

import (
	"context"
	"testing"
	"time"

	"nexus/internal/db"
	"nexus/internal/db/dbtest"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

var ctx = context.Background()

func TestParse(t *testing.T) {
	for expression, ok := range map[string]bool{
		"0 9 * * 1": true, "*/15 8-18 * * mon-fri": true,
		"": false, "0 9 * *": false, "60 * * * *": false, "@daily": false, "@every 1s": false, "TZ=UTC": false, "TZ=UTC 0 9 * * *": false,
	} {
		if _, err := Parse(expression); (err == nil) != ok {
			t.Errorf("Parse(%q): %v", expression, err)
		}
	}
}

func TestFireDue(t *testing.T) {
	pool := dbtest.New(t)
	q := db.New(pool)
	if _, err := q.CreateAgent(ctx, db.CreateAgentParams{Slug: "ana", Name: "Ana", EngineSlug: dbtest.Engine(t, q, "m", "")}); err != nil {
		t.Fatal(err)
	}
	if err := q.AddSubscriptions(ctx, db.AddSubscriptionsParams{AgentSlug: "ana", EventTypes: []string{"cron.*"}}); err != nil {
		t.Fatal(err)
	}
	for slug, expression := range map[string]string{"nine": "0 9 * * *", "off": "0 9 * * *", "ten": "0 10 * * *"} {
		err := q.CreateCron(ctx, db.CreateCronParams{Slug: slug, Name: slug, Description: "do it", Expression: expression, EventType: "cron." + slug})
		if err != nil {
			t.Fatal(err)
		}
	}
	// A broken one must not stop the others.
	if _, err := pool.Exec(ctx, `UPDATE crons SET enabled = false WHERE slug = 'off';
		INSERT INTO crons (slug, name, expression, event_type) VALUES ('broken', '', 'nope', 'cron.broken')`); err != nil {
		t.Fatal(err)
	}

	fired := func() (slugs []string) {
		t.Helper()
		events, err := q.Inbox(ctx, db.InboxParams{Agent: "ana", MaxEvents: 10})
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range events {
			if e.Context != "do it" || e.EventType[:5] != "cron." || e.Source != "cron:"+e.EventType[5:] {
				t.Errorf("event = %+v", e)
			}
			slugs = append(slugs, e.EventType[5:])
		}
		return slugs
	}
	at := func(hour, minute int) time.Time {
		day := time.Now().AddDate(0, 0, 1) // CronRan uses the real time, which must be before
		return time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, time.Local)
	}
	for _, tt := range []struct {
		from, to time.Time
		fired    int // in total
	}{
		{at(8, 58), at(8, 59), 0},
		{at(8, 59), at(9, 0), 1},
		{at(9, 0), at(9, 1), 1},
		{at(9, 1), at(10, 30), 2}, // late, but only once
	} {
		if err := fireDue(ctx, pool, tt.from, tt.to); err != nil {
			t.Fatal(err)
		}
		if got := fired(); len(got) != tt.fired {
			t.Errorf("until %s fired %v, want %d", tt.to.Format("15:04"), got, tt.fired)
		}
	}
	if got := fired(); len(got) != 2 || got[0] != "nine" || got[1] != "ten" {
		t.Errorf("fired %v, want nine and ten", got)
	}

	// After a restart, what already ran doesn't run again.
	if _, err := pool.Exec(ctx, "UPDATE crons SET last_run_at = $1 WHERE slug = 'nine'", at(9, 0).Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := fireDue(ctx, pool, at(8, 59), at(9, 0).Add(30*time.Second)); err != nil || len(fired()) != 2 {
		t.Errorf("it ran again: %v, %v", fired(), err)
	}
}
