package api

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nexus/internal/db"
	"nexus/internal/instagram"
)

// Instagram accounts, professional accounts that logged in to a Meta app, an
// integration of the kind instagram (see servers.go). Their tokens are never
// shown: Nexus uses them, and refreshes them before they expire.

type instagramView struct {
	Slug           string     `json:"slug"`
	Name           string     `json:"name"`
	Integration    string     `json:"integration"` // the Meta app
	AccountID      string     `json:"account_id"`  // as Meta's webhooks name it
	Username       string     `json:"username"`
	Kinds          []string   `json:"kinds"`
	Enabled        bool       `json:"enabled"`
	Subscribed     bool       `json:"subscribed"` // Meta sends its events to the app
	Refused        []string   `json:"refused"`    // kinds Meta wouldn't subscribe it to
	TokenAt        time.Time  `json:"token_at"`   // when the token was given or last refreshed
	TokenExpiresAt *time.Time `json:"token_expires_at"`
	LastEventAt    *time.Time `json:"last_event_at"`
	LastError      string     `json:"last_error"`
}

func viewInstagram(a db.Instagram) instagramView {
	return instagramView{a.Slug, a.Name, a.Integration, a.AccountID, a.Username, a.Kinds, a.Enabled, a.Subscribed, a.Refused,
		a.TokenAt, a.TokenExpiresAt, a.LastEventAt, a.LastError}
}

func (s *Server) listInstagrams(_ http.ResponseWriter, r *http.Request) (any, error) {
	list, err := s.q.ListInstagrams(r.Context())
	views := []instagramView{}
	for _, a := range list {
		views = append(views, viewInstagram(a))
	}
	return map[string]any{"accounts": views, "kinds": instagram.Kinds, "default_kinds": instagram.DefaultKinds}, err
}

func checkInstagramKinds(kinds []string) error {
	for _, k := range kinds {
		if !slices.Contains(instagram.Kinds, k) {
			return fail(http.StatusBadRequest, fmt.Sprintf("unknown kind %q: they are %s", k, strings.Join(instagram.Kinds, ", ")))
		}
	}
	return nil
}

// metaApp is the Meta app of an integration.
func (s *Server) metaApp(ctx context.Context, slug string) (db.Integration, error) {
	i, err := s.q.GetIntegration(ctx, slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return i, fail(http.StatusNotFound, "there is no integration "+slug)
	} else if err != nil {
		return i, err
	}
	if i.Kind != "instagram" {
		return i, fail(http.StatusBadRequest, "the integration "+slug+" isn't a Meta app")
	}
	return i, nil
}

// graph is the Graph API of a Meta app.
func graph(app db.Integration) instagram.Graph {
	return instagram.Graph{URL: app.Url, Login: app.Login}
}

// graphFailed explains a failure of Meta's Graph API, or why a token can't be
// used as asked.
func graphFailed(err error) error {
	var e *instagram.GraphError
	var mistake instagram.Mistake
	switch {
	case errors.As(err, &mistake):
		return fail(http.StatusBadRequest, mistake.Error())
	case errors.As(err, &e):
		return fail(http.StatusBadGateway, e.Error())
	}
	return fail(http.StatusBadGateway, err.Error())
}

// subscribe makes Meta send the account's events of its kinds to the app,
// and keeps how it went: the kinds Meta wouldn't, as one the token has no
// permission for, are refused, and the others still come. An account that
// isn't subscribed at all is still kept, and says why. Without kinds to
// subscribe to, Meta isn't asked: what it sends is let go.
func (s *Server) subscribe(ctx context.Context, app db.Integration, a db.Instagram) (db.Instagram, error) {
	fields := instagram.Subscribable(a.Kinds)
	if len(fields) == 0 {
		return a, nil
	}
	refused, err := graph(app).SubscribeEach(ctx, a.Token, a.AccountID, fields)
	problem := ""
	if err != nil {
		problem = "Meta doesn't send its events: " + err.Error()
	} else if len(refused) > 0 {
		var why []string
		for _, f := range slices.Sorted(maps.Keys(refused)) {
			why = append(why, f+" ("+refused[f]+")")
		}
		problem = "Meta doesn't send the kinds " + strings.Join(why, "; ") + ". The rest come; untick these, or give the token what they need."
	}
	if err := s.q.InstagramSubscribed(ctx, db.InstagramSubscribedParams{
		Slug: a.Slug, Subscribed: err == nil, Refused: append([]string{}, slices.Sorted(maps.Keys(refused))...), LastError: problem,
	}); err != nil {
		return a, err
	}
	return s.q.GetInstagram(ctx, a.Slug)
}

