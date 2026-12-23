package api

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nexus/internal/account"
	"nexus/internal/agent"
	"nexus/internal/chatwoot"
	"nexus/internal/db"
	"nexus/internal/instagram"
	"nexus/internal/legal"
	"nexus/internal/whatsapp"
)

// Integrations: outside services Nexus is joined to, as many of each kind as
// are wanted, each added and removed by itself. Of the kind evolution, an
// Evolution Go server whose instances are WhatsApp numbers; of the kind
// instagram, a Meta app whose accounts are Instagram accounts (its secret is
// in api_key), which log in one of two ways (instagram.Logins), chosen when it
// is added; of the kinds google and microsoft, an OAuth app whose accounts
// are Google or Microsoft accounts (its client id in app_id, its secret in
// api_key, see accounts.go); of the kind chatwoot, an account of a Chatwoot, whose
// inboxes are served (its number in app_id, an administrator's access token in
// api_key, see chatwoot.go). The key is never shown.

var integrationKinds = []string{"evolution", "instagram", account.Google, account.Microsoft, "chatwoot"}

type integrationView struct {
	Slug        string `json:"slug"`
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	AppID       string `json:"app_id,omitempty"`       // of a Meta app, an OAuth app's client id, or a Chatwoot account's number
	Login       string `json:"login,omitempty"`        // of a Meta app: unified or instagram
	VerifyToken string `json:"verify_token,omitempty"` // to give Meta, with the callback
	Callback    string `json:"callback,omitempty"`     // where Meta's webhooks go, or an OAuth app's logins come back
	// The pages a Meta app needs to go Live, if this instance serves them.
	PrivacyURL  string    `json:"privacy_url,omitempty"`
	DeletionURL string    `json:"data_deletion_url,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (s *Server) viewIntegration(i db.Integration) integrationView {
	v := integrationView{Slug: i.Slug, Kind: i.Kind, Name: i.Name, URL: i.Url, CreatedAt: i.CreatedAt, UpdatedAt: i.UpdatedAt}
	if i.Kind == "instagram" {
		v.AppID, v.VerifyToken, v.Login = i.AppID, i.VerifyToken, i.Login
		public := strings.TrimRight(string(s.publicURL), "/")
		v.Callback = public + "/hooks/instagram/" + i.Slug
		if s.legal.On() {
			v.PrivacyURL, v.DeletionURL = public+legal.PrivacyPath, public+legal.DeletionPath
		}
	}
	if i.Kind == "chatwoot" {
		v.AppID = i.AppID
	}
	if slices.Contains(account.Kinds, i.Kind) {
		v.AppID = i.AppID
		if public := strings.TrimRight(string(s.publicURL), "/"); public != "" {
			v.Callback = public + callbackPath
		}
		if s.legal.On() {
			v.PrivacyURL = strings.TrimRight(string(s.publicURL), "/") + legal.PrivacyPath
		}
	}
	return v
}

func (s *Server) listIntegrations(_ http.ResponseWriter, r *http.Request) (any, error) {
	list, err := s.q.ListIntegrations(r.Context())
	views := []integrationView{}
	for _, i := range list {
		views = append(views, s.viewIntegration(i))
	}
	return views, err
}

type integrationInput struct {
	Slug   string `json:"slug"`
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	URL    string `json:"url"`     // of a Meta app, Meta's Graph API if empty
	APIKey string `json:"api_key"` // on a change, empty keeps the old one
	AppID  string `json:"app_id"`  // of a Meta app or an OAuth app, or a Chatwoot account's number
	Login  string `json:"login"`   // of a new Meta app: unified if empty
}

// checkServer says whether the server answers to the key, as its kind wants.
// A Meta app has nothing to ask without an account's token: its accounts are
// checked as they are added.
func (s *Server) checkServer(ctx context.Context, in integrationInput) error {
	if !strings.HasPrefix(in.URL, "http://") && !strings.HasPrefix(in.URL, "https://") {
		return fail(http.StatusBadRequest, "url starts with http:// or https://")
	}
	if in.Kind == "instagram" {
		if in.AppID == "" {
			return fail(http.StatusBadRequest, "app_id is required: the app ID, on Meta's app dashboard")
		}
		return nil
	}
	if slices.Contains(account.Kinds, in.Kind) {
		if in.AppID == "" {
			return fail(http.StatusBadRequest, "app_id is required: the OAuth client's ID")
		}
		redirect, err := s.redirect()
		if err != nil {
			redirect = "https://localhost/"
		}
		err = s.accounts.Client.Check(ctx, account.App{Kind: in.Kind, URL: in.URL, ClientID: in.AppID, Secret: in.APIKey}, redirect)
		if err != nil {
			return fail(http.StatusBadRequest, err.Error())
		}
		return nil
	}
	if in.Kind == "chatwoot" {
		if err := (chatwoot.Client{URL: in.URL, Account: in.AppID, Token: in.APIKey}).Check(ctx); err != nil {
			return chatwootFailed(err)
		}
		return nil
	}
	if err := (whatsapp.Evolution{URL: in.URL, Key: in.APIKey}).Check(ctx); err != nil {
		return evolutionFailed(err)
	}
	return nil
}

func readIntegration(r *http.Request) (integrationInput, error) {
	var in integrationInput
	if err := read(r, &in); err != nil {
		return in, err
	}
	in.Name = strings.TrimSpace(in.Name)
	in.URL = strings.TrimRight(strings.TrimSpace(in.URL), "/")
	in.APIKey = strings.TrimSpace(in.APIKey)
	in.AppID = strings.TrimSpace(in.AppID)
	if in.Name == "" {
		return in, fail(http.StatusBadRequest, "name is required")
	}
	return in, nil
}

// createIntegration joins Nexus to a server, after it answers to the key.
func (s *Server) createIntegration(w http.ResponseWriter, r *http.Request) (any, error) {
	in, err := readIntegration(r)
	if err != nil {
		return nil, err
	}
	if err := s.asksInside(w, r, in.URL, agent.Words{
		EN: "create the integration " + named(in.Slug),
		PT: "criar a integração " + named(in.Slug),
	}, in); err != nil {
		return nil, err
	}
	if !slices.Contains(integrationKinds, in.Kind) {
		return nil, fail(http.StatusBadRequest, "kind is "+strings.Join(integrationKinds, ", "))
	}
	if !slugPattern.MatchString(in.Slug) {
		return nil, fail(http.StatusBadRequest, "the slug has lowercase letters, digits, - and _")
	}
	if in.APIKey == "" {
		return nil, fail(http.StatusBadRequest, "api_key is required")
	}
	if _, err := s.q.GetIntegration(r.Context(), in.Slug); err == nil {
		return nil, fail(http.StatusConflict, "there is already an integration "+in.Slug)
	}
	verify, login := "", ""
	if in.Kind == "instagram" {
		login = cmp.Or(in.Login, instagram.Unified) // the only one new Meta apps have
		if !slices.Contains(instagram.Logins, login) {
			return nil, fail(http.StatusBadRequest, "login is "+strings.Join(instagram.Logins, " or "))
		}
		in.URL = cmp.Or(in.URL, instagram.URLOf(login))
		verify = rand.Text() // what Meta's webhooks are set up with, and send back
	}
	if slices.Contains(account.Kinds, in.Kind) {
		in.URL = cmp.Or(in.URL, account.URLOf(in.Kind))
	}
	if err := s.checkServer(r.Context(), in); err != nil {
		return nil, err
	}
	created, err := s.q.CreateIntegration(r.Context(), db.CreateIntegrationParams{
		Slug: in.Slug, Kind: in.Kind, Name: in.Name, Url: in.URL, ApiKey: in.APIKey, AppID: in.AppID, VerifyToken: verify, Login: login,
	})
	return s.viewIntegration(created), err
}

// updateIntegration changes its name, its address or its key. The saved key
// goes only to the address it was saved for: a new address needs it again.
func (s *Server) updateIntegration(w http.ResponseWriter, r *http.Request) (any, error) {
	in, err := readIntegration(r)
	if err != nil {
		return nil, err
	}
	if err := s.asksInside(w, r, in.URL, agent.Words{
		EN: "change the integration " + named(r.PathValue("slug")),
		PT: "mudar a integração " + named(r.PathValue("slug")),
	}, in); err != nil {
		return nil, err
	}
	old, err := s.q.GetIntegration(r.Context(), r.PathValue("slug"))
	if err != nil {
		return nil, err
	}
	in.Kind = old.Kind
	if old.Kind == "instagram" || slices.Contains(account.Kinds, old.Kind) {
		in.URL = cmp.Or(in.URL, old.Url)
		in.AppID = cmp.Or(in.AppID, old.AppID)
	}
	if old.Kind == "chatwoot" {
		in.AppID = cmp.Or(in.AppID, old.AppID)
		if in.URL != old.Url || in.AppID != old.AppID {
			// Its inboxes and their robots are of the account there was.
			list, err := s.q.ListChatwoots(r.Context())
			if err != nil {
				return nil, err
			}
			if slices.ContainsFunc(list, func(c db.Chatwoot) bool { return c.Integration == old.Slug }) {
				return nil, fail(http.StatusConflict, "it has inboxes of the account it is: take them out before changing the url or the account, or add another integration")
			}
		}
	}
	if in.APIKey == "" {
		if in.URL != old.Url {
			return nil, fail(http.StatusBadRequest, "the url changed: give the api_key again")
		}
		in.APIKey = old.ApiKey
	}
	if in.URL != old.Url || in.APIKey != old.ApiKey || in.AppID != old.AppID {
		if err := s.checkServer(r.Context(), in); err != nil {
			return nil, err
		}
	}
	saved, err := s.q.UpdateIntegration(r.Context(), db.UpdateIntegrationParams{
		Slug: old.Slug, Name: in.Name, Url: in.URL, ApiKey: in.APIKey, AppID: in.AppID,
	})
	return s.viewIntegration(saved), err
}

// deleteIntegration takes it out of Nexus, with its numbers or accounts. On
// the server, or in Meta's app, everything stays as it is; only the robots
// Nexus made in a Chatwoot go, which serve nothing else.
func (s *Server) deleteIntegration(_ http.ResponseWriter, r *http.Request) (any, error) {
	inboxes, err := s.q.ListChatwoots(r.Context())
	if err != nil {
		return nil, err
	}
	for _, c := range inboxes {
		if c.Integration == r.PathValue("slug") {
			s.dropBot(r.Context(), c)
		}
	}
	return nil, found(s.q.DeleteIntegration(r.Context(), r.PathValue("slug")))
}

// evolution is the Evolution Go server of an integration.
func (s *Server) evolution(ctx context.Context, slug string) (whatsapp.Evolution, error) {
	i, err := s.q.GetIntegration(ctx, slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return whatsapp.Evolution{}, fail(http.StatusNotFound, "there is no integration "+slug)
	} else if err != nil {
		return whatsapp.Evolution{}, err
	}
	if i.Kind != "evolution" {
		return whatsapp.Evolution{}, fail(http.StatusBadRequest, "the integration "+slug+" isn't an Evolution Go server")
	}
	return whatsapp.Evolution{URL: i.Url, Key: i.ApiKey}, nil
}
