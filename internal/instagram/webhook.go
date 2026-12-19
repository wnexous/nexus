package instagram

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nexus/internal/db"
)

// Kinds are what of an account can become events: a direct message to it,
// and a comment on its posts.
var Kinds = []string{"message", "comment"}

// maxBody is the most of a notification that is read: Meta batches up to a
// thousand updates in one.
const maxBody = 4 << 20

// Webhook is where Meta's webhooks for an app come: /hooks/instagram/<slug>,
// <slug> the integration. It answers Meta's check of the address, and turns
// what is signed with the app's secret into events.
type Webhook struct {
	Pool *pgxpool.Pool
}

func (h Webhook) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := db.New(h.Pool)
	app, err := q.GetIntegration(r.Context(), r.PathValue("slug"))
	if err != nil || app.Kind != "instagram" {
		http.NotFound(w, r)
		return
	}
	switch r.Method {
	case http.MethodGet:
		// Meta checks the address: it sends the verify token it was given,
		// and wants its challenge back.
		given := r.URL.Query().Get("hub.verify_token")
		if r.URL.Query().Get("hub.mode") != "subscribe" || app.VerifyToken == "" ||
			subtle.ConstantTimeCompare([]byte(given), []byte(app.VerifyToken)) != 1 {
			http.Error(w, "wrong verify token", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, r.URL.Query().Get("hub.challenge"))
	case http.MethodPost:
		body, err := io.ReadAll(io.LimitReader(r.Body, maxBody))
		if err != nil {
			http.Error(w, "can't read it", http.StatusBadRequest)
			return
		}
		if !Signed(body, r.Header.Get("X-Hub-Signature-256"), app.ApiKey) {
			http.Error(w, "wrong signature", http.StatusUnauthorized)
			return
		}
		// Meta wants a quick 200 and sends again what wasn't: what it sends
		// twice is created once, by its id.
		if err := Receive(r.Context(), q, app.Slug, body); err != nil {
			log.Printf("instagram %s: %v", app.Slug, err)
			http.Error(w, "not kept: send it again", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "GET or POST", http.StatusMethodNotAllowed)
	}
}

// Signed tells whether a notification is Meta's: its X-Hub-Signature-256 is
// "sha256=" and the HMAC-SHA256 of the body with the app's secret.
func Signed(body []byte, header, secret string) bool {
	given, ok := strings.CutPrefix(header, "sha256=")
	if !ok || secret == "" {
		return false
	}
	sum, err := hex.DecodeString(given)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hmac.Equal(sum, mac.Sum(nil))
}

// notification is what Meta's webhooks send for Instagram.
type notification struct {
	Object string  `json:"object"`
	Entry  []entry `json:"entry"`
}

type entry struct {
	ID        string      `json:"id"` // the professional account
	Messaging []messaging `json:"messaging"`
	Changes   []change    `json:"changes"`
	// A comment may come in the entry itself, not in changes.
	change
}

type messaging struct {
	Sender    struct{ ID string } `json:"sender"`
	Recipient struct{ ID string } `json:"recipient"`
	Timestamp int64               `json:"timestamp"`
	Message   *struct {
		MID         string `json:"mid"`
		Text        string `json:"text"`
		IsEcho      bool   `json:"is_echo"`
		IsDeleted   bool   `json:"is_deleted"`
		Attachments []struct {
			Type    string `json:"type"`
			Payload struct {
				URL string `json:"url"`
			} `json:"payload"`
		} `json:"attachments"`
		ReplyTo *struct {
			MID   string `json:"mid"`
			Story *struct {
				ID  string `json:"id"`
				URL string `json:"url"`
			} `json:"story"`
		} `json:"reply_to"`
	} `json:"message"`
}

type change struct {
	Field string `json:"field"`
	Value *struct {
		ID        string `json:"id"`
		CommentID string `json:"comment_id"` // as Unified Login's example has it
		Text      string `json:"text"`
		From      struct {
			ID       string `json:"id"`
			Username string `json:"username"`
		} `json:"from"`
		Media struct {
			ID   string `json:"id"`
			Type string `json:"media_product_type"`
		} `json:"media"`
		ParentID string `json:"parent_id"`
	} `json:"value"`
}

// Message is the context of an event instagram.<slug>.message: a direct
// message to the account. From is the person's id (IGSID), which a direct
// message back goes to.
type Message struct {
	From        string       `json:"from"`
	Text        string       `json:"text,omitempty"`
	ID          string       `json:"id"`
	Attachments []Attachment `json:"attachments,omitempty"`
	ReplyTo     string       `json:"reply_to,omitempty"` // the message it answers
	Story       string       `json:"story,omitempty"`    // the story it answers, its URL
}

type Attachment struct {
	Type string `json:"type"`
	URL  string `json:"url,omitempty"`
}

// Comment is the context of an event instagram.<slug>.comment: a comment on
// one of the account's posts, or an answer to one (parent).
type Comment struct {
	ID        string `json:"comment_id"`
	From      string `json:"from"`
	Username  string `json:"username,omitempty"`
	Text      string `json:"text"`
	Media     string `json:"media_id,omitempty"`
	MediaType string `json:"media_type,omitempty"`
	Parent    string `json:"parent_id,omitempty"`
}

// Receive turns a notification for the app into events of its accounts.
// What an account sent itself (an echo of its own message, its own replies)
// isn't an event: an agent would answer itself. What isn't of an account of
// Nexus, or of a kind it doesn't take, is let go.
func Receive(ctx context.Context, q *db.Queries, app string, body []byte) error {
	var n notification
	if err := json.Unmarshal(body, &n); err != nil {
		return nil // nothing to keep, and nothing better if sent again
	}
	if n.Object != "" && n.Object != "instagram" {
		return nil
	}
	for _, e := range n.Entry {
		account, err := q.InstagramByAccount(ctx, db.InstagramByAccountParams{Integration: app, AccountID: e.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		} else if err != nil {
			return err
		}
		if !account.Enabled {
			continue
		}
		heard := false
		for _, m := range e.Messaging {
			if m.Message == nil || m.Message.IsEcho || m.Message.IsDeleted || m.Sender.ID == account.AccountID || m.Message.MID == "" {
				continue
			}
			heard = true
			if !slices.Contains(account.Kinds, "message") {
				continue
			}
			msg := Message{From: m.Sender.ID, Text: m.Message.Text, ID: m.Message.MID}
			for _, a := range m.Message.Attachments {
				msg.Attachments = append(msg.Attachments, Attachment{Type: a.Type, URL: a.Payload.URL})
			}
			if r := m.Message.ReplyTo; r != nil {
				msg.ReplyTo = r.MID
				if r.Story != nil {
					msg.Story = r.Story.URL
				}
			}
			if err := create(ctx, q, account.Slug, "message", "m:"+msg.ID, msg); err != nil {
				return err
			}
		}
		changes := e.Changes
		if e.Field != "" {
			changes = append(changes, e.change)
		}
		for _, c := range changes {
			v := c.Value
			if v != nil {
				v.ID = cmp.Or(v.ID, v.CommentID)
			}
			if c.Field != "comments" || v == nil || v.ID == "" || v.From.ID == account.AccountID {
				continue
			}
			heard = true
			if !slices.Contains(account.Kinds, "comment") {
				continue
			}
			comment := Comment{ID: v.ID, From: v.From.ID, Username: v.From.Username, Text: v.Text,
				Media: v.Media.ID, MediaType: v.Media.Type, Parent: v.ParentID}
			if err := create(ctx, q, account.Slug, "comment", "c:"+comment.ID, comment); err != nil {
				return err
			}
		}
		if heard {
			if err := q.InstagramHeard(ctx, account.Slug); err != nil {
				return err
			}
		}
	}
	return nil
}

// create makes the event of an account, once for what Meta sends again.
func create(ctx context.Context, q *db.Queries, slug, kind, id string, context any) error {
	b, err := json.Marshal(context)
	if err != nil {
		return err
	}
	dedupe := "instagram:" + slug + ":" + id
	_, err = q.CreateEvent(ctx, db.CreateEventParams{
		EventType: "instagram." + slug + "." + kind, Context: string(b), Source: "instagram:" + slug, Dedupe: &dedupe,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // it was there already
	}
	return err
}
