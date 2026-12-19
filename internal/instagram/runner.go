package instagram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nexus/internal/db"
)

// Runner sends the events instagram.<slug>.enviar, and refreshes the accounts'
// tokens before they expire.
type Runner struct {
	Pool   *pgxpool.Pool
	Client Graph // its URL is each integration's; this has the HTTP client
}

const (
	sendEvery    = 2 * time.Second
	refreshEvery = time.Hour
)

// Run sends and refreshes until ctx is done.
func (r *Runner) Run(ctx context.Context) error {
	q := db.New(r.Pool)
	refreshed := time.Time{}
	for {
		r.SendAll(ctx, q)
		if time.Since(refreshed) > refreshEvery {
			r.RefreshAll(ctx, q)
			refreshed = time.Now()
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(sendEvery):
		}
	}
}

func (r *Runner) graph(url, login string) Graph {
	g := r.Client
	g.URL, g.Login = url, login
	return g
}

// SendAll sends what is due.
func (r *Runner) SendAll(ctx context.Context, q *db.Queries) {
	due, err := q.DueInstagramSends(ctx)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("instagram: %v", err)
		}
		return
	}
	for _, d := range due {
		reason, err := r.send(ctx, q, d)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			q.InstagramSent(ctx, db.InstagramSentParams{EventID: d.EventID, InstagramSlug: d.Slug, Reason: &reason})
			continue
		}
		log.Printf("instagram %s: sending event %s: %v", d.Slug, d.EventID, err)
		var mistake Mistake
		var refused *GraphError
		final := errors.As(err, &mistake) || errors.As(err, &refused) && refused.Final()
		why := err.Error()
		status, failed := q.InstagramSendFailed(ctx, db.InstagramSendFailedParams{
			EventID: d.EventID, InstagramSlug: d.Slug, Reason: &why, Final: final,
		})
		if failed == nil && status == "pending" {
			gaveUp(ctx, q, d, err)
		}
	}
}

// Unsent is the kind of the event that tells an agent that its message did
// not go: instagram.<slug>.nao-enviada, directed to it, as WhatsApp's.
const Unsent = "nao-enviada"

// gaveUp tells the agent that asked for a message that it did not go, since
// to the agent an event it created was a message sent.
func gaveUp(ctx context.Context, q *db.Queries, d db.DueInstagramSendsRow, why error) {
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
		EventType: "instagram." + d.Slug + "." + Unsent, Source: "nexus", Agents: []string{agent},
		ParentIds: []string{d.EventID}, Dedupe: &dedupe,
		Context: fmt.Sprintf("Your Instagram message of event %s was NOT sent, and nobody received it: %s. It was: %q. "+
			"If it still matters, emit instagram.%s.enviar again, fixing what that says; if you told someone it was sent, it wasn't.",
			d.EventID, why, was, d.Slug),
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) && ctx.Err() == nil {
		log.Printf("instagram %s: telling %s that event %s did not go: %v", d.Slug, agent, d.EventID, err)
	}
}

// Outgoing is what an event instagram.<slug>.enviar asks to send: a text,
// as a direct message to a person (to), or about a comment (comment): a
// public reply under it, or, with private, a direct message to who wrote it.
type Outgoing struct {
	To      string `json:"to"`
	Comment string `json:"comment"`
	Private bool   `json:"private"`
	Text    string `json:"text"`
}

// maxDM is the most a direct message has, in bytes, as Meta takes it.
const maxDM = 1000

// answerable are the kinds whose comment_id is a comment a reply goes under.
// Of the others, what has a from is answered by a direct message to them.
var answerable = []string{"comments", "live_comments"}

