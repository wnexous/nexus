package chatwoot

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nexus/internal/db"
)

// The kinds of events of an inbox:
//   - message: a customer wrote in a conversation that is with the robot;
//   - returned: a person gave a conversation back to the robot.
const (
	MessageKind  = "message"
	ReturnedKind = "returned"
)

const (
	maxBody = 4 << 20
	// maxAge is how old a signed notification may be: Chatwoot signs each try
	// with its own time, and clocks aren't all right.
	maxAge = time.Hour
)

// Webhook is where the bots' webhooks come: /hooks/chatwoot/<slug>, <slug>
// the inbox's in Nexus.
type Webhook struct {
	Pool *pgxpool.Pool
}

func (h Webhook) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := db.New(h.Pool)
	inbox, err := q.GetChatwoot(r.Context(), r.PathValue("slug"))
	if errors.Is(err, pgx.ErrNoRows) {
		http.NotFound(w, r)
		return
	} else if err != nil {
		http.Error(w, "not kept: send it again", http.StatusInternalServerError)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody))
	if err != nil {
		http.Error(w, "can't read it", http.StatusBadRequest)
		return
	}
	if !Signed(body, r.Header.Get("X-Chatwoot-Timestamp"), r.Header.Get("X-Chatwoot-Signature"), inbox.BotSecret, time.Now()) {
		http.Error(w, "wrong signature", http.StatusUnauthorized)
		return
	}
	// Chatwoot waits 5 seconds. It sends again what got a 500; after any other
	// failure, a conversation of the robot goes to the team, so that no
	// customer is left without an answer while Nexus is out.
	taken, err := Receive(r.Context(), q, inbox, body)
	if err != nil {
		log.Printf("chatwoot %s: %v", inbox.Slug, err)
		http.Error(w, "not kept: send it again", http.StatusInternalServerError)
		return
	}
	if taken != 0 {
		// A person answered in a conversation of the robot: it is theirs now.
		go handOver(context.WithoutCancel(r.Context()), q, inbox, taken)
	}
	w.WriteHeader(http.StatusOK)
}

// Signed tells whether a notification is of the bot: X-Chatwoot-Signature is
// "sha256=" and the HMAC-SHA256, with the bot's secret, of the time in
// X-Chatwoot-Timestamp, a dot and the body.
func Signed(body []byte, at, header, secret string, now time.Time) bool {
	given, ok := strings.CutPrefix(header, "sha256=")
	if !ok || secret == "" {
		return false
	}
	seconds, err := strconv.ParseInt(at, 10, 64)
	if err != nil {
		return false
	}
	if age := now.Sub(time.Unix(seconds, 0)); age > maxAge || age < -maxAge {
		return false
	}
	sum, err := hex.DecodeString(given)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(at + "."))
	mac.Write(body)
	return hmac.Equal(sum, mac.Sum(nil))
}

// person is who wrote: a customer (a contact), someone of the team (a user)
// or a bot.
type person struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Email      string `json:"email"`
	Phone      string `json:"phone_number"`
	Identifier string `json:"identifier"`
	Type       string `json:"type"`
}

// conversation is one as a notification has it.
type conversation struct {
	Conversation
	Channel   string      `json:"channel"`
	Labels    []string    `json:"labels"`
	UpdatedAt json.Number `json:"updated_at"`
	Meta      struct {
		Sender       person `json:"sender"`
		AssigneeType string `json:"assignee_type"`
	} `json:"meta"`
}

func (c conversation) robots() bool {
	c.Conversation.Meta.AssigneeType = c.Meta.AssigneeType
	return c.Robots()
}

// notification is what a bot is told: a message has its conversation under
// conversation; of a conversation, its fields are the notification's own.
type notification struct {
	Event        string        `json:"event"`
	ID           int64         `json:"id"`
	MessageType  string        `json:"message_type"`
	ContentType  string        `json:"content_type"`
	Content      string        `json:"content"`
	Private      bool          `json:"private"`
	Sender       person        `json:"sender"`
	Conversation *conversation `json:"conversation"`
	Attachments  []file        `json:"attachments"`
	Changed      []map[string]struct {
		Previous any `json:"previous_value"`
		Current  any `json:"current_value"`
	} `json:"changed_attributes"`
}

// file is one a message has.
type file struct {
	Type          string `json:"file_type"`
	URL           string `json:"data_url"`
	Transcription string `json:"transcribed_text"`
}

func attachmentsOf(files []file) (out []Attachment) {
	for _, f := range files {
		out = append(out, Attachment(f))
	}
	return out
}

// Message is the context of an event chatwoot.<slug>.message.
type Message struct {
	Conversation int64        `json:"conversation"`
	From         From         `json:"from"`
	Text         string       `json:"text,omitempty"`
	Attachments  []Attachment `json:"attachments,omitempty"`
	ID           int64        `json:"id"`
	Channel      string       `json:"channel,omitempty"`
	Labels       []string     `json:"labels,omitempty"`
}

