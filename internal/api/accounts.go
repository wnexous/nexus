package api

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"nexus/internal/account"
	"nexus/internal/db"
	"nexus/internal/files"
)

// Google and Microsoft accounts, logged in to an OAuth app, an integration of
// the kind google or microsoft (see servers.go), giving the services chosen.
// Their tokens are never shown: Nexus calls the services with them.

type accountView struct {
	Slug          string     `json:"slug"`
	Name          string     `json:"name"`
	Integration   string     `json:"integration"`
	Kind          string     `json:"kind"`
	Email         string     `json:"email"`
	Services      []string   `json:"services"`
	Enabled       bool       `json:"enabled"`
	MailCheckedAt *time.Time `json:"mail_checked_at"`
	LastEventAt   *time.Time `json:"last_event_at"`
	LastError     string     `json:"last_error"`
	CreatedAt     time.Time  `json:"created_at"`
}

func viewAccount(a db.Account, kind string) accountView {
	return accountView{a.Slug, a.Name, a.Integration, kind, a.Email, a.Services, a.Enabled, a.MailCheckedAt,
		a.LastEventAt, a.LastError, a.CreatedAt}
}

func (s *Server) listAccounts(_ http.ResponseWriter, r *http.Request) (any, error) {
	list, err := s.q.ListAccounts(r.Context())
	if err != nil {
		return nil, err
	}
	apps, err := s.q.ListIntegrations(r.Context())
	if err != nil {
		return nil, err
	}
	kinds := map[string]string{}
	for _, i := range apps {
		kinds[i.Slug] = i.Kind
	}
	views := []accountView{}
	for _, a := range list {
		views = append(views, viewAccount(a, kinds[a.Integration]))
	}
	return map[string]any{"accounts": views, "services": account.Services}, nil
}

// oauthApp is the OAuth app of an integration.
func (s *Server) oauthApp(ctx context.Context, slug string) (db.Integration, error) {
	i, err := s.q.GetIntegration(ctx, slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return i, fail(http.StatusNotFound, "there is no integration "+slug)
	} else if err != nil {
		return i, err
	}
	if !slices.Contains(account.Kinds, i.Kind) {
		return i, fail(http.StatusBadRequest, "the integration "+slug+" isn't a Google or Microsoft app")
	}
	return i, nil
}

// redirect is where a login comes back to: the address the app was given.
func (s *Server) redirect() (string, error) {
	public := strings.TrimRight(string(s.publicURL), "/")
	if public == "" {
		return "", fail(http.StatusBadRequest, "NEXUS_PUBLIC_URL isn't set: a login comes back to Nexus at its public address")
	}
	return public + callbackPath, nil
}

const callbackPath = "/api/accounts/callback"

// A login on its way: what was asked, until it comes back or expires.
type login struct {
	integration string
	services    []string
	slug        string // the account to log in again; empty for a new one
	back        string // the page to come back to
	expires     time.Time
}

// oauthLogins are the logins on their way, by their state.
type oauthLogins struct {
	mu   sync.Mutex
	open map[string]login
}

func (l *oauthLogins) put(in login) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.open == nil {
		l.open = map[string]login{}
	}
	now := time.Now()
	for k, v := range l.open {
		if now.After(v.expires) {
			delete(l.open, k)
		}
	}
	state := rand.Text()
	in.expires = now.Add(15 * time.Minute)
	l.open[state] = in
	return state
}

// take is the login of a state, once.
func (l *oauthLogins) take(state string) (login, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	in, ok := l.open[state]
	delete(l.open, state)
	return in, ok && time.Now().Before(in.expires)
}

// connectAccount starts a login: it answers the address where a person logs
// in to the app, giving the services; then the account is kept, or, with
// slug, logs in again.
func (s *Server) connectAccount(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Integration string   `json:"integration"` // may be left out when there is one app
		Services    []string `json:"services"`
		Slug        string   `json:"slug"` // an account to log in again
		Back        string   `json:"back"` // the page to come back to
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if err := account.CheckServices(in.Services); err != nil {
		return nil, fail(http.StatusBadRequest, err.Error())
	}
	if in.Slug != "" {
		a, err := s.q.GetAccount(r.Context(), in.Slug)
		if err != nil {
			return nil, err
		}
		if in.Integration != "" && in.Integration != a.Integration {
			return nil, fail(http.StatusBadRequest, "the account "+a.Slug+" is of the integration "+a.Integration)
		}
		in.Integration = a.Integration
	}
	if in.Integration == "" {
		list, err := s.q.ListIntegrations(r.Context())
		if err != nil {
			return nil, err
		}
		list = slices.DeleteFunc(list, func(i db.Integration) bool { return !slices.Contains(account.Kinds, i.Kind) })
		if len(list) != 1 {
			return nil, fail(http.StatusBadRequest, fmt.Sprintf("integration is required: the slug of the Google or Microsoft app, of %d", len(list)))
		}
		in.Integration = list[0].Slug
	}
	i, err := s.oauthApp(r.Context(), in.Integration)
	if err != nil {
		return nil, err
	}
	redirect, err := s.redirect()
	if err != nil {
		return nil, err
	}
	back := strings.TrimSpace(in.Back)
	if u, err := url.Parse(back); back == "" || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		back = strings.TrimRight(string(s.publicURL), "/") + "/integrations/" + i.Slug
	}
	state := s.oauth.put(login{integration: i.Slug, services: slices.Compact(slices.Sorted(slices.Values(in.Services))), slug: in.Slug, back: back})
	return map[string]string{"url": account.AppOf(i).LoginURL(redirect, state, in.Services)}, nil
}

