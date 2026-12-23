// Package chatwoot links inboxes of Chatwoot to Nexus, so that agents answer
// customers there: what a customer writes in a conversation that is with the
// robot becomes an event chatwoot.<slug>.message, and an event
// chatwoot.<slug>.send answers it, hands it over to a person or closes it.
//
// It is WhatsApp's and Instagram's sibling: an integration of the kind
// chatwoot is an account of a Chatwoot, with an administrator's access token,
// and what it has here are its inboxes. Each gets an agent bot of Chatwoot's
// own, made by Nexus, whose webhook comes to /hooks/chatwoot/<slug>, signed
// with the bot's secret (Webhook); the Runner sends, as the bot.
//
// Whose turn it is, Chatwoot says: with a bot in the inbox, a new conversation
// is pending, the robot's; open, it is of the people of the team, and Nexus
// neither makes events of it nor answers in it. Chatwoot's code of 4.18 was
// read on 2026-12-23.
package chatwoot

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// The states of a conversation: pending is the robot's, open is the team's.
const (
	Pending  = "pending"
	Open     = "open"
	Resolved = "resolved"
	Snoozed  = "snoozed"
)

// maxAnswer is the most of an answer that is read.
const maxAnswer = 4 << 20

// Client calls an account's API with a token: an administrator's, or a bot's.
type Client struct {
	URL     string
	Account string // its number
	Token   string
	HTTP    *http.Client
}

// Mistake is why something can't be done as asked: trying again won't fix it.
type Mistake string

func (m Mistake) Error() string { return string(m) }

// Refused is what Chatwoot said when it refused.
type Refused struct {
	Status  int
	Message string
}

func (e *Refused) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("Chatwoot answered %d", e.Status)
	}
	return fmt.Sprintf("Chatwoot answered %d: %s", e.Status, e.Message)
}

// Final tells whether trying again can't help.
func (e *Refused) Final() bool {
	return e.Status/100 == 4 && e.Status != http.StatusTooManyRequests && e.Status != http.StatusRequestTimeout
}

// Do calls a route under the account, as /conversations/12, and answers what
// came. A redirect isn't followed: the token goes only where it was given for.
func (c Client) Do(ctx context.Context, method, path, contentType string, body io.Reader) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.URL, "/")+"/api/v1/accounts/"+url.PathEscape(c.Account)+path, body)
	if err != nil {
		return 0, nil, err
	}
	// With dashes: many proxies drop a header with _, as the docs write it.
	req.Header.Set("Api-Access-Token", c.Token)
	req.Header.Set("User-Agent", "Nexus")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	client := http.Client{Timeout: 2 * time.Minute}
	if c.HTTP != nil {
		client = *c.HTTP
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("Chatwoot can't be reached: %w", err)
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	return resp.StatusCode, answer, err
}

// call sends JSON and reads a 2xx answer into out.
func (c Client) call(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	contentType := ""
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body, contentType = bytes.NewReader(b), "application/json"
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	status, answer, err := c.Do(ctx, method, path, contentType, body)
	return read(status, answer, err, out)
}

func read(status int, answer []byte, err error, out any) error {
	if err != nil {
		return err
	}
	if status/100 != 2 {
		return refusal(status, answer)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(answer, out); err != nil {
		return errors.New("what answered isn't Chatwoot's API: check the address")
	}
	return nil
}

func refusal(status int, answer []byte) error {
	var said struct {
		Error   string   `json:"error"`
		Message string   `json:"message"`
		Errors  []string `json:"errors"`
	}
	_ = json.Unmarshal(answer, &said) // what isn't JSON has only its status
	text := cmp.Or(said.Error, said.Message, strings.Join(said.Errors, "; "))
	if len(text) > 300 {
		text = strings.ToValidUTF8(text[:300], "") + "…"
	}
	return &Refused{status, text}
}

// Inbox is an inbox of the account.
type Inbox struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Channel string `json:"channel_type"` // like Channel::WebWidget
}

// Inboxes are the account's.
func (c Client) Inboxes(ctx context.Context) ([]Inbox, error) {
	var out struct {
		Payload []Inbox `json:"payload"`
	}
	err := c.call(ctx, http.MethodGet, "/inboxes", nil, &out)
	return out.Payload, err
}