// Address reads what an event instagram.<slug>.enviar asks to send, its
// context as a text or an Outgoing. Without to or comment, it answers what it
// follows from: the nearest event of the account among its parents that
// says who did it, a direct message to who wrote a message (or reacted, or
// tapped a button), or a public reply under a comment. What is wrong with it
// is a Mistake.
func Address(ctx context.Context, q *db.Queries, slug, context string, parents []string) (Outgoing, error) {
	out := Outgoing{Text: context}
	var in Outgoing
	if json.Unmarshal([]byte(context), &in) == nil && in.Text != "" {
		out = in
	}
	switch {
	case strings.TrimSpace(out.Text) == "":
		return out, Mistake("the event has no text to send")
	case out.To != "" && out.Comment != "":
		return out, Mistake("send to a person (to) or about a comment (comment), not both")
	case out.Private && out.Comment == "" && out.To == "":
		// A private reply to what it answers: found below.
	case out.To != "" || out.Comment != "":
		return out, check(out)
	}
	found, err := q.ParentMessages(ctx, db.ParentMessagesParams{Ids: parents, Source: "instagram:" + slug})
	if err != nil {
		return out, err
	}
	var people, comments []string
	for _, p := range found {
		if p.Depth != found[0].Depth {
			break // only the nearest: what came before those is another matter
		}
		var m struct {
			From      string `json:"from"`
			CommentID string `json:"comment_id"`
		}
		if json.Unmarshal([]byte(p.Context), &m) != nil {
			continue
		}
		kind := strings.TrimPrefix(p.EventType, "instagram."+slug+".")
		switch {
		case m.CommentID != "" && slices.Contains(answerable, kind):
			comments = append(comments, m.CommentID)
		case m.From != "":
			people = append(people, m.From)
		}
	}
	switch {
	case len(people)+len(comments) == 0:
		return out, Mistake(`it answers no message nor comment of this account, nor anything someone did: say whom it goes to, as {"to": "<the person's id>", "text": "..."} or {"comment": "<comment id>", "text": "..."}`)
	case len(people)+len(comments) > 1:
		return out, Mistake(`it follows from several messages or comments: say which, as {"to": "<the person's id>", "text": "..."} or {"comment": "<comment id>", "text": "..."}`)
	case len(comments) == 1:
		out.Comment = comments[0]
	case out.Private:
		return out, Mistake(`private is for a reply to a comment, and it answers a direct message: send the text alone`)
	default:
		out.To = people[0]
	}
	return out, check(out)
}

// check refuses what Meta wouldn't take.
func check(out Outgoing) error {
	if (out.To != "" || out.Private) && len(out.Text) > maxDM {
		return Mistake(fmt.Sprintf("a direct message has up to %d bytes, and this has %d: split it", maxDM, len(out.Text)))
	}
	if !utf8.ValidString(out.Text) {
		return Mistake("the text isn't UTF-8")
	}
	return nil
}

// send sends one event, as Address says.
func (r *Runner) send(ctx context.Context, q *db.Queries, d db.DueInstagramSendsRow) (string, error) {
	out, err := Address(ctx, q, d.Slug, d.Context, d.ParentIds)
	if err != nil {
		return "", err
	}
	g := r.graph(d.Url, d.Login)
	switch {
	case out.Comment != "" && out.Private:
		id, err := g.Message(ctx, d.Token, d.AccountID, Recipient{CommentID: out.Comment}, out.Text)
		if err != nil {
			return "", err
		}
		return "sent in private to who wrote comment " + out.Comment + sent(id), nil
	case out.Comment != "":
		id, err := g.Reply(ctx, d.Token, out.Comment, out.Text)
		if err != nil {
			return "", err
		}
		return "replied under comment " + out.Comment + sent(id), nil
	}
	id, err := g.Message(ctx, d.Token, d.AccountID, Recipient{ID: out.To}, out.Text)
	if err != nil {
		return "", err
	}
	return "sent to " + out.To + sent(id), nil
}

func sent(id string) string {
	if id == "" {
		return ""
	}
	return ", as " + id
}

// RefreshAll refreshes the tokens of Instagram Login a week old or more: a
// long-lived token lasts 60 days from its last refresh. One that fails says
// why on its page, and is tried again in an hour.
func (r *Runner) RefreshAll(ctx context.Context, q *db.Queries) {
	list, err := q.InstagramsToRefresh(ctx)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("instagram: %v", err)
		}
		return
	}
	for _, a := range list {
		if err := r.Refresh(ctx, q, a.Slug, a.Url, a.Token, a.AccountID, a.Username); err != nil && ctx.Err() == nil {
			log.Printf("instagram %s: refreshing its token: %v", a.Slug, err)
			q.InstagramProblem(ctx, db.InstagramProblemParams{Slug: a.Slug, LastError: "the token couldn't be refreshed: " + err.Error()})
		}
	}
}

// Refresh refreshes one account's token, and keeps the new one.
func (r *Runner) Refresh(ctx context.Context, q *db.Queries, slug, url, token, account, username string) error {
	fresh, lasts, err := r.graph(url, Instagram).Refresh(ctx, token)
	if err != nil {
		return err
	}
	var expires *time.Time
	if lasts > 0 {
		t := time.Now().Add(lasts)
		expires = &t
	}
	if err := q.SetInstagramToken(ctx, db.SetInstagramTokenParams{
		Slug: slug, Token: fresh, TokenExpiresAt: expires, AccountID: account, Username: username,
	}); err != nil {
		return err
	}
	return q.InstagramProblem(ctx, db.InstagramProblemParams{Slug: slug, LastError: ""})
}
