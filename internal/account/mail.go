package account

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nexus/internal/db"
)

// Runner looks for new emails in the accounts that gave their mail, and
// makes an event of each: account.<slug>.email, from account:<slug>.
type Runner struct {
	Pool   *pgxpool.Pool
	Keeper *Keeper
}

// Every is how often the mailboxes are looked at.
const Every = time.Minute

// The most an email's text has in its event, in characters; the rest is
// read by calling the service.
const maxText = 4000

// Run looks until ctx is done.
func (r *Runner) Run(ctx context.Context) error {
	q := db.New(r.Pool)
	for {
		r.CheckAll(ctx, q)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(Every):
		}
	}
}

// CheckAll looks at each account once.
func (r *Runner) CheckAll(ctx context.Context, q *db.Queries) {
	list, err := q.AccountsToWatch(ctx)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("accounts: %v", err)
		}
		return
	}
	for _, row := range list {
		if err := r.check(ctx, q, row); err != nil && ctx.Err() == nil {
			log.Printf("account %s: %v", row.Slug, err)
			q.AccountProblem(ctx, db.AccountProblemParams{Slug: row.Slug, LastError: "mail: " + err.Error()})
		}
	}
}

func (r *Runner) check(ctx context.Context, q *db.Queries, row db.AccountsToWatchRow) error {
	a := db.Account{
		Slug: row.Slug, Integration: row.Integration, RefreshToken: row.RefreshToken,
		AccessToken: row.AccessToken, AccessExpiresAt: row.AccessExpiresAt,
	}
	app := App{Kind: row.Kind, URL: row.Url, ClientID: row.AppID, Secret: row.ApiKey}
	access, err := r.Keeper.Access(ctx, q, a, app)
	if err != nil {
		return nil // the token's problem is kept already, as token: ...
	}
	c := r.Keeper.Client
	var mails []Mail
	cursor := row.MailCursor
	if row.Kind == Microsoft {
		mails, cursor, err = c.outlookSince(ctx, access, cursor)
	} else {
		mails, cursor, err = c.gmailSince(ctx, access, cursor)
	}
	if err != nil {
		return err
	}
	for _, m := range mails {
		if err := create(ctx, q, row.Slug, m); err != nil {
			return err
		}
	}
	return q.AccountMailChecked(ctx, db.AccountMailCheckedParams{Slug: row.Slug, MailCursor: cursor})
}

// Mail is an email, as its event has it.
type Mail struct {
	ID        string   `json:"id"`
	Thread    string   `json:"thread,omitempty"`
	From      string   `json:"from"`
	To        []string `json:"to,omitempty"`
	Subject   string   `json:"subject"`
	Date      string   `json:"date"`
	Text      string   `json:"text"`
	Truncated bool     `json:"truncated,omitempty"`
}

// create makes the event of an email, once.
func create(ctx context.Context, q *db.Queries, slug string, m Mail) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	dedupe := "account:" + slug + ":" + m.ID
	_, err = q.CreateEvent(ctx, db.CreateEventParams{
		EventType: "account." + slug + ".email", Context: string(b), Source: "account:" + slug, Dedupe: &dedupe,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // it was there already
	}
	if err == nil {
		q.AccountHeard(ctx, slug)
	}
	return err
}

// cut keeps a text up to maxText characters.
func cut(s string) (string, bool) {
	s = strings.TrimSpace(strings.ToValidUTF8(s, ""))
	if utf8.RuneCountInString(s) <= maxText {
		return s, false
	}
	return string([]rune(s)[:maxText]), true
}

var (
	tags   = regexp.MustCompile(`(?is)<(script|style|head)[^>]*>.*?</(script|style|head)>|<[^>]+>`)
	breaks = regexp.MustCompile(`(?i)<br\s*/?>|</p>|</div>|</tr>|</li>|</h\d>`)
	blank  = regexp.MustCompile(`[ \t\r\f\v]+`)
	lines  = regexp.MustCompile(`\n\s*\n+`)
)

// plain is the text of an HTML body, as a person reads it.
func plain(h string) string {
	h = breaks.ReplaceAllString(h, "\n")
	h = tags.ReplaceAllString(h, "")
	h = html.UnescapeString(h)
	h = blank.ReplaceAllString(h, " ")
	return lines.ReplaceAllString(h, "\n\n")
}

// gmailSince are the emails that came to the inbox after the cursor, a
// history id of the mailbox, and the cursor after them. Without a cursor,
// or with one too old for Gmail to keep, they start from now.
func (c Client) gmailSince(ctx context.Context, access, cursor string) ([]Mail, string, error) {
	const api = "https://gmail.googleapis.com/gmail/v1/users/me/"
	start := func() ([]Mail, string, error) {
		var p struct {
			HistoryID string `json:"historyId"`
		}
		err := c.JSON(ctx, access, "GET", api+"profile", nil, &p)
		return nil, p.HistoryID, err
	}
	if cursor == "" {
		return start()
	}
	var ids []string
	page := ""
	next := cursor
	for range 5 {
		v := url.Values{"startHistoryId": {cursor}, "historyTypes": {"messageAdded"}, "labelId": {"INBOX"}, "maxResults": {"100"}}
		if page != "" {
			v.Set("pageToken", page)
		}
		var h struct {
			History []struct {
				MessagesAdded []struct {
					Message struct {
						ID       string   `json:"id"`
						LabelIDs []string `json:"labelIds"`
					} `json:"message"`
				} `json:"messagesAdded"`
			} `json:"history"`
			HistoryID     string `json:"historyId"`
			NextPageToken string `json:"nextPageToken"`
		}
		err := c.JSON(ctx, access, "GET", api+"history?"+v.Encode(), nil, &h)
		var refused *APIError
		if errors.As(err, &refused) && refused.Status == http.StatusNotFound {
			return start() // Gmail no longer has that history
		} else if err != nil {
			return nil, cursor, err
		}
		for _, rec := range h.History {
			for _, m := range rec.MessagesAdded {
				if slices.Contains(m.Message.LabelIDs, "INBOX") && !slices.Contains(ids, m.Message.ID) {
					ids = append(ids, m.Message.ID)
				}
			}
		}
		if h.HistoryID != "" {
			next = h.HistoryID
		}
		if page = h.NextPageToken; page == "" {
			break
		}
	}
	if len(ids) > 50 {
		ids = ids[len(ids)-50:] // a flood: the newest
	}
	var mails []Mail
	for _, id := range ids {
		m, err := c.gmailMessage(ctx, access, id)
		var refused *APIError
		if errors.As(err, &refused) && refused.Status == http.StatusNotFound {
			continue // deleted since
		} else if err != nil {
			return nil, cursor, err
		}
		mails = append(mails, m)
	}
	return mails, next, nil
}

