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
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nexus/internal/db"
)

// Kinds are the fields of Meta's webhooks for an account: what each sends
// becomes events instagram.<slug>.<field>, of the fields the account takes,
// which Nexus subscribes it to (Subscribable). They are those an account's
// subscription takes, as Meta's own refusal of another listed them on
// 2026-12-19, and messaging_handover. Six of them are in none of Meta's
// documentation, nor on its app dashboard: comment_poll_response, follow,
// messaging_optins, onboarding_welcome_message_series, share_to_story and
// story_poll_response; whatever comes of them becomes events too.
var Kinds = []string{"comment_poll_response", "comments", "follow", "live_comments", "mentions", "message_edit",
	"message_reactions", "messages", "messaging_handover", "messaging_optins", "messaging_postbacks",
	"messaging_referral", "messaging_seen", "onboarding_welcome_message_series", "share_to_story", "standby",
	"story_insights", "story_poll_response"}

// appOnly are the kinds an account's subscription doesn't take, as Meta
// answers (#100): only the app's dashboard subscribes to them, and an
// account gets every field the app has.
var appOnly = []string{"messaging_handover"}

// Subscribable are the kinds of these that an account is subscribed to.
func Subscribable(kinds []string) []string {
	return slices.DeleteFunc(slices.Clone(kinds), func(k string) bool { return slices.Contains(appOnly, k) })
}

// DefaultKinds are those of a new account: what people write to it.
var DefaultKinds = []string{"comments", "messages"}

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

// entry is what happened to one account: direct messages and what is done
// to them come in messaging (or in standby, when another app has the
// conversation), the other fields in changes.
type entry struct {
	ID        string            `json:"id"` // the professional account
	Messaging []json.RawMessage `json:"messaging"`
	Standby   []json.RawMessage `json:"standby"`
	Changes   []change          `json:"changes"`
	// A comment may come in the entry itself, not in changes.
	change
}

type change struct {
	Field string          `json:"field"`
	Value json.RawMessage `json:"value"`
}

// sender is who did what an item of messaging or standby says.
type sender struct {
	Sender struct {
		ID string `json:"id"`
	} `json:"sender"`
}

// message is a direct message, as an item of messaging has it.
type message struct {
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
}

// comment is a comment, as the fields comments and live_comments have it.
type comment struct {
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
}

// Message is the context of an event instagram.<slug>.messages: a direct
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

// Comment is the context of an event instagram.<slug>.comments or
// .live_comments: a comment on one of the account's posts or live videos, or
// an answer to one (parent).
type Comment struct {
	ID        string `json:"comment_id"`
	From      string `json:"from"`
	Username  string `json:"username,omitempty"`
	Text      string `json:"text"`
	Media     string `json:"media_id,omitempty"`
	MediaType string `json:"media_type,omitempty"`
	Parent    string `json:"parent_id,omitempty"`
}

// keys are the keys an item of messaging (or standby) has what it says
// under, and the field that sends each, in the order they are looked for.
var keys = []struct{ key, field string }{
	{"message", "messages"},
	{"message_edit", "message_edit"},
	{"reaction", "message_reactions"},
	{"read", "messaging_seen"},
	{"postback", "messaging_postbacks"},
	{"referral", "messaging_referral"},
	{"optin", "messaging_optins"},
	{"pass_thread_control", "messaging_handover"},
	{"take_thread_control", "messaging_handover"},
	{"request_thread_control", "messaging_handover"},
	{"app_roles", "messaging_handover"},
}

// Receive turns a notification for the app into events of its accounts.
// What an account did itself (an echo of its own message, its own replies)
// isn't an event: an agent would answer itself. What isn't of an account of
// Nexus, or of a field it doesn't take, is let go.
//
// A direct message becomes a Message, and a comment a Comment. What else
// comes in messaging or standby becomes {"from": <the person's id>, <its
// key>: <what Meta sent under it>}, as {"from": "...", "reaction": {...}}; and
// what else comes in changes, the value Meta sent, as it is.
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
		var found []found
		for _, raw := range e.Messaging {
			found = append(found, fromMessaging(account.AccountID, raw, "")...)
		}
		for _, raw := range e.Standby {
			found = append(found, fromMessaging(account.AccountID, raw, "standby")...)
		}
		changes := e.Changes
		if e.Field != "" {
			changes = append(changes, e.change)
		}
		for _, c := range changes {
			found = append(found, fromChange(account.AccountID, c)...)
		}
		for _, f := range found {
			if !slices.Contains(account.Kinds, f.field) {
				continue
			}
			if err := create(ctx, q, account.Slug, f.field, f.field+":"+f.id, f.context); err != nil {
				return err
			}
		}
		if len(found) > 0 {
			if err := q.InstagramHeard(ctx, account.Slug); err != nil {
				return err
			}
		}
	}
	return nil
}

// found is what an item of a notification becomes: an event of a field, the
// id Meta sends it again by, and its context.
type found struct {
	field, id string
	context   any
}

// fromMessaging reads an item of messaging, or of standby (field), which
// has items as those of messaging.
func fromMessaging(account string, raw json.RawMessage, field string) []found {
	var who sender
	var item map[string]json.RawMessage
	if json.Unmarshal(raw, &who) != nil || json.Unmarshal(raw, &item) != nil || who.Sender.ID == account {
		return nil
	}
	for _, k := range keys {
		said, ok := item[k.key]
		if !ok {
			continue
		}
		if field == "" && k.key == "message" {
			var m message
			if json.Unmarshal(said, &m) != nil || m.IsEcho || m.IsDeleted || m.MID == "" {
				return nil
			}
			msg := Message{From: who.Sender.ID, Text: m.Text, ID: m.MID}
			for _, a := range m.Attachments {
				msg.Attachments = append(msg.Attachments, Attachment{Type: a.Type, URL: a.Payload.URL})
			}
			if r := m.ReplyTo; r != nil {
				msg.ReplyTo = r.MID
				if r.Story != nil {
					msg.Story = r.Story.URL
				}
			}
			return []found{{k.field, msg.ID, msg}}
		}
		if field == "" {
			field = k.field
		}
		return []found{{field, digest(raw), map[string]any{"from": who.Sender.ID, k.key: said}}}
	}
	// What no field is known to send under: to learn it.
	names := slices.Sorted(maps.Keys(item))
	log.Printf("instagram: an item of %s that no kind takes, with %s", cmp.Or(field, "messaging"), strings.Join(names, ", "))
	return nil
}

// fromChange reads an item of changes.
func fromChange(account string, c change) []found {
	if !slices.Contains(Kinds, c.Field) || len(c.Value) == 0 || string(c.Value) == "null" {
		return nil
	}
	var v comment
	if json.Unmarshal(c.Value, &v) != nil || v.From.ID == account {
		return nil
	}
	if c.Field == "comments" || c.Field == "live_comments" {
		v.ID = cmp.Or(v.ID, v.CommentID)
		if v.ID == "" {
			return nil
		}
		return []found{{c.Field, v.ID, Comment{ID: v.ID, From: v.From.ID, Username: v.From.Username, Text: v.Text,
			Media: v.Media.ID, MediaType: v.Media.Type, Parent: v.ParentID}}}
	}
	return []found{{c.Field, digest(c.Value), c.Value}}
}

// digest names what has no id of its own by what it says: what Meta sends
// again is the same.
func digest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:12])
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
