package chatwoot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nexus/internal/db"
	"nexus/internal/files"
)

// Runner does the events chatwoot.<slug>.send.
type Runner struct {
	Pool  *pgxpool.Pool
	Files files.Store // where the files to send are; nil for none
}

const sendEvery = time.Second

// Run sends until ctx is done.
func (r *Runner) Run(ctx context.Context) error {
	q := db.New(r.Pool)
	for {
		r.SendAll(ctx, q)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(sendEvery):
		}
	}
}

// SendAll does what is due.
func (r *Runner) SendAll(ctx context.Context, q *db.Queries) {
	due, err := q.DueChatwootSends(ctx)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("chatwoot: %v", err)
		}
		return
	}
	for _, d := range due {
		reason, err := r.send(ctx, q, d)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			q.ChatwootSent(ctx, db.ChatwootSentParams{EventID: d.EventID, ChatwootSlug: d.Slug, Reason: &reason})
			continue
		}
		log.Printf("chatwoot %s: event %s: %v", d.Slug, d.EventID, err)
		var mistake Mistake
		var refused *Refused
		final := errors.As(err, &mistake) || errors.As(err, &refused) && refused.Final()
		why := err.Error()
		status, failed := q.ChatwootSendFailed(ctx, db.ChatwootSendFailedParams{
			EventID: d.EventID, ChatwootSlug: d.Slug, Reason: &why, Final: final,
		})
		if failed == nil && status == "pending" {
			gaveUp(ctx, q, d, err)
		}
	}
}

// Unsent is the kind of the event that tells an agent that what it asked
// wasn't done: chatwoot.<slug>.send_failed, directed to it, as WhatsApp's.
const Unsent = "send_failed"

