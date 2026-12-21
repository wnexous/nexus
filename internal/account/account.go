// Package account joins Nexus to Google and Microsoft accounts: a person
// logs in to an OAuth app (an integration of the kind google or microsoft)
// choosing the services to give, Nexus keeps the tokens, calls the
// services' APIs for agents, and makes an event of each new email.
package account

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"nexus/internal/db"
)

// The kinds of OAuth app.
const (
	Google    = "google"
	Microsoft = "microsoft"
)

var Kinds = []string{Google, Microsoft}

// URLOf is where the people of a kind of app log in: Microsoft's has the
// tenant at its end, common for work and personal accounts alike.
func URLOf(kind string) string {
	if kind == Microsoft {
		return "https://login.microsoftonline.com/common"
	}
	return "https://accounts.google.com"
}

// Services are what an account may give, as Nexus names them. Each is one
// scope of each kind of app: the _send and _write ones go beyond reading.
var Services = []string{"mail", "mail_send", "files", "files_write", "calendar", "calendar_write", "contacts"}

var scopes = map[string]map[string]string{
	Google: {
		"mail":           "https://www.googleapis.com/auth/gmail.readonly",
		"mail_send":      "https://www.googleapis.com/auth/gmail.send",
		"files":          "https://www.googleapis.com/auth/drive.readonly",
		"files_write":    "https://www.googleapis.com/auth/drive",
		"calendar":       "https://www.googleapis.com/auth/calendar.readonly",
		"calendar_write": "https://www.googleapis.com/auth/calendar.events",
		"contacts":       "https://www.googleapis.com/auth/contacts.readonly",
	},
	Microsoft: {
		"mail":           "Mail.Read",
		"mail_send":      "Mail.Send",
		"files":          "Files.Read",
		"files_write":    "Files.ReadWrite",
		"calendar":       "Calendars.Read",
		"calendar_write": "Calendars.ReadWrite",
		"contacts":       "Contacts.Read",
	},
}

// base are the scopes every login asks for: who the account is, and, of
// Microsoft, a refresh token (Google gives it for access_type=offline).
var base = map[string][]string{
	Google:    {"openid", "email", "profile"},
	Microsoft: {"offline_access", "openid", "email", "profile", "User.Read"},
}

// Mistake is what is wrong with what was asked, said as it is.
type Mistake string

func (m Mistake) Error() string { return string(m) }

// CheckServices refuses a service that isn't one.
func CheckServices(services []string) error {
	if len(services) == 0 {
		return Mistake("choose at least one service: " + strings.Join(Services, ", "))
	}
	for _, s := range services {
		if !slices.Contains(Services, s) {
			return Mistake(fmt.Sprintf("unknown service %q: they are %s", s, strings.Join(Services, ", ")))
		}
	}
	return nil
}

// Scope is what a login asks for, for those services.
func Scope(kind string, services []string) string {
	asked := slices.Clone(base[kind])
	for _, s := range services {
		if sc, ok := scopes[kind][s]; ok && !slices.Contains(asked, sc) {
			asked = append(asked, sc)
		}
	}
	return strings.Join(asked, " ")
}

// normal names a scope as both kinds compare them: Microsoft may give its
// scopes with Graph's address in front, and in any case.
func normal(scope string) string {
	return strings.ToLower(strings.TrimPrefix(scope, "https://graph.microsoft.com/"))
}

// Granted are the services the scopes a login gave cover: a person may
// untick some on the consent screen.
func Granted(kind, scope string) []string {
	given := map[string]bool{}
	for _, s := range strings.Fields(scope) {
		given[normal(s)] = true
	}
	out := []string{}
	for _, s := range Services {
		if sc, ok := scopes[kind][s]; ok && given[normal(sc)] {
			out = append(out, s)
		}
	}
	return out
}

// App is an OAuth app, as an integration keeps it.
type App struct {
	Kind     string
	URL      string // where its people log in
	ClientID string
	Secret   string
}

// AppOf is the app of an integration.
func AppOf(i db.Integration) App {
	return App{Kind: i.Kind, URL: i.Url, ClientID: i.AppID, Secret: i.ApiKey}
}

