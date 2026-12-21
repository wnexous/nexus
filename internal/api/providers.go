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
		// SignInWith is whose account a person signs in to: ChatGPT or
		// Google; "" for a kind with a key.
		SignInWith string `json:"sign_in_with"`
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
		_, with := k.Keeper()
		kinds = append(kinds, kind{slug, k.Name, k.NeedKey(), auth, engines, k.SignIn, with})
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

// signedIn is a provider that is signed in to, and the kind of engine that
// keeps its sign-in in the motor, or why a route about a sign-in isn't for
// this provider.
func (s *Server) signedIn(r *http.Request) (db.Provider, string, error) {
	p, err := s.q.GetProvider(r.Context(), r.PathValue("slug"))
	keeper, _ := provider.Kinds[p.Kind].Keeper()
	switch {
	case err != nil:
		return p, "", err
	case keeper == "":
		return p, "", fail(http.StatusBadRequest, "a provider of kind "+p.Kind+" has a key, not a sign-in")
	case s.motor == nil:
		return p, "", fail(http.StatusBadRequest, "the sign-in is kept by "+engine.Kinds[keeper].Name+", in the motor, which isn't set up here: Nexus needs NEXUS_ENGINE_URL and the motor it names")
	}
	return p, keeper, nil
}

// startSignIn starts signing a provider's plan in: it answers the page of
// the plan's owner and the code to type there, which a person does. What
// proves the sign-in is kept by the engine made for the plan, in the motor,
// and never reaches Nexus.
func (s *Server) startSignIn(_ http.ResponseWriter, r *http.Request) (any, error) {
	p, keeper, err := s.signedIn(r)
	if err != nil {
		return nil, err
	}
	code, err := s.motor.SignIn(r.Context(), keeper, p.Slug)
	if err != nil {
		if r.Context().Err() != nil {
			return nil, err
		}
		return nil, fail(http.StatusBadGateway, "couldn't start the sign-in: "+err.Error())
	}
	return code, nil
}

// pasteCode gives a sign-in under way the code that the plan's owner's page
// ended on, for a plan whose sign-in goes that way (Google's): the person
// pastes it here. It answers whether the provider is signed in now.
func (s *Server) pasteCode(_ http.ResponseWriter, r *http.Request) (any, error) {
	p, keeper, err := s.signedIn(r)
	if err != nil {
		return nil, err
	}
	var in struct {
		Code string `json:"code"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if in.Code = strings.TrimSpace(in.Code); in.Code == "" {
		return nil, fail(http.StatusBadRequest, "code is required: the one the sign-in page ended on, or that page's address")
	}
	account, err := s.motor.PasteCode(r.Context(), keeper, p.Slug, in.Code)
	if err != nil {
		if r.Context().Err() != nil {
			return nil, err
		}
		return nil, fail(http.StatusBadGateway, "the sign-in didn't take the code: "+err.Error())
	}
	return account, s.keepSignIn(r, p, account.SignedIn)
}

// keepSignIn keeps whether a provider is signed in: one that is, is connected.
func (s *Server) keepSignIn(r *http.Request, p db.Provider, signedIn bool) error {
	s.askAgain(p.Slug)
	if !provider.Kinds[p.Kind].SignIn || signedIn == (p.ApiKey != nil) {
		return nil // or its engine runs on a token, whatever the account
	}
	var mark *string
	if signedIn {
		mark = new(provider.SignedIn)
	}
	return s.q.SetProviderKey(r.Context(), db.SetProviderKeyParams{Slug: p.Slug, ApiKey: mark})
}

// signInState tells whether a provider is signed in, as the motor says now,
// and keeps that: a provider that is signed in is connected.
func (s *Server) signInState(_ http.ResponseWriter, r *http.Request) (any, error) {
	p, keeper, err := s.signedIn(r)
	if err != nil {
		return nil, err
	}
	account, err := s.motor.Account(r.Context(), keeper, p.Slug)
	if err != nil {
		if r.Context().Err() != nil {
			return nil, err
		}
		return nil, fail(http.StatusBadGateway, "couldn't ask about the sign-in: "+err.Error())
	}
	return account, s.keepSignIn(r, p, account.SignedIn)
}

// signOut forgets the sign-in of a provider.
func (s *Server) signOut(_ http.ResponseWriter, r *http.Request) (any, error) {
	p, keeper, err := s.signedIn(r)
	if err != nil {
		return nil, err
	}
	if err := s.motor.SignOut(r.Context(), keeper, p.Slug); err != nil {
		if r.Context().Err() != nil {
			return nil, err
		}
		return nil, fail(http.StatusBadGateway, "couldn't sign out: "+err.Error())
	}
	s.askAgain(p.Slug)
	if !provider.Kinds[p.Kind].SignIn {
		return nil, nil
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
	if keeper, _ := provider.Kinds[was.Kind].Keeper(); err == nil && keeper != "" && s.motor != nil {
		// Its sign-in goes with it: what proves it is in the motor.
		if err := s.motor.SignOut(r.Context(), keeper, slug); err != nil {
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
	if k := provider.Kinds[p.Kind]; k.OpenAI || k.Google {
		// What an engine in the motor runs, as the motor asks it: for Codex,
		// the list its version carries, which is not what the account may
		// use (a model it may not use fails at the first turn); for
		// Antigravity, what the signed-in plan offers.
		kind := "codex"
		if k.Google {
			kind = "antigravity"
		}
		if s.motor == nil {
			return nil, fail(http.StatusBadGateway, "couldn't list the models: "+engine.Kinds[kind].Name+" isn't set up here (Nexus needs NEXUS_ENGINE_URL and the motor it names)")
		}
		list, err := s.motor.Models(r.Context(), kind, p.Slug)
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