func gaveUp(ctx context.Context, q *db.Queries, d db.DueChatwootSendsRow, why error) {
	agent, ok := strings.CutPrefix(d.Source, "agent:")
	if !ok {
		return // a person's or a sentinel's: the event's page shows it
	}
	was := d.Context
	if len(was) > 300 {
		was = strings.ToValidUTF8(was[:300], "") + "…"
	}
	dedupe := fmt.Sprintf("unsent:%s:%d", d.EventID, d.Attempts+1)
	_, err := q.CreateEvent(ctx, db.CreateEventParams{
		EventType: "chatwoot." + d.Slug + "." + Unsent, Source: "nexus", Agents: []string{agent},
		ParentIds: []string{d.EventID}, Dedupe: &dedupe,
		Context: fmt.Sprintf("What you asked in event %s was NOT done in Chatwoot, or not all of it: %s. It was: %q. "+
			"If it still matters, emit chatwoot.%s.send again, fixing what that says.", d.EventID, why, was, d.Slug),
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) && ctx.Err() == nil {
		log.Printf("chatwoot %s: telling %s that event %s wasn't done: %v", d.Slug, agent, d.EventID, err)
	}
}

// Outgoing is what an event chatwoot.<slug>.send asks, in this order: a text
// or a file to the customer, a note only the team sees, and a new status: open
// hands the conversation over to the team, resolved closes it.
type Outgoing struct {
	Conversation int64  `json:"conversation"`
	Text         string `json:"text"`
	File         string `json:"file"`
	Note         string `json:"note"`
	Status       string `json:"status"`
}

// Address reads what an event chatwoot.<slug>.send asks, its context as a
// text or an Outgoing. Without a conversation, it is of the one it follows
// from: the nearest event of the inbox among its parents. What is wrong with
// it is a Mistake.
func Address(ctx context.Context, q *db.Queries, slug, context string, parents []string) (Outgoing, error) {
	out := Outgoing{Text: context}
	if strings.HasPrefix(strings.TrimSpace(context), "{") {
		// A customer must never get the JSON itself: what looks like one is one.
		out = Outgoing{}
		in := json.NewDecoder(strings.NewReader(context))
		in.DisallowUnknownFields()
		if err := in.Decode(&out); err != nil {
			return out, Mistake("it isn't the JSON this takes, with conversation (a number), text, file, note and status: " + err.Error())
		}
	}
	out.Text, out.Note, out.File = strings.TrimSpace(out.Text), strings.TrimSpace(out.Note), strings.TrimSpace(out.File)
	switch {
	case out.Text == "" && out.File == "" && out.Note == "" && out.Status == "":
		return out, Mistake("the event has nothing to send: a text, a file, a note or a status")
	case out.Status != "" && out.Status != Open && out.Status != Resolved:
		return out, Mistake("status is open, to hand the conversation over to the team, or resolved, to close it")
	case out.Conversation < 0:
		return out, Mistake("the conversation is its number in Chatwoot")
	case out.Conversation != 0:
		return out, nil
	}
	found, err := q.ParentMessages(ctx, db.ParentMessagesParams{Ids: parents, Source: "chatwoot:" + slug})
	if err != nil {
		return out, err
	}
	for _, p := range found {
		if p.Depth != found[0].Depth {
			break // only the nearest: what came before those is another matter
		}
		var m struct {
			Conversation int64 `json:"conversation"`
		}
		if json.Unmarshal([]byte(p.Context), &m) != nil || m.Conversation == 0 || m.Conversation == out.Conversation {
			continue
		}
		if out.Conversation != 0 {
			return out, Mistake(`it follows from several conversations: say which, as {"conversation": <its number>, "text": "..."}`)
		}
		out.Conversation = m.Conversation
	}
	if out.Conversation == 0 {
		return out, Mistake(`it answers no conversation of this inbox: say which, as {"conversation": <its number>, "text": "..."}`)
	}
	return out, nil
}

// Conversations are those of an inbox that some events are about: the
// events' own, or those that they follow from.
func Conversations(ctx context.Context, q *db.Queries, slug string, events []string) ([]int64, error) {
	found, err := q.ParentMessages(ctx, db.ParentMessagesParams{Ids: events, Source: "chatwoot:" + slug})
	if err != nil {
		return nil, err
	}
	var out []int64
	for _, p := range found {
		var m struct {
			Conversation int64 `json:"conversation"`
		}
		if json.Unmarshal([]byte(p.Context), &m) == nil && m.Conversation != 0 && !slices.Contains(out, m.Conversation) {
			out = append(out, m.Conversation)
		}
	}
	return out, nil
}

// send does one event, as Address says. What is done is kept as it goes, so
// that trying again doesn't tell the customer the same thing twice.
func (r *Runner) send(ctx context.Context, q *db.Queries, d db.DueChatwootSendsRow) (string, error) {
	out, err := Address(ctx, q, d.Slug, d.Context, d.ParentIds)
	if err != nil {
		return "", err
	}
	c := Client{URL: d.Url, Account: d.AppID, Token: d.BotToken}
	now, err := c.Conversation(ctx, out.Conversation)
	if err != nil {
		return "", err
	}
	if now.InboxID != d.InboxID {
		return "", Mistake(fmt.Sprintf("conversation %d is of another inbox", out.Conversation))
	}
	where := fmt.Sprintf("conversation %d", out.Conversation)
	var done []string
	step := 0
	do := func(what string, act func() error) error {
		step++
		if step <= int(d.Steps) {
			return nil // done by a try before
		}
		if err := act(); err != nil {
			var timeout interface{ Timeout() bool }
			if errors.As(err, &timeout) && timeout.Timeout() {
				// It may have been done: again, the customer could get it twice.
				return Mistake("Chatwoot took it without answering in time, so it may have been done: look at the conversation before asking again")
			}
			return err
		}
		done = append(done, what)
		return q.ChatwootStep(ctx, db.ChatwootStepParams{EventID: d.EventID, ChatwootSlug: d.Slug, Steps: int32(step)})
	}
	if out.Text != "" || out.File != "" {
		err := do("told the customer", func() error {
			if now.Status == Open || now.Status == Snoozed || now.Meta.AssigneeType == "User" {
				return Mistake(where + " is with a person of the team now, so the customer wasn't told: leave a note for the team instead, or let them be")
			}
			if now.CanReply != nil && !*now.CanReply {
				return Mistake("the channel doesn't let " + where + " be answered now, as WhatsApp 24 hours after the customer's last message")
			}
			if out.File == "" {
				_, err := c.Say(ctx, out.Conversation, out.Text, false)
				return err
			}
			if r.Files == nil {
				return Mistake("file storage isn't set up")
			}
			f, err := r.Files.Get(ctx, out.File)
			if errors.Is(err, files.ErrNotFound) {
				return Mistake("there is no file " + out.File)
			} else if err != nil {
				return err
			}
			_, err = c.Attach(ctx, out.Conversation, out.Text, path.Base(out.File), f.Type, f.Content)
			return err
		})
		if err != nil {
			return "", err
		}
	}
	if out.Note != "" {
		if err := do("left a note", func() error { _, err := c.Say(ctx, out.Conversation, out.Note, true); return err }); err != nil {
			return "", err
		}
	}
	if out.Status != "" && out.Status != now.Status {
		if err := do("made it "+out.Status, func() error { return c.SetStatus(ctx, out.Conversation, out.Status) }); err != nil {
			return "", err
		}
	}
	if len(done) == 0 {
		return where + " was so already", nil
	}
	return strings.Join(done, ", ") + ": " + where, nil
}
