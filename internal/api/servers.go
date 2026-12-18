package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nexus/internal/agent"
	"nexus/internal/db"
	"nexus/internal/whatsapp"
)

// Integrations: outside servers Nexus is joined to, as many of each kind as
// are wanted, each added and removed by itself. Their only kind for now is
// evolution, an Evolution Go server whose instances are WhatsApp numbers.
// The key is never shown.

var integrationKinds = []string{"evolution"}

type integrationView struct {
	Slug      string    `json:"slug"`
	Kind      string    `json:"kind"`
	Name      string    `json:"name"`
	URL       string    `json:"url"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func viewIntegration(i db.Integration) integrationView {
	return integrationView{i.Slug, i.Kind, i.Name, i.Url, i.CreatedAt, i.UpdatedAt}
}

func (s *Server) listIntegrations(_ http.ResponseWriter, r *http.Request) (any, error) {
	list, err := s.q.ListIntegrations(r.Context())
	views := []integrationView{}
	for _, i := range list {
		views = append(views, viewIntegration(i))
	}
	return views, err
}

type integrationInput struct {
	Slug   string `json:"slug"`
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	URL    string `json:"url"`
	APIKey string `json:"api_key"` // on a change, empty keeps the old one
}

// checkServer says whether the server answers to the key, as its kind wants.
func checkServer(ctx context.Context, in integrationInput) error {
	if !strings.HasPrefix(in.URL, "http://") && !strings.HasPrefix(in.URL, "https://") {
		return fail(http.StatusBadRequest, "url starts with http:// or https://")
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
	if err := checkServer(r.Context(), in); err != nil {
		return nil, err
	}
	created, err := s.q.CreateIntegration(r.Context(), db.CreateIntegrationParams{Slug: in.Slug, Kind: in.Kind, Name: in.Name, Url: in.URL, ApiKey: in.APIKey})
	return viewIntegration(created), err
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
	if in.APIKey == "" {
		if in.URL != old.Url {
			return nil, fail(http.StatusBadRequest, "the url changed: give the api_key again")
		}
		in.APIKey = old.ApiKey
	}
	if in.URL != old.Url || in.APIKey != old.ApiKey {
		if err := checkServer(r.Context(), in); err != nil {
			return nil, err
		}
	}
	saved, err := s.q.UpdateIntegration(r.Context(), db.UpdateIntegrationParams{Slug: old.Slug, Name: in.Name, Url: in.URL, ApiKey: in.APIKey})
	return viewIntegration(saved), err
}

// deleteIntegration takes it out of Nexus, with its numbers. On the server,
// everything stays as it is.
func (s *Server) deleteIntegration(_ http.ResponseWriter, r *http.Request) (any, error) {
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