// createInstagram adds an account by its token: Nexus reads whose it is, and
// has Meta send its messages and comments to the app.
func (s *Server) createInstagram(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Slug        string    `json:"slug"`
		Name        string    `json:"name"`
		Integration string    `json:"integration"` // the Meta app; may be left out when there is one
		Token       string    `json:"token"`
		Account     string    `json:"account"` // its id or username, when the token is of several
		Kinds       *[]string `json:"kinds"`   // null for the default ones
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	kinds := instagram.DefaultKinds
	if in.Kinds != nil {
		kinds = *in.Kinds
	}
	if err := checkInstagramKinds(kinds); err != nil {
		return nil, err
	}
	in.Token = strings.TrimSpace(in.Token)
	if !slugPattern.MatchString(in.Slug) || strings.TrimSpace(in.Name) == "" || in.Token == "" {
		return nil, fail(http.StatusBadRequest, "slug, name and token are required: the slug has lowercase letters, digits, - and _")
	}
	if in.Integration == "" {
		list, err := s.q.ListIntegrations(r.Context())
		if err != nil {
			return nil, err
		}
		list = slices.DeleteFunc(list, func(i db.Integration) bool { return i.Kind != "instagram" })
		if len(list) != 1 {
			return nil, fail(http.StatusBadRequest, fmt.Sprintf("integration is required: the slug of the Meta app, of %d", len(list)))
		}
		in.Integration = list[0].Slug
	}
	app, err := s.metaApp(r.Context(), in.Integration)
	if err != nil {
		return nil, err
	}
	who, err := graph(app).Account(r.Context(), in.Token, in.Account)
	if err != nil {
		return nil, graphFailed(err)
	}
	created, err := s.q.CreateInstagram(r.Context(), db.CreateInstagramParams{
		Slug: in.Slug, Integration: app.Slug, Name: strings.TrimSpace(in.Name), AccountID: who.ID, Username: who.Username,
		Token: in.Token, Kinds: kinds,
	})
	if err != nil {
		return nil, err
	}
	created, err = s.subscribe(r.Context(), app, created)
	return viewInstagram(created), err
}

// updateInstagram changes its name, kinds and whether it is on; a token
// given, of the same account, replaces the one there is. Other kinds or a
// new token subscribe the account again.
func (s *Server) updateInstagram(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Name    string   `json:"name"`
		Kinds   []string `json:"kinds"`
		Enabled *bool    `json:"enabled"` // left out, it stays as it is
		Token   string   `json:"token"`   // empty keeps the one there is
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if in.Kinds == nil {
		in.Kinds = []string{}
	}
	if err := checkInstagramKinds(in.Kinds); err != nil {
		return nil, err
	}
	was, err := s.q.GetInstagram(r.Context(), r.PathValue("slug"))
	if err != nil {
		return nil, err
	}
	a, err := s.q.UpdateInstagram(r.Context(), db.UpdateInstagramParams{
		Slug: r.PathValue("slug"), Name: strings.TrimSpace(in.Name), Kinds: in.Kinds, Enabled: in.Enabled,
	})
	if err != nil {
		return nil, err
	}
	token := strings.TrimSpace(in.Token)
	if token == "" && sameKinds(was.Kinds, a.Kinds) {
		return viewInstagram(a), nil
	}
	app, err := s.metaApp(r.Context(), a.Integration)
	if err != nil {
		return nil, err
	}
	if token != "" {
		who, err := graph(app).Account(r.Context(), token, a.AccountID)
		if err != nil {
			return nil, graphFailed(err)
		}
		if err := s.q.SetInstagramToken(r.Context(), db.SetInstagramTokenParams{
			Slug: a.Slug, Token: token, AccountID: who.ID, Username: who.Username,
		}); err != nil {
			return nil, err
		}
		if a, err = s.q.GetInstagram(r.Context(), a.Slug); err != nil {
			return nil, err
		}
	}
	a, err = s.subscribe(r.Context(), app, a)
	return viewInstagram(a), err
}

// sameKinds tells whether two lists have the same kinds, in any order.
func sameKinds(a, b []string) bool {
	a, b = slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b))
	return slices.Equal(slices.Compact(a), slices.Compact(b))
}

// deleteInstagram only removes the account from Nexus: Meta's app keeps it.
func (s *Server) deleteInstagram(_ http.ResponseWriter, r *http.Request) (any, error) {
	return nil, found(s.q.DeleteInstagram(r.Context(), r.PathValue("slug")))
}

// subscribeInstagram asks Meta again to send the account's events.
func (s *Server) subscribeInstagram(_ http.ResponseWriter, r *http.Request) (any, error) {
	a, err := s.q.GetInstagram(r.Context(), r.PathValue("slug"))
	if err != nil {
		return nil, err
	}
	app, err := s.metaApp(r.Context(), a.Integration)
	if err != nil {
		return nil, err
	}
	a, err = s.subscribe(r.Context(), app, a)
	return viewInstagram(a), err
}