// accountCallback is where a login comes back, public: the state, which only
// Nexus knows, says what it was. It keeps the account and goes back to the
// page the login started from, saying how it went.
func (s *Server) accountCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	in, ok := s.oauth.take(q.Get("state"))
	if !ok {
		http.Error(w, "This login expired or was already used: start it again in Nexus.", http.StatusBadRequest)
		return
	}
	slug, err := s.keepAccount(r.Context(), in, q)
	to, _ := url.Parse(in.back)
	v := to.Query()
	if err != nil {
		log.Printf("account login: %v", err)
		v.Set("account_error", err.Error())
	} else {
		v.Set("account", slug)
	}
	to.RawQuery = v.Encode()
	http.Redirect(w, r, to.String(), http.StatusSeeOther)
}

func (s *Server) keepAccount(ctx context.Context, in login, q url.Values) (string, error) {
	if refused := q.Get("error"); refused != "" {
		return "", fmt.Errorf("the login was refused: %s", cmp.Or(q.Get("error_description"), refused))
	}
	i, err := s.oauthApp(ctx, in.integration)
	if err != nil {
		return "", err
	}
	app := account.AppOf(i)
	redirect, err := s.redirect()
	if err != nil {
		return "", err
	}
	c := s.accounts.Client
	t, err := c.Exchange(ctx, app, redirect, q.Get("code"))
	if err != nil {
		return "", err
	}
	if t.Refresh == "" {
		return "", errors.New("the app gave no refresh token: remove Nexus from the account's connected apps and connect again")
	}
	email, name, err := c.Who(ctx, app.Kind, t.Access)
	if err != nil {
		return "", fmt.Errorf("reading who the account is: %w", err)
	}
	if email == "" {
		return "", errors.New("the app didn't say the account's address")
	}
	services := in.services
	if t.Scope != "" {
		services = account.Granted(app.Kind, t.Scope)
	}
	if len(services) == 0 {
		return "", errors.New("no service was given: tick at least one on the consent screen")
	}
	same, err := s.q.AccountByEmail(ctx, db.AccountByEmailParams{Integration: i.Slug, Email: email})
	if err == nil {
		if in.slug != "" && in.slug != same.Slug {
			return "", fmt.Errorf("%s is the account %s already", email, same.Slug)
		}
		in.slug = same.Slug
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	if in.slug != "" {
		was, err := s.q.GetAccount(ctx, in.slug)
		if err != nil {
			return "", err
		}
		if was.Email != email {
			return "", fmt.Errorf("it logged in as %s, and the account %s is %s", email, was.Slug, was.Email)
		}
		a, err := s.q.ReconnectAccount(ctx, db.ReconnectAccountParams{
			Slug: was.Slug, Services: services, Scopes: t.Scope, RefreshToken: t.Refresh, AccessToken: t.Access, AccessExpiresAt: &t.Expires,
		})
		return a.Slug, err
	}
	slug, err := s.freeSlug(ctx, email)
	if err != nil {
		return "", err
	}
	a, err := s.q.CreateAccount(ctx, db.CreateAccountParams{
		Slug: slug, Integration: i.Slug, Name: cmp.Or(strings.TrimSpace(name), email), Email: email, Services: services,
		Scopes: t.Scope, RefreshToken: t.Refresh, AccessToken: t.Access, AccessExpiresAt: &t.Expires,
	})
	return a.Slug, err
}

var notSlug = regexp.MustCompile(`[^a-z0-9_-]+`)

// freeSlug is an account's slug made of its address: its name before the @,
// and a number after it if another account has it.
func (s *Server) freeSlug(ctx context.Context, email string) (string, error) {
	local, _, _ := strings.Cut(email, "@")
	base := strings.Trim(notSlug.ReplaceAllString(strings.ToLower(local), "-"), "-_")
	if base == "" {
		base = "account"
	}
	for n := 1; n < 100; n++ {
		slug := base
		if n > 1 {
			slug = fmt.Sprintf("%s-%d", base, n)
		}
		_, err := s.q.GetAccount(ctx, slug)
		if errors.Is(err, pgx.ErrNoRows) {
			return slug, nil
		} else if err != nil {
			return "", err
		}
	}
	return "", errors.New("no free slug for " + email)
}

// updateAccount changes its name and whether it is on: an account that is
// off makes no events and makes no calls.
func (s *Server) updateAccount(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Name    string `json:"name"`
		Enabled *bool  `json:"enabled"` // left out, it stays as it is
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Name) == "" {
		return nil, fail(http.StatusBadRequest, "name is required")
	}
	a, err := s.q.UpdateAccount(r.Context(), db.UpdateAccountParams{Slug: r.PathValue("slug"), Name: strings.TrimSpace(in.Name), Enabled: in.Enabled})
	if err != nil {
		return nil, err
	}
	i, err := s.q.GetIntegration(r.Context(), a.Integration)
	return viewAccount(a, i.Kind), err
}