type gmailPart struct {
	MimeType string `json:"mimeType"`
	Filename string `json:"filename"`
	Headers  []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"headers"`
	Body struct {
		Data string `json:"data"`
	} `json:"body"`
	Parts []gmailPart `json:"parts"`
}

// find is the first part of that type, not an attachment.
func (p gmailPart) find(mime string) string {
	if p.MimeType == mime && p.Filename == "" && p.Body.Data != "" {
		b, err := base64.URLEncoding.DecodeString(p.Body.Data)
		if err != nil {
			b, _ = base64.RawURLEncoding.DecodeString(p.Body.Data)
		}
		return string(b)
	}
	for _, part := range p.Parts {
		if s := part.find(mime); s != "" {
			return s
		}
	}
	return ""
}

func (c Client) gmailMessage(ctx context.Context, access, id string) (Mail, error) {
	var m struct {
		ID       string    `json:"id"`
		ThreadID string    `json:"threadId"`
		Snippet  string    `json:"snippet"`
		Payload  gmailPart `json:"payload"`
	}
	if err := c.JSON(ctx, access, "GET", "https://gmail.googleapis.com/gmail/v1/users/me/messages/"+url.PathEscape(id)+"?format=full", nil, &m); err != nil {
		return Mail{}, err
	}
	out := Mail{ID: m.ID, Thread: m.ThreadID}
	for _, h := range m.Payload.Headers {
		switch strings.ToLower(h.Name) {
		case "from":
			out.From = h.Value
		case "to":
			for _, to := range strings.Split(h.Value, ",") {
				if to = strings.TrimSpace(to); to != "" {
					out.To = append(out.To, to)
				}
			}
		case "subject":
			out.Subject = h.Value
		case "date":
			out.Date = h.Value
		}
	}
	text := m.Payload.find("text/plain")
	if strings.TrimSpace(text) == "" {
		text = plain(m.Payload.find("text/html"))
	}
	if strings.TrimSpace(text) == "" {
		text = html.UnescapeString(m.Snippet)
	}
	out.Text, out.Truncated = cut(text)
	return out, nil
}

// outlookSince are the emails that came to the inbox at or after the
// cursor, the time the last one came, and the cursor after them. Without a
// cursor they start from now. The one at the cursor comes again, and its
// event, once made, isn't made again.
func (c Client) outlookSince(ctx context.Context, access, cursor string) ([]Mail, string, error) {
	if cursor == "" {
		return nil, time.Now().UTC().Format(time.RFC3339), nil
	}
	v := url.Values{
		"$filter":  {"receivedDateTime ge " + cursor},
		"$orderby": {"receivedDateTime asc"},
		"$top":     {"25"},
		"$select":  {"id,conversationId,subject,from,toRecipients,receivedDateTime,body"},
	}
	var list struct {
		Value []struct {
			ID           string `json:"id"`
			Conversation string `json:"conversationId"`
			Subject      string `json:"subject"`
			From         struct {
				EmailAddress struct {
					Name    string `json:"name"`
					Address string `json:"address"`
				} `json:"emailAddress"`
			} `json:"from"`
			To []struct {
				EmailAddress struct {
					Name    string `json:"name"`
					Address string `json:"address"`
				} `json:"emailAddress"`
			} `json:"toRecipients"`
			Received string `json:"receivedDateTime"`
			Body     struct {
				ContentType string `json:"contentType"`
				Content     string `json:"content"`
			} `json:"body"`
		} `json:"value"`
	}
	header := http.Header{"Prefer": {`outlook.body-content-type="text"`}}
	err := c.JSON(ctx, access, "GET", "https://graph.microsoft.com/v1.0/me/mailFolders/inbox/messages?"+v.Encode(), header, &list)
	if err != nil {
		return nil, cursor, err
	}
	var mails []Mail
	for _, m := range list.Value {
		named := func(name, address string) string {
			if name == "" || name == address {
				return address
			}
			return name + " <" + address + ">"
		}
		out := Mail{ID: m.ID, Thread: m.Conversation, Subject: m.Subject, Date: m.Received,
			From: named(m.From.EmailAddress.Name, m.From.EmailAddress.Address)}
		for _, to := range m.To {
			out.To = append(out.To, named(to.EmailAddress.Name, to.EmailAddress.Address))
		}
		text := m.Body.Content
		if strings.EqualFold(m.Body.ContentType, "html") {
			text = plain(text)
		}
		out.Text, out.Truncated = cut(text)
		mails = append(mails, out)
		if m.Received > cursor {
			cursor = m.Received
		}
	}
	return mails, cursor, nil
}