func (a App) tokenURL() string {
	if a.Kind == Microsoft {
		return a.URL + "/oauth2/v2.0/token"
	}
	return "https://oauth2.googleapis.com/token"
}

// LoginURL is where a person logs in to the app giving those services, and
// comes back to redirect with a code and the state.
func (a App) LoginURL(redirect, state string, services []string) string {
	v := url.Values{
		"client_id":     {a.ClientID},
		"redirect_uri":  {redirect},
		"response_type": {"code"},
		"scope":         {Scope(a.Kind, services)},
		"state":         {state},
	}
	if a.Kind == Microsoft {
		v.Set("response_mode", "query")
		v.Set("prompt", "select_account")
		return a.URL + "/oauth2/v2.0/authorize?" + v.Encode()
	}
	// offline and consent: a refresh token every time, even to an account
	// that logged in before.
	v.Set("access_type", "offline")
	v.Set("prompt", "consent")
	return a.URL + "/o/oauth2/v2/auth?" + v.Encode()
}

// Token is what the app gives for a code or a refresh token.
type Token struct {
	Access  string
	Refresh string // may be empty on a refresh: the old one goes on
	Expires time.Time
	Scope   string
}

// OAuthError is the app refusing, as OAuth says it.
type OAuthError struct {
	Code        string `json:"error"`
	Description string `json:"error_description"`
}

func (e *OAuthError) Error() string {
	if e.Code == "invalid_grant" {
		return "the account's login is no longer valid (revoked, or its password changed): connect it again"
	}
	return strings.TrimSpace(e.Code + ": " + e.Description)
}

// Client calls the apps and the services.
type Client struct {
	HTTP *http.Client // http.DefaultClient's way if nil
}

func (c Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 60 * time.Second}
}

