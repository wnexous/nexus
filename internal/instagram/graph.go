// Package instagram links Instagram professional accounts to Nexus, through
// Meta's Instagram API: what Meta's webhooks send of an account (a direct
// message, a comment, a reaction, ...) becomes an event
// instagram.<slug>.<field>, and an event
// instagram.<slug>.enviar is sent by the account (a direct message, a
// private reply to a comment, or a public reply under it).
//
// It is WhatsApp's sibling (package whatsapp): an integration of the kind
// instagram is a Meta app, and its accounts are those that logged in to it,
// in one of two ways (Logins). Meta's webhooks come to
// /hooks/instagram/<integration>, signed with the app's secret (Webhook);
// the Runner sends, and keeps the tokens that expire fresh. Meta's
// documentation was read on 2026-12-19:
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

// The ways a Meta app's accounts log in, as its app dashboard calls them:
//   - Instagram: the API setup with Instagram Login. Each account gives its
//     own token, on graph.instagram.com, which lasts 60 days unless refreshed.
//   - Unified: the API setup with Unified Login, the only one new Meta apps
//     have. The token is a system user's (Facebook Login for Business), on
//     graph.facebook.com: it is of the accounts assigned to the system user,
//     and doesn't expire.
//
// Both send, reply and get webhooks alike, by the account's id.
const (
	Instagram = "instagram"
	Unified   = "unified"
)

var Logins = []string{Unified, Instagram}

// The Graph API of each login, what an integration has as its URL unless a
// test gives another; Version is the version of it used.
const (
	GraphURL    = "https://graph.instagram.com"
	FacebookURL = "https://graph.facebook.com"
	Version     = "v27.0"
)

// URLOf is the Graph API of a login.
func URLOf(login string) string {
	if login == Unified {
		return FacebookURL
	}
	return GraphURL
}

// Graph calls the Graph API with an account's token.
type Graph struct {
	URL    string // URLOf(Login), or a fake's
	Login  string // Instagram or Unified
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
		base = URLOf(g.Login)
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

// Account is the account a token is of: with Instagram Login, the one that
// logged in; with Unified Login, the one of the system user's accounts that
// want names (its id or username), or its only one.
func (g Graph) Account(ctx context.Context, token, want string) (Account, error) {
	var accounts []Account
	if g.Login == Unified {
		var err error
		if accounts, err = g.Assigned(ctx, token); err != nil {
			return Account{}, err
		}
	} else {
		me, err := g.Me(ctx, token)
		if err != nil {
			return Account{}, err
		}
		accounts = []Account{me}
	}
	return pick(accounts, want)
}

// pick is the account want names, by its id or its username, or the only one.
func pick(accounts []Account, want string) (Account, error) {
	want = strings.TrimPrefix(strings.TrimSpace(want), "@")
	var names []string
	for _, a := range accounts {
		if want != "" && (a.ID == want || strings.EqualFold(a.Username, want)) {
			return a, nil
		}
		names = append(names, "@"+a.Username+" ("+a.ID+")")
	}
	switch {
	case len(accounts) == 0:
		return Account{}, Mistake("the token is of no Instagram account: on Meta's app dashboard, give the system user the account, and make the token again")
	case want != "":
		return Account{}, Mistake(fmt.Sprintf("the token isn't of the account %s, but of %s", want, strings.Join(names, ", ")))
	case len(accounts) > 1:
		return Account{}, Mistake("the token is of several accounts, " + strings.Join(names, ", ") + ": say which")
	}
	return accounts[0], nil
}

// Assigned are the accounts a system user's token is of, with Unified Login:
// those assigned to it. /me there is the system user.
func (g Graph) Assigned(ctx context.Context, token string) ([]Account, error) {
	var r struct {
		Data []struct {
			ID       string `json:"id"`
			Username string `json:"username"`
		} `json:"data"`
	}
	q := url.Values{"fields": {"id,username"}, "limit": {"100"}}
	if err := g.do(ctx, http.MethodGet, "/"+Version+"/me/assigned_instagram_accounts", token, q, nil, &r); err != nil {
		return nil, err
	}
	var out []Account
	for _, a := range r.Data {
		if a.ID != "" {
			out = append(out, Account{ID: a.ID, Username: a.Username})
		}
	}
	return out, nil
}

// Me is the account a token of Instagram Login is of.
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

// SubscribeEach subscribes the account to the fields it can be of these: it
// asks for them all, and if Meta refuses (a field the token has no
// permission for makes it refuse them all), for each alone, to tell which it
// refuses, and then for the rest. refused says why, by field; err is when
// Meta takes none.
func (g Graph) SubscribeEach(ctx context.Context, token, account string, fields []string) (refused map[string]string, err error) {
	err = g.Subscribe(ctx, token, account, fields)
	var e *GraphError
	var not NotSubscribed
	if err == nil || len(fields) < 2 || !errors.As(err, &not) && (!errors.As(err, &e) || !e.Final() || e.Code == 190) {
		return nil, err // all of them, or what one field can't explain: the token, Meta's limits, the network
	}
	refused = map[string]string{}
	var taken []string
	for _, f := range fields {
		if err := g.Subscribe(ctx, token, account, []string{f}); err != nil {
			refused[f] = err.Error()
		} else {
			taken = append(taken, f)
		}
	}
	if len(taken) == 0 {
		return nil, err
	}
	return refused, g.Subscribe(ctx, token, account, taken)
}

// Subscribe has Meta send the account's webhooks of these fields to the
// app's, those the app also subscribed to on its dashboard: with Instagram
// Login, the token's account is /me; with Unified Login, /me is the system
// user, and the account is named. A field the token has no permission for
// makes Meta refuse them all.
func (g Graph) Subscribe(ctx context.Context, token, account string, fields []string) error {
	var r struct {
		Success bool `json:"success"`
	}
	who := "me"
	if g.Login == Unified {
		who = url.PathEscape(account)
	}
	q := url.Values{"subscribed_fields": {strings.Join(fields, ",")}}
	var raw json.RawMessage
	if err := g.do(ctx, http.MethodPost, "/"+Version+"/"+who+"/subscribed_apps", token, q, nil, &raw); err != nil {
		return err
	}
	if json.Unmarshal(raw, &r) != nil || !r.Success {
		return NotSubscribed(fmt.Sprintf("%.300s", raw))
	}
	return nil
}

// NotSubscribed is what Meta answered when it said yes to a subscription
// without saying it subscribed.
type NotSubscribed string

func (n NotSubscribed) Error() string {
	return "Instagram didn't subscribe the app to the account: it answered " + string(n)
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

// Refresh makes a long-lived token of Instagram Login last 60 days more, from
// now: it answers the new token and how long it lasts. Meta refreshes a token
// at least a day old and not yet expired. A system user's doesn't expire.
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