// Bot is an agent bot of the account. Its token and secret come only to an
// administrator.
type Bot struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	URL    string `json:"outgoing_url"`
	Token  string `json:"access_token"`
	Secret string `json:"secret"`
}

// Check says whether the token is of an administrator of the account, by
// what only one is told: listing the bots is for anyone, and so is the
// profile's role.
func (c Client) Check(ctx context.Context) error {
	if _, err := strconv.ParseUint(c.Account, 10, 64); err != nil {
		return Mistake("the account is a number: the one after /accounts/ in Chatwoot's address")
	}
	var me struct {
		Accounts []struct {
			ID   int64  `json:"id"`
			Role string `json:"role"`
		} `json:"accounts"`
	}
	// The profile isn't under an account.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.URL, "/")+"/api/v1/profile", nil)
	if err != nil {
		return Mistake("the url isn't right")
	}
	// With dashes: many proxies drop a header with _, as the docs write it.
	req.Header.Set("Api-Access-Token", c.Token)
	req.Header.Set("User-Agent", "Nexus")
	client := http.Client{Timeout: 30 * time.Second}
	if c.HTTP != nil {
		client = *c.HTTP
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("Chatwoot can't be reached: %w", err)
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err := read(resp.StatusCode, answer, err, &me); err != nil {
		return err
	}
	for _, a := range me.Accounts {
		if strconv.FormatInt(a.ID, 10) != c.Account {
			continue
		}
		if a.Role != "administrator" {
			return Mistake("the token is of someone who isn't an administrator of the account: only one can make the robot")
		}
		return nil
	}
	return Mistake("the token's owner isn't in the account " + c.Account)
}

// BotOf is the bot of an inbox, nil if it has none.
func (c Client) BotOf(ctx context.Context, inbox int64) (*Bot, error) {
	var out struct {
		Bot *Bot `json:"agent_bot"`
	}
	err := c.call(ctx, http.MethodGet, fmt.Sprintf("/inboxes/%d/agent_bot", inbox), nil, &out)
	if out.Bot != nil && out.Bot.ID == 0 {
		out.Bot = nil
	}
	return out.Bot, err
}

// CreateBot makes a bot that tells the address what happens.
func (c Client) CreateBot(ctx context.Context, name, hook string) (Bot, error) {
	var b Bot
	err := c.call(ctx, http.MethodPost, "/agent_bots", map[string]any{
		"name": name, "description": "Nexus", "outgoing_url": hook, "bot_type": "webhook",
	}, &b)
	if err == nil && (b.ID == 0 || b.Token == "" || b.Secret == "") {
		err = Mistake("Chatwoot didn't give the robot's token and secret: it needs version 4.18 or newer")
		if b.ID != 0 {
			_ = c.DeleteBot(ctx, b.ID) // what can't be used isn't left behind
		}
	}
	return b, err
}

// UpdateBot changes a bot's name and address.
func (c Client) UpdateBot(ctx context.Context, id int64, name, hook string) error {
	return c.call(ctx, http.MethodPatch, fmt.Sprintf("/agent_bots/%d", id), map[string]any{"name": name, "outgoing_url": hook}, nil)
}

func (c Client) DeleteBot(ctx context.Context, id int64) error {
	return c.call(ctx, http.MethodDelete, fmt.Sprintf("/agent_bots/%d", id), nil, nil)
}

// SetBot puts a bot in an inbox, or with 0 leaves it with none.
func (c Client) SetBot(ctx context.Context, inbox, bot int64) error {
	var who any
	if bot != 0 {
		who = bot
	}
	return c.call(ctx, http.MethodPost, fmt.Sprintf("/inboxes/%d/set_agent_bot", inbox), map[string]any{"agent_bot": who}, nil)
}

// Conversation is what is asked of one before writing in it.
type Conversation struct {
	ID       int64  `json:"id"`
	InboxID  int64  `json:"inbox_id"`
	Status   string `json:"status"`
	CanReply *bool  `json:"can_reply"`
	Meta     struct {
		AssigneeType string `json:"assignee_type"`
	} `json:"meta"`
}

// Robots tells whether the conversation is with the robot: pending, and not
// given to a person.
func (c Conversation) Robots() bool { return c.Status == Pending && c.Meta.AssigneeType != "User" }

func (c Client) Conversation(ctx context.Context, id int64) (Conversation, error) {
	var out Conversation
	err := c.call(ctx, http.MethodGet, fmt.Sprintf("/conversations/%d", id), nil, &out)
	return out, err
}

// Said is a message of a conversation, as an agent reads it.
type Said struct {
	ID          int64        `json:"id"`
	At          time.Time    `json:"at"`
	By          string       `json:"by"` // customer, robot or team
	Name        string       `json:"name,omitempty"`
	Text        string       `json:"text,omitempty"`
	Note        bool         `json:"note,omitempty"` // only the team sees it
	Attachments []Attachment `json:"attachments,omitempty"`
}

// Messages are the last 20 of a conversation, the oldest first, or with
// before, a message's id, the 20 before it. Only a person's token may.
func (c Client) Messages(ctx context.Context, conversation, before int64) ([]Said, error) {
	where := fmt.Sprintf("/conversations/%d/messages", conversation)
	if before != 0 {
		where += fmt.Sprintf("?before=%d", before)
	}
	var in struct {
		Payload []struct {
			ID          int64  `json:"id"`
			Content     string `json:"content"`
			Kind        int    `json:"message_type"` // 0 incoming, 1 outgoing, 2 activity, 3 template
			Private     bool   `json:"private"`
			CreatedAt   int64  `json:"created_at"`
			Sender      person `json:"sender"`
			Attachments []file `json:"attachments"`
		} `json:"payload"`
	}
	if err := c.call(ctx, http.MethodGet, where, nil, &in); err != nil {
		return nil, err
	}
	out := []Said{}
	for _, m := range in.Payload {
		if m.Kind == 2 {
			continue // what was done with it, as an assignment
		}
		s := Said{ID: m.ID, At: time.Unix(m.CreatedAt, 0), By: "robot", Name: m.Sender.Name, Text: m.Content, Note: m.Private, Attachments: attachmentsOf(m.Attachments)}
		switch {
		case m.Kind == 0:
			s.By = "customer"
		case m.Sender.Type == "user":
			s.By = "team"
		}
		out = append(out, s)
	}
	return out, nil
}

// Say writes in a conversation: to the customer, or, private, a note only
// the team sees. It answers the message's id.
func (c Client) Say(ctx context.Context, conversation int64, text string, private bool) (int64, error) {
	var out struct {
		ID int64 `json:"id"`
	}
	err := c.call(ctx, http.MethodPost, fmt.Sprintf("/conversations/%d/messages", conversation),
		map[string]any{"content": text, "private": private, "message_type": "outgoing"}, &out)
	return out.ID, err
}

// Attach sends a file to the customer, with a text or none.
func (c Client) Attach(ctx context.Context, conversation int64, text, name, mediaType string, content []byte) (int64, error) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	form.WriteField("message_type", "outgoing")
	form.WriteField("private", "false")
	if text != "" {
		form.WriteField("content", text)
	}
	head := textproto.MIMEHeader{}
	head.Set("Content-Disposition", fmt.Sprintf(`form-data; name="attachments[]"; filename=%q`, name))
	head.Set("Content-Type", mediaType)
	part, err := form.CreatePart(head)
	if err != nil {
		return 0, err
	}
	part.Write(content)
	form.Close()
	var out struct {
		ID int64 `json:"id"`
	}
	status, answer, err := c.Do(ctx, http.MethodPost, fmt.Sprintf("/conversations/%d/messages", conversation), form.FormDataContentType(), &body)
	return out.ID, read(status, answer, err, &out)
}

// SetStatus makes a conversation the team's (open), the robot's (pending) or
// done (resolved).
func (c Client) SetStatus(ctx context.Context, conversation int64, status string) error {
	return c.call(ctx, http.MethodPost, fmt.Sprintf("/conversations/%d/toggle_status", conversation), map[string]any{"status": status}, nil)
}
