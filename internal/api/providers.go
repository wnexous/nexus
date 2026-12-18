package api

import (
	"cmp"
	"log"
	"net/http"
	"slices"
	"strings"

	"nexus/internal/db"
	"nexus/internal/engine"
	"nexus/internal/provider"
)

// Providers are listed without their keys, which only go in.

func (s *Server) listProviderKinds(_ http.ResponseWriter, _ *http.Request) (any, error) {
	type kind struct {
		Kind    string `json:"kind"`
		Name    string `json:"name"`
		NeedKey bool   `json:"need_key"`
		// Auth is "token", a key of an API, which any engine may use, or
		// "subscription", a person's plan, which only the engines made for
		// it may.
		Auth string `json:"auth"`
		// Engines are the kinds of engine that run on it, by their names.
		Engines []string `json:"engines"`
		// SignIn is set for a plan that a person signs in to by a code,
		// with POST /api/providers/{slug}/login, instead of a key.
		SignIn bool `json:"sign_in"`
	}
	kinds := []kind{}
	for slug, k := range provider.Kinds {
		auth := "token"
		if k.Subscription {
			auth = "subscription"
		}
		engines := []string{}
		for _, e := range engine.Kinds {
			if e.Takes(k) {
				engines = append(engines, e.Name)
			}
		}
		slices.Sort(engines)
		kinds = append(kinds, kind{slug, k.Name, k.NeedKey(), auth, engines, k.SignIn})
	}
	slices.SortFunc(kinds, func(a, b kind) int { return cmp.Compare(a.Name, b.Name) })
	return kinds, nil
}

func (s *Server) listProviders(_ http.ResponseWriter, r *http.Request) (any, error) {
	return s.q.ListProviders(r.Context())
}

// key is a key from the user: nil if empty.
func key(k string) *string {
	if k = strings.TrimSpace(k); k == "" {
		return nil
	}
	return &k
}