// From is the customer: contact is their number in Chatwoot.
type From struct {
	Contact    int64  `json:"contact"`
	Name       string `json:"name,omitempty"`
	Email      string `json:"email,omitempty"`
	Phone      string `json:"phone,omitempty"`
	Identifier string `json:"identifier,omitempty"` // the site's own, which it may have checked
}

type Attachment struct {
	Type          string `json:"type"`
	URL           string `json:"url,omitempty"`
	Transcription string `json:"transcription,omitempty"`
}

// Returned is the context of an event chatwoot.<slug>.returned.
type Returned struct {
	Conversation int64    `json:"conversation"`
	From         From     `json:"from"`
	Channel      string   `json:"channel,omitempty"`
	Labels       []string `json:"labels,omitempty"`
}

func fromOf(p person) From { return From{p.ID, p.Name, p.Email, p.Phone, p.Identifier} }

func channelOf(s string) string { return strings.TrimPrefix(s, "Channel::") }

// Receive turns a notification into an event, if it is one: what a customer
// writes in a conversation of the robot, or one given back to it. What is
// said in a conversation of the team is theirs, and what the robot itself
// writes isn't news. It answers the conversation of the robot that a person
// of the team answered, if that is what happened: Chatwoot leaves it with
// the robot, which would go on answering over the person.
func Receive(ctx context.Context, q *db.Queries, inbox db.Chatwoot, body []byte) (taken int64, err error) {
	var n notification
	if err := json.Unmarshal(body, &n); err != nil {
		log.Printf("chatwoot %s: a notification that can't be read: %v", inbox.Slug, err)
		return 0, nil // nothing better if sent again
	}
	if !inbox.Enabled {
		return 0, nil
	}
	switch n.Event {
	case "message_created":
		c := n.Conversation
		if c == nil || c.ID == 0 || n.Private || c.InboxID != inbox.InboxID || !c.robots() {
			return 0, nil
		}
		if n.MessageType == "outgoing" && n.Sender.Type == "user" {
			return c.ID, nil
		}
		if n.MessageType != "incoming" {
			return 0, nil
		}
		m := Message{Conversation: c.ID, From: fromOf(n.Sender), Text: n.Content, ID: n.ID, Channel: channelOf(c.Channel), Labels: c.Labels}
		m.Attachments = attachmentsOf(n.Attachments)
		return 0, create(ctx, q, inbox.Slug, MessageKind, fmt.Sprintf("message:%d", n.ID), m)
	case "conversation_updated": // conversation_status_changed doesn't say what the status was
		var c conversation
		if json.Unmarshal(body, &c) != nil || c.InboxID != inbox.InboxID || !c.robots() {
			return 0, nil
		}
		// Only from the team: a conversation that a customer reopened comes
		// with what they wrote.
		if !given(n) {
			return 0, nil
		}
		return 0, create(ctx, q, inbox.Slug, ReturnedKind, fmt.Sprintf("returned:%d:%s", c.ID, c.UpdatedAt), Returned{c.ID, fromOf(c.Meta.Sender), channelOf(c.Channel), c.Labels})
	}
	return 0, nil
}

// given tells whether a change of status was from the team's to the robot's.
func given(n notification) bool {
	for _, change := range n.Changed {
		if s, ok := change["status"]; ok {
			return s.Previous == Open || s.Previous == Snoozed
		}
	}
	return false
}

func handOver(ctx context.Context, q *db.Queries, inbox db.Chatwoot, conversation int64) {
	i, err := q.GetIntegration(ctx, inbox.Integration)
	if err == nil {
		err = Client{URL: i.Url, Account: i.AppID, Token: inbox.BotToken}.SetStatus(ctx, conversation, Open)
	}
	if err != nil {
		log.Printf("chatwoot %s: giving conversation %d to who answered it: %v", inbox.Slug, conversation, err)
	}
}

// create makes the event of an inbox, once for what Chatwoot sends again.
func create(ctx context.Context, q *db.Queries, slug, kind, id string, context any) error {
	b, err := json.Marshal(context)
	if err != nil {
		return err
	}
	var dedupe *string
	if id != "" {
		id = "chatwoot:" + slug + ":" + id
		dedupe = &id
	}
	_, err = q.CreateEvent(ctx, db.CreateEventParams{
		EventType: "chatwoot." + slug + "." + kind, Context: strings.ReplaceAll(string(b), `\u0000`, ""), Source: "chatwoot:" + slug, Dedupe: dedupe,
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) { // no rows: it was there already
		return err
	}
	return q.ChatwootHeard(ctx, slug)
}