// deleteAccount only removes the account from Nexus: it stays connected to
// the app until its owner removes it there.
func (s *Server) deleteAccount(_ http.ResponseWriter, r *http.Request) (any, error) {
	return nil, found(s.q.DeleteAccount(r.Context(), r.PathValue("slug")))
}

// The most an answer of a service has: a file's.
const maxAnswer = files.MaxMedia

// callAccount calls a service's API as the account: Nexus adds its token.
// What comes back is JSON, text, or a file in base64; with save, it goes to
// the files instead.
func (s *Server) callAccount(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Method      string            `json:"method"`
		URL         string            `json:"url"`
		Body        json.RawMessage   `json:"body"`         // JSON, or a string sent as it is
		ContentType string            `json:"content_type"` // of a string body
		Headers     map[string]string `json:"headers"`
		Save        string            `json:"save"` // a path in the files to keep the answer in
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	in.Method = strings.ToUpper(cmp.Or(in.Method, "GET"))
	if !slices.Contains([]string{"GET", "POST", "PUT", "PATCH", "DELETE"}, in.Method) {
		return nil, fail(http.StatusBadRequest, "method is GET, POST, PUT, PATCH or DELETE")
	}
	a, err := s.q.GetAccount(r.Context(), r.PathValue("slug"))
	if err != nil {
		return nil, err
	}
	if !a.Enabled {
		return nil, fail(http.StatusConflict, "the account "+a.Slug+" is off")
	}
	i, err := s.oauthApp(r.Context(), a.Integration)
	if err != nil {
		return nil, err
	}
	if err := account.Allowed(i.Kind, in.URL); err != nil {
		return nil, fail(http.StatusBadRequest, err.Error())
	}
	var body []byte
	contentType := "application/json"
	if len(in.Body) > 0 && string(in.Body) != "null" {
		var text string
		if json.Unmarshal(in.Body, &text) == nil {
			body, contentType = []byte(text), cmp.Or(in.ContentType, "text/plain; charset=utf-8")
		} else {
			body = in.Body
		}
	}
	header := http.Header{}
	for k, v := range in.Headers {
		if !headerName.MatchString(k) || strings.EqualFold(k, "authorization") || slices.Contains(headersNotOwn, strings.ToLower(k)) || strings.ContainsAny(v, "\r\n") {
			return nil, fail(http.StatusBadRequest, "the header "+k+" can't be sent")
		}
		header.Set(k, v)
	}
	access, err := s.accounts.Access(r.Context(), s.q, a, account.AppOf(i))
	if err != nil {
		return nil, fail(http.StatusBadGateway, err.Error())
	}
	res, data, err := s.accounts.Client.Do(r.Context(), access, in.Method, in.URL, body, contentType, header, maxAnswer)
	var mistake account.Mistake
	if errors.As(err, &mistake) {
		return nil, fail(http.StatusBadRequest, mistake.Error())
	} else if err != nil {
		return nil, fail(http.StatusBadGateway, err.Error())
	}
	kind := res.Header.Get("Content-Type")
	out := map[string]any{"status": res.StatusCode, "content_type": kind}
	if in.Save != "" && res.StatusCode < 300 {
		version, err := s.filesFor(r).Save(r.Context(), in.Save, data, cmp.Or(mediaType(kind), files.TypeOf(in.Save, data)))
		if err != nil {
			return nil, err
		}
		out["saved"], out["version"], out["size"] = in.Save, version, len(data)
		return out, nil
	}
	media := mediaType(kind)
	switch {
	case json.Valid(data) && (media == "" || strings.Contains(media, "json")):
		out["body"] = json.RawMessage(data)
	case strings.HasPrefix(media, "text/") || media == "" || strings.HasSuffix(media, "xml"):
		out["body"] = strings.ToValidUTF8(string(data), "")
	default:
		out["body"], out["base64"] = base64.StdEncoding.EncodeToString(data), true
	}
	return out, nil
}

// mediaType is a Content-Type without its parameters.
func mediaType(contentType string) string {
	media, _, _ := mime.ParseMediaType(contentType)
	return media
}
