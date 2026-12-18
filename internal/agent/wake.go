package agent

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nexus/internal/db"
)

// An agent that must look at something again later asks to be called then,
// instead of waiting or polling in a turn, which spends calls on nothing:
// at that time it gets an event wake.<slug> with the note it wrote. It has
// one wake-up at a time, so that it can't fill the future with them.

const (
	// maxWake is the furthest wake-up, in minutes: a week.
	maxWake = 7 * 24 * 60
	// maxWakeNote is how long its note may be.
	maxWakeNote = 1000
)

type wakeArgs struct {
	InMinutes float64 `json:"in_minutes"`
	Note      string  `json:"note"`
}

// when says a time as a person would, in the zone of the crons.
func when(t time.Time) string {
	t = t.In(time.Local)
	if now := time.Now().In(time.Local); t.YearDay() == now.YearDay() && t.Year() == now.Year() {
		return t.Format("15:04")
	}
	return t.Format("Monday 2006-01-02 15:04")
}

// lasted says how long something took, to the minute: "3 h 12 min".
func lasted(d time.Duration) string {
	d = d.Round(time.Minute)
	switch h, m := int(d.Hours()), int(d.Minutes())%60; {
	case d < time.Minute:
		return "less than a minute"
	case h >= 48:
		return fmt.Sprintf("%d days", h/24)
	case h > 0 && m > 0:
		return fmt.Sprintf("%d h %d min", h, m)
	case h > 0:
		return fmt.Sprintf("%d h", h)
	default:
		return fmt.Sprintf("%d min", m)
	}
}

// wake sets the agent's wake-up, or cancels it with in_minutes 0.
func (t *turn) wake(ctx context.Context, a wakeArgs) (string, error) {
	old, err := t.q.GetWake(ctx, t.agent)
	had := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	if a.InMinutes == 0 {
		if !had {
			return "you have no wake-up set", nil
		}
		if _, err := t.q.CancelWake(ctx, t.agent); err != nil {
			return "", err
		}
		return fmt.Sprintf("cancelled: the wake-up you had for %s", when(old.At)), nil
	}
	note := clean(strings.TrimSpace(a.Note))
	minutes := int32(math.Ceil(a.InMinutes))
	switch {
	case a.InMinutes < 1 || math.IsNaN(a.InMinutes):
		return "error: in_minutes is 1 or more; 0 cancels the wake-up you have", nil
	case a.InMinutes > maxWake:
		return fmt.Sprintf("error: in_minutes is at most %d, a week: for what repeats, make a cron with nexus_api", maxWake), nil
	case note == "":
		return "error: write in note what to look at then, and why: it is all you will be told", nil
	case len([]rune(note)) > maxWakeNote:
		return fmt.Sprintf("error: the note has more than %d characters: keep the details in a file and name it", maxWakeNote), nil
	}
	set, err := t.q.SetWake(ctx, db.SetWakeParams{AgentSlug: t.agent, Minutes: minutes, Note: note})
	if err != nil {
		return "", err
	}
	out := fmt.Sprintf("set: at %s, in %s, you get an event wake.%s with your note.", when(set.At), lasted(time.Until(set.At)), t.agent)
	if had {
		out += fmt.Sprintf(" It replaces the one you had for %s (%q): you have one at a time.", when(old.At), short(old.Note, 80))
	}
	return out + " Don't wait for it in this turn: go on with the rest, or end the turn.", nil
}

// short keeps the start of a text.
func short(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// fireWakes gives each agent the wake-up whose time came, as an event of
// its own, directed to it.
func (r *Runner) fireWakes(ctx context.Context) error {
	return pgx.BeginFunc(ctx, r.Pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		due, err := q.DueWakes(ctx)
		if err != nil {
			return err
		}
		for _, w := range due {
			text := fmt.Sprintf("The wake-up you set at %s, %s ago, with this note: %s", when(w.CreatedAt), lasted(time.Since(w.CreatedAt)), w.Note)
			if _, err := q.CreateEvent(ctx, db.CreateEventParams{
				EventType: "wake." + w.AgentSlug, Context: text, Agents: []string{w.AgentSlug}, Source: "agent:" + w.AgentSlug,
			}); err != nil {
				return err
			}
			log.Printf("agent %s: woken as it asked", w.AgentSlug)
		}
		return nil
	})
}

// clock is the first line of the message that opens a turn: what time it
// is, and how long ago the agent's last turn ended. It is written once, into
// the message, so it never changes what was sent before.
func (run *run) clock(ctx context.Context) (string, error) {
	now := time.Now().In(time.Local)
	line := nexus + "Now: " + now.Format("Monday 2006-01-02 15:04 (UTC-07:00)") + ". "
	last, err := run.q.LastTurnEnd(ctx, db.LastTurnEndParams{AgentSlug: run.agent.Slug, ThisTurn: run.turn.ID})
	switch {
	case errors.Is(err, pgx.ErrNoRows) && run.seq == 0:
		line += "This is your first turn."
	case errors.Is(err, pgx.ErrNoRows):
		// The session has turns from before Nexus kept when each ended.
	case err != nil:
		return "", err
	case run.seq == 0:
		line += "This is the first turn of a new session; your last turn ended " + lasted(now.Sub(last)) + " ago."
	default:
		line += "Your last turn ended " + lasted(now.Sub(last)) + " ago."
	}
	return line + "\n\n", nil
}