func (c Client) token(ctx context.Context, a App, form url.Values) (Token, error) {
	form.Set("client_id", a.ClientID)
	form.Set("client_secret", a.Secret)
	req, err := http.NewRequestWithContext(ctx, "POST", a.tokenURL(), strings.NewReader(form.Encode()))
	if err != nil {
		return Token{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := c.http().Do(req)
	if err != nil {
		return Token{}, err
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	var out struct {
		OAuthError
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
		Scope        string `json:"scope"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return Token{}, fmt.Errorf("the app answered %s: %s", res.Status, short(body))
	}
	if out.Code != "" {
		return Token{}, &out.OAuthError
	}
	if out.AccessToken == "" {
		return Token{}, fmt.Errorf("the app answered %s with no token", res.Status)
	}
	return Token{
		Access: out.AccessToken, Refresh: out.RefreshToken, Scope: out.Scope,
		Expires: time.Now().Add(time.Duration(out.ExpiresIn) * time.Second),
	}, nil
}

// Exchange trades the code a login came back with for the tokens.
func (c Client) Exchange(ctx context.Context, a App, redirect, code string) (Token, error) {
	return c.token(ctx, a, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirect}})
}

// Check tells whether the app takes its client id and secret: it trades a
// code that is no code, which the app refuses for the code if they are right.
// redirect is where its logins come back, as Google refuses some addresses
// before it looks at the client.
func (c Client) Check(ctx context.Context, a App, redirect string) error {
	_, err := c.token(ctx, a, url.Values{"grant_type": {"authorization_code"}, "code": {"nexus-check"}, "redirect_uri": {redirect}})
	var refused *OAuthError
	if errors.As(err, &refused) {
		if refused.Code == "invalid_client" || refused.Code == "unauthorized_client" {
			return Mistake("the app refused its client ID or secret: " + refused.Error())
		}
		return nil
	}
	if err == nil {
		return nil
	}
	return fmt.Errorf("the app didn't answer: %w", err)
}

// Refresh gets a new access token.
func (c Client) Refresh(ctx context.Context, a App, refresh string) (Token, error) {
	return c.token(ctx, a, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}})
}

// Who is the account an access token is of: its address and its name.
func (c Client) Who(ctx context.Context, kind, access string) (email, name string, err error) {
	if kind == Microsoft {
		var me struct {
			Mail        string `json:"mail"`
			Principal   string `json:"userPrincipalName"`
			DisplayName string `json:"displayName"`
		}
		err = c.JSON(ctx, access, "GET", "https://graph.microsoft.com/v1.0/me?$select=mail,userPrincipalName,displayName", nil, &me)
		email = me.Mail
		if email == "" {
			email = me.Principal
		}
		return strings.ToLower(email), me.DisplayName, err
	}
	var me struct {
		Email string `json:"email"`
		Name  string `json:"name"`
	}
	err = c.JSON(ctx, access, "GET", "https://openidconnect.googleapis.com/v1/userinfo", nil, &me)
	return strings.ToLower(me.Email), me.Name, err
}

// Allowed tells whether a call of an account may go to that address: only
// to its kind's services, by HTTPS, so that its token goes nowhere else.
func Allowed(kind, address string) error {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Host == "" {
		return Mistake("url is a full https:// address of the service's API")
	}
	host := strings.ToLower(u.Hostname())
	if u.Port() != "" && u.Port() != "443" {
		return Mistake("url has no port")
	}
	switch kind {
	case Google:
		if host == "googleapis.com" || strings.HasSuffix(host, ".googleapis.com") {
			return nil
		}
		return Mistake("a Google account calls only Google's APIs, at https://*.googleapis.com/")
	case Microsoft:
		if host == "graph.microsoft.com" {
			return nil
		}
		return Mistake("a Microsoft account calls only Microsoft Graph, at https://graph.microsoft.com/")
	}
	return Mistake("unknown kind " + kind)
}

// Do calls a service with an access token. body, if any, is sent with its
// type; what comes back is read up to max bytes.
func (c Client) Do(ctx context.Context, access, method, address string, body []byte, contentType string, header http.Header, max int64) (*http.Response, []byte, error) {
	var reader io.Reader
	if body != nil {
		reader = strings.NewReader(string(body))
	}
	req, err := http.NewRequestWithContext(ctx, method, address, reader)
	if err != nil {
		return nil, nil, Mistake("the request can't be made: " + err.Error())
	}
	for k, vs := range header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	if body != nil {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Authorization", "Bearer "+access)
	res, err := c.http().Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, max+1))
	if err != nil {
		return res, nil, err
	}
	if int64(len(data)) > max {
		return res, nil, Mistake(fmt.Sprintf("the answer has more than %d bytes", max))
	}
	return res, data, nil
}

// APIError is a service answering with an error.
type APIError struct {
	Status int
	Body   string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("the service answered %d: %s", e.Status, e.Body)
}

// JSON calls a service and reads its JSON answer into out.
func (c Client) JSON(ctx context.Context, access, method, address string, header http.Header, out any) error {
	res, data, err := c.Do(ctx, access, method, address, nil, "", header, 32<<20)
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		return &APIError{res.StatusCode, short(data)}
	}
	return json.Unmarshal(data, out)
}

func short(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 300 {
		s = strings.ToValidUTF8(s[:300], "") + "…"
	}
	return s
}

// Keeper gives an account's access token, refreshing it when it is about to
// expire and keeping the new one: one refresh at a time, since Microsoft
// gives a new refresh token each time.
type Keeper struct {
	Client Client
	mu     sync.Mutex
}

// Access is a valid access token of the account.
func (k *Keeper) Access(ctx context.Context, q *db.Queries, a db.Account, app App) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if fresh, err := q.GetAccount(ctx, a.Slug); err == nil {
		a = fresh // another refresh may have come first
	}
	if a.AccessToken != "" && a.AccessExpiresAt != nil && time.Until(*a.AccessExpiresAt) > 2*time.Minute {
		return a.AccessToken, nil
	}
	t, err := k.Client.Refresh(ctx, app, a.RefreshToken)
	if err != nil {
		var refused *OAuthError
		if errors.As(err, &refused) {
			q.AccountProblem(ctx, db.AccountProblemParams{Slug: a.Slug, LastError: "token: " + err.Error()})
		}
		return "", err
	}
	if err := q.SetAccountAccess(ctx, db.SetAccountAccessParams{
		Slug: a.Slug, AccessToken: t.Access, AccessExpiresAt: &t.Expires, RefreshToken: t.Refresh,
	}); err != nil {
		return "", err
	}
	return t.Access, nil
}
