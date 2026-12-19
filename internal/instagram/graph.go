// Package instagram links Instagram professional accounts to Nexus, through
// Meta's Instagram API with Instagram Login: what happens to an account
// (a direct message, a comment) becomes an event instagram.<slug>.<kind>,
// and an event instagram.<slug>.enviar is sent by the account (a direct
// message, a private reply to a comment, or a public reply under it).
//
// It is WhatsApp's sibling (package whatsapp): an integration of the kind
// instagram is a Meta app, and its accounts are those that logged in to it.
// Meta's webhooks come to /hooks/instagram/<integration>, signed with the
// app's secret (Webhook); the Runner sends and keeps the tokens fresh.
// Meta's documentation was read on 2026-12-19:
// developers.facebook.com/documentation/instagram-platform.
package instagram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// GraphURL is Meta's Graph API for Instagram Login, what an integration has
// as its URL unless a test gives another; Version is the version of it used.
const (
	GraphURL = "https://graph.instagram.com"
	Version  = "v27.0"
)

// Graph calls the Graph API with an account's token.
type Graph struct {
	URL    string // GraphURL, or a fake's
	Client *http.Client
}

// Mistake is why something can't be done as asked: trying again won't fix it,
// like a refused token or a comment that is gone.
type Mistake string

func (m Mistake) Error() string { return string(m) }

// GraphError is what the Graph API said when it refused.
type GraphError struct {
	Status  int
	Message string
	Code    int
}

func (e *GraphError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("Instagram answered %d", e.Status)
	}
	return fmt.Sprintf("Instagram answered %d: %s", e.Status, e.Message)
}

// Final tells whether trying again can't help: a request Meta refused as
// it is (4xx), except when it asks to wait (429, or its rate limits).
func (e *GraphError) Final() bool {
	switch {
	case e.Status == http.StatusTooManyRequests, e.Code == 4, e.Code == 17, e.Code == 32, e.Code == 613:
		return false
	}
	return e.Status/100 == 4
}

// do makes a request and reads its JSON answer into out. query carries the
// token when it isn't sent as a header.
func (g Graph) do(ctx context.Context, method, path, token string, query url.Values, body any, out any) error {
	base := strings.TrimRight(g.URL, "/")
	if base == "" {
		base = GraphURL
	}
	u := base + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, u, reader)
	if err != nil {
		return err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := g.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		// The URL has no token: it goes in the header, or the error is cut.
		return fmt.Errorf("Instagram can't be reached: %s", strings.SplitN(err.Error(), "?", 2)[0])
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("reading Instagram's answer: %w", err)
	}
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error struct {
				Message string `json:"message"`
				Code    int    `json:"code"`
			} `json:"error"`
		}
		json.Unmarshal(raw, &e)
		return &GraphError{Status: resp.StatusCode, Message: e.Error.Message, Code: e.Error.Code}
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("Instagram answered something else: %.200s", raw)
		}
	}
	return nil
}

// Account is who a token is of.
type Account struct {
	ID       string // the professional account, as webhooks name it
	Username string
}

// Me is the account a token is of.
func (g Graph) Me(ctx context.Context, token string) (Account, error) {
	var me struct {
		ID       string `json:"id"`
		UserID   string `json:"user_id"`
		Username string `json:"username"`
	}
	err := g.do(ctx, http.MethodGet, "/"+Version+"/me", token, url.Values{"fields": {"user_id,username"}}, nil, &me)
	if err != nil {
		return Account{}, err
	}
	// user_id is the professional account's id, which webhooks use; id is
	// the app's own for the user.
	id := me.UserID
	if id == "" {
		id = me.ID
	}
	if id == "" {
		return Account{}, errors.New("Instagram didn't say whose the token is")
	}
	return Account{ID: id, Username: me.Username}, nil
}

// Fields are what an account's webhooks send to the app.
var Fields = []string{"messages", "comments"}

// Subscribe makes Meta send the account's messages and comments to the app's
// webhook.
func (g Graph) Subscribe(ctx context.Context, token string) error {
	var r struct {
		Success bool `json:"success"`
	}
	q := url.Values{"subscribed_fields": {strings.Join(Fields, ",")}}
	if err := g.do(ctx, http.MethodPost, "/"+Version+"/me/subscribed_apps", token, q, nil, &r); err != nil {
		return err
	}
	if !r.Success {
		return errors.New("Instagram didn't subscribe the app to the account")
	}
	return nil
}

// Message sends a direct message: to a person by their id (IGSID), or, as a
// private reply, to who wrote a comment.
func (g Graph) Message(ctx context.Context, token, account string, to Recipient, text string) (string, error) {
	var r struct {
		MessageID string `json:"message_id"`
	}
	body := map[string]any{"recipient": to, "message": map[string]string{"text": text}}
	err := g.do(ctx, http.MethodPost, "/"+Version+"/"+url.PathEscape(account)+"/messages", token, nil, body, &r)
	return r.MessageID, err
}

// Recipient is whom a direct message goes to: a person, or who wrote a comment.
type Recipient struct {
	ID        string `json:"id,omitempty"`
	CommentID string `json:"comment_id,omitempty"`
}

// Reply answers a comment in public, under it.
func (g Graph) Reply(ctx context.Context, token, comment, text string) (string, error) {
	var r struct {
		ID string `json:"id"`
	}
	err := g.do(ctx, http.MethodPost, "/"+Version+"/"+url.PathEscape(comment)+"/replies", token, nil, map[string]string{"message": text}, &r)
	return r.ID, err
}

// Refresh makes a long-lived token last 60 days more, from now: it answers
// the new token and how long it lasts. Meta refreshes a token at least a
// day old and not yet expired.
func (g Graph) Refresh(ctx context.Context, token string) (string, time.Duration, error) {
	var r struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	q := url.Values{"grant_type": {"ig_refresh_token"}, "access_token": {token}}
	if err := g.do(ctx, http.MethodGet, "/refresh_access_token", "", q, nil, &r); err != nil {
		return "", 0, err
	}
	if r.AccessToken == "" {
		return "", 0, errors.New("Instagram refreshed no token")
	}
	return r.AccessToken, time.Duration(r.ExpiresIn) * time.Second, nil
}
