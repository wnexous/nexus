package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"nexus/internal/agent"
	"nexus/internal/db"
	"nexus/internal/webhook"
)

// API tokens use the API from elsewhere as a person: Authorization: Bearer
// <token>. Only their hash is kept, so a token is shown once.

const tokenPrefix = "nx_"

func (s *Server) listTokens(_ http.ResponseWriter, r *http.Request) (any, error) {
	return s.q.ListTokens(r.Context())
}

func (s *Server) createToken(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Name string `json:"name"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	// A token acts as a person, outside of any turn: a person says yes first.
	if err := s.asks(w, r, agent.Words{
		EN: "create an API token named " + named(in.Name) + ", which gives access to everything in Nexus",
		PT: "criar um token de API chamado " + named(in.Name) + ", que dá acesso a tudo no Nexus",
	}, in); err != nil {
		return nil, err
	}
	token := tokenPrefix + rand.Text()
	hash := sha256.Sum256([]byte(token))
	id, err := s.q.CreateToken(r.Context(), db.CreateTokenParams{Name: strings.TrimSpace(in.Name), TokenHash: hash[:]})
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": id, "token": token}, nil
}

func (s *Server) deleteToken(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return nil, fail(http.StatusNotFound, "not found")
	}
	return nil, found(s.q.DeleteToken(r.Context(), id))
}

// bearer reports whether the request has a valid API token.
func (s *Server) bearer(r *http.Request) (bool, error) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || !strings.HasPrefix(token, tokenPrefix) {
		return false, nil
	}
	hash := sha256.Sum256([]byte(strings.TrimSpace(token)))
	_, err := s.q.UseToken(r.Context(), hash[:])
	if err != nil {
		return false, err
	}
	return true, nil
}

func (s *Server) listWebhooks(_ http.ResponseWriter, r *http.Request) (any, error) {
	return s.q.ListWebhooks(r.Context())
}

type webhookInput struct {
	Name       string            `json:"name"`
	URL        string            `json:"url"`
	Headers    map[string]string `json:"headers"`     // sent with each event; on a change, "" keeps a value
	EventTypes []string          `json:"event_types"` // that it gets
}

// A header's name, as HTTP has them, and the ones it may not set: the request
// sets those itself.
var (
	headerName    = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")
	headersNotOwn = []string{"host", "content-length", "transfer-encoding", "connection"}
)

// webhookHeaders checks the headers of a webhook, and gives them as they are
// kept. A value left empty keeps what the webhook had, a header left out
// goes, and none given at all (null) keeps them all.
func webhookHeaders(in map[string]string, old json.RawMessage) (json.RawMessage, error) {
	if in == nil && old != nil {
		return old, nil
	}
	had := map[string]string{}
	if old != nil {
		json.Unmarshal(old, &had)
	}
	out := map[string]string{}
	for name, value := range in {
		name = strings.TrimSpace(name)
		if !headerName.MatchString(name) || slices.Contains(headersNotOwn, strings.ToLower(name)) {
			return nil, fail(http.StatusBadRequest, fmt.Sprintf("%q isn't a header it may send", name))
		}
		if strings.ContainsAny(value, "\r\n\x00") || len(value) > 4096 {
			return nil, fail(http.StatusBadRequest, "the value of "+name+" has a line break, or is over 4096 characters")
		}
		if value == "" {
			kept, ok := had[name]
			if !ok {
				return nil, fail(http.StatusBadRequest, "the header "+name+" has no value")
			}
			value = kept
		}
		out[name] = value
	}
	if len(out) > 20 {
		return nil, fail(http.StatusBadRequest, "at most 20 headers")
	}
	return json.Marshal(out)
}

func (s *Server) createWebhook(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Slug string `json:"slug"`
		webhookInput
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if err := s.asksInside(w, r, in.URL, agent.Words{
		EN: "create the webhook " + named(in.Slug),
		PT: "criar o webhook " + named(in.Slug),
	}, in); err != nil {
		return nil, err
	}
	headers, err := webhookHeaders(in.Headers, nil)
	if err != nil {
		return nil, err
	}
	return nil, s.inTx(r.Context(), func(q *db.Queries) error {
		err := q.CreateWebhook(r.Context(), db.CreateWebhookParams{Slug: in.Slug, Name: in.Name, Url: strings.TrimSpace(in.URL), Headers: headers})
		if err != nil {
			return err
		}
		if err := knownIn(r.Context(), q, in.EventTypes); err != nil {
			return err
		}
		return q.AddWebhookSubscriptions(r.Context(), db.AddWebhookSubscriptionsParams{Slug: in.Slug, EventTypes: in.EventTypes})
	})
}

func (s *Server) updateWebhook(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Enabled *bool `json:"enabled"` // left out, it stays as it is
		webhookInput
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	slug := r.PathValue("slug")
	if err := s.asksInside(w, r, in.URL, agent.Words{
		EN: "change the webhook " + named(slug),
		PT: "mudar o webhook " + named(slug),
	}, in); err != nil {
		return nil, err
	}
	return nil, s.inTx(r.Context(), func(q *db.Queries) error {
		old, err := q.GetWebhook(r.Context(), slug)
		if err != nil {
			return err
		}
		kept := old.Headers
		if strings.TrimSpace(in.URL) != old.Url {
			// To another address its headers go only as given again: kept
			// values would follow the webhook to wherever it now points.
			if in.Headers == nil && string(old.Headers) != "{}" && len(old.Headers) > 0 {
				return fail(http.StatusBadRequest, "the URL changed: give the headers again, with their values")
			}
			kept = nil
		}
		headers, err := webhookHeaders(in.Headers, kept)
		if err != nil {
			return err
		}
		err = found(q.UpdateWebhook(r.Context(), db.UpdateWebhookParams{
			Slug: slug, Name: in.Name, Url: strings.TrimSpace(in.URL), Enabled: in.Enabled, Headers: headers,
		}))
		if err != nil {
			return err
		}
		subscriptions := db.RemoveOtherWebhookSubscriptionsParams{Slug: slug, EventTypes: in.EventTypes}
		if err := q.RemoveOtherWebhookSubscriptions(r.Context(), subscriptions); err != nil {
			return err
		}
		if err := knownIn(r.Context(), q, in.EventTypes); err != nil {
			return err
		}
		return q.AddWebhookSubscriptions(r.Context(), db.AddWebhookSubscriptionsParams{Slug: slug, EventTypes: in.EventTypes})
	})
}

func (s *Server) deleteWebhook(_ http.ResponseWriter, r *http.Request) (any, error) {
	return nil, found(s.q.DeleteWebhook(r.Context(), r.PathValue("slug")))
}

// testWebhook sends a test event now, even if the webhook is off.
func (s *Server) testWebhook(_ http.ResponseWriter, r *http.Request) (any, error) {
	slug := r.PathValue("slug")
	w, err := s.q.GetWebhook(r.Context(), slug)
	if err != nil {
		return nil, err
	}
	status, err := webhook.Send(r.Context(), w, webhook.Event{
		ID: "test", Type: "test", Context: "Teste do Nexus.", Source: "user", CreatedAt: time.Now(),
	})
	out := map[string]any{"ok": err == nil, "status": status}
	var reason *string
	if err != nil {
		text := err.Error()
		reason = &text
		out["error"] = text
	}
	return out, s.q.WebhookTried(r.Context(), db.WebhookTriedParams{Slug: slug, Status: status, Error: reason})
}