func (s *Server) createProvider(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Slug   string `json:"slug"`
		Kind   string `json:"kind"`
		Name   string `json:"name"`
		APIKey string `json:"api_key"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	k, ok := provider.Kinds[in.Kind]
	switch {
	case !ok:
		return nil, fail(http.StatusBadRequest, "unknown kind of provider")
	case k.NeedKey() && key(in.APIKey) == nil:
		return nil, fail(http.StatusBadRequest, "api_key is required")
	}
	if k.SignIn {
		in.APIKey = "" // it is signed in to, afterwards
	}
	return nil, s.q.CreateProvider(r.Context(), db.CreateProviderParams{
		Slug: in.Slug, Kind: in.Kind, Name: in.Name, ApiKey: key(in.APIKey),
	})
}

func (s *Server) updateProvider(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Name   string `json:"name"`
		APIKey string `json:"api_key"` // empty keeps it
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if p, err := s.q.GetProvider(r.Context(), r.PathValue("slug")); err == nil && provider.Kinds[p.Kind].SignIn {
		in.APIKey = "" // a sign-in is no key: it changes by signing in and out
	}
	return nil, found(s.q.UpdateProvider(r.Context(), db.UpdateProviderParams{
		Slug: r.PathValue("slug"), Name: in.Name, ApiKey: key(in.APIKey),
	}))
}

// signedIn is a provider that is signed in to, and the motor that keeps its
// sign-in, or why a route about a sign-in isn't for this provider.
func (s *Server) signedIn(r *http.Request) (db.Provider, error) {
	p, err := s.q.GetProvider(r.Context(), r.PathValue("slug"))
	switch {
	case err != nil:
		return p, err
	case !provider.Kinds[p.Kind].SignIn:
		return p, fail(http.StatusBadRequest, "a provider of kind "+p.Kind+" has a key, not a sign-in")
	case s.motor == nil:
		return p, fail(http.StatusBadRequest, "the sign-in is kept by Codex, in the motor, which isn't set up here: Nexus needs NEXUS_ENGINE_URL and the motor it names")
	}
	return p, nil
}

// startSignIn starts signing a provider's plan in: it answers the page of
// the plan's owner and the code to type there, which a person does. What
// proves the sign-in is kept by the engine made for the plan, in the motor,
// and never reaches Nexus.
func (s *Server) startSignIn(_ http.ResponseWriter, r *http.Request) (any, error) {
	p, err := s.signedIn(r)
	if err != nil {
		return nil, err
	}
	code, err := s.motor.CodexSignIn(r.Context(), p.Slug)
	if err != nil {
		if r.Context().Err() != nil {
			return nil, err
		}
		return nil, fail(http.StatusBadGateway, "couldn't start the sign-in: "+err.Error())
	}
	return code, nil
}

// signInState tells whether a provider is signed in, as the motor says now,
// and keeps that: a provider that is signed in is connected.
func (s *Server) signInState(_ http.ResponseWriter, r *http.Request) (any, error) {
	p, err := s.signedIn(r)
	if err != nil {
		return nil, err
	}
	account, err := s.motor.CodexAccount(r.Context(), p.Slug)
	if err != nil {
		if r.Context().Err() != nil {
			return nil, err
		}
		return nil, fail(http.StatusBadGateway, "couldn't ask about the sign-in: "+err.Error())
	}
	if account.SignedIn != (p.ApiKey != nil) {
		var mark *string
		if account.SignedIn {
			mark = new(provider.SignedIn)
		}
		if err := s.q.SetProviderKey(r.Context(), db.SetProviderKeyParams{Slug: p.Slug, ApiKey: mark}); err != nil {
			return nil, err
		}
	}
	return account, nil
}

// signOut forgets the sign-in of a provider.
func (s *Server) signOut(_ http.ResponseWriter, r *http.Request) (any, error) {
	p, err := s.signedIn(r)
	if err != nil {
		return nil, err
	}
	if err := s.motor.CodexSignOut(r.Context(), p.Slug); err != nil {
		if r.Context().Err() != nil {
			return nil, err
		}
		return nil, fail(http.StatusBadGateway, "couldn't sign out: "+err.Error())
	}
	return nil, s.q.SetProviderKey(r.Context(), db.SetProviderKeyParams{Slug: p.Slug})
}

// deleteProvider takes a provider away, and closes the sessions that still
// use it. The engines on it are unplugged: their agents wait until the
// engine is on another provider.
func (s *Server) deleteProvider(_ http.ResponseWriter, r *http.Request) (any, error) {
	slug := r.PathValue("slug")
	was, _ := s.q.GetProvider(r.Context(), slug)
	err := s.inTx(r.Context(), func(q *db.Queries) error {
		if err := q.CloseProviderSessions(r.Context(), slug); err != nil {
			return err
		}
		return found(q.DeleteProvider(r.Context(), slug))
	})
	if err == nil && provider.Kinds[was.Kind].SignIn && s.motor != nil {
		// Its sign-in goes with it: what proves it is in the motor.
		if err := s.motor.CodexSignOut(r.Context(), slug); err != nil {
			log.Printf("provider %s: signing out as it was deleted: %v", slug, err)
		}
	}
	return nil, err
}

func (s *Server) listModels(_ http.ResponseWriter, r *http.Request) (any, error) {
	p, err := s.q.GetProvider(r.Context(), r.PathValue("slug"))
	if err != nil {
		return nil, err
	}
	if provider.Kinds[p.Kind].OpenAI {
		// What Codex runs: the models its own list has, which the motor
		// asks it. It is the list of that version of Codex, and not what
		// the account may use: a model that it may not use fails at the
		// first turn.
		if s.motor == nil {
			return nil, fail(http.StatusBadGateway, "couldn't list the models: Codex isn't set up here (Nexus needs NEXUS_ENGINE_URL and the motor it names)")
		}
		list, err := s.motor.CodexModels(r.Context())
		if err != nil {
			if r.Context().Err() != nil {
				return nil, err
			}
			return nil, fail(http.StatusBadGateway, "couldn't list the models: "+err.Error())
		}
		models := []provider.Model{}
		for _, m := range list {
			models = append(models, provider.Model{ID: m.ID, Name: m.Name})
		}
		return models, nil
	}
	models, err := provider.Models(r.Context(), p)
	if err != nil {
		if r.Context().Err() != nil {
			return nil, err
		}
		return nil, fail(http.StatusBadGateway, "couldn't list the models: "+err.Error())
	}
	return append([]provider.Model{}, models...), nil // never null
}
