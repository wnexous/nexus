package api

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nexus/internal/chatwoot"
	"nexus/internal/db"
)

// Inboxes of Chatwoot, of an account that is an integration of the kind
// chatwoot (see servers.go). Each has a robot, an agent bot that Nexus makes
// in the account, whose token and secret are never shown.

type chatwootView struct {
	Slug        string     `json:"slug"`
	Name        string     `json:"name"`
	Integration string     `json:"integration"` // the account
	InboxID     int64      `json:"inbox_id"`
	InboxName   string     `json:"inbox_name"`
	Channel     string     `json:"channel"`
	BotID       int64      `json:"bot_id"`
	BotName     string     `json:"bot_name"` // which customers see
	Enabled     bool       `json:"enabled"`
	LastEventAt *time.Time `json:"last_event_at"`
	LastError   string     `json:"last_error"`
}

func viewChatwoot(c db.Chatwoot) chatwootView {
	return chatwootView{c.Slug, c.Name, c.Integration, c.InboxID, c.InboxName, c.Channel, c.BotID, c.BotName, c.Enabled, c.LastEventAt, c.LastError}
}

func (s *Server) listChatwoots(_ http.ResponseWriter, r *http.Request) (any, error) {
	list, err := s.q.ListChatwoots(r.Context())
	views := []chatwootView{}
	for _, c := range list {
		views = append(views, viewChatwoot(c))
	}
	return views, err
}

// chatwootAccount is the account of an integration, with its administrator's
// token.
func (s *Server) chatwootAccount(ctx context.Context, slug string) (chatwoot.Client, error) {
	i, err := s.q.GetIntegration(ctx, slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return chatwoot.Client{}, fail(http.StatusNotFound, "there is no integration "+slug)
	} else if err != nil {
		return chatwoot.Client{}, err
	}
	if i.Kind != "chatwoot" {
		return chatwoot.Client{}, fail(http.StatusBadRequest, "the integration "+slug+" isn't an account of Chatwoot")
	}
	return chatwoot.Client{URL: i.Url, Account: i.AppID, Token: i.ApiKey}, nil
}

// chatwootFailed explains why Chatwoot didn't do something.
func chatwootFailed(err error) error {
	var mistake chatwoot.Mistake
	var refused *chatwoot.Refused
	switch {
	case errors.As(err, &mistake):
		return fail(http.StatusBadRequest, mistake.Error())
	case errors.As(err, &refused) && refused.Status == http.StatusUnauthorized:
		return fail(http.StatusBadGateway, "Chatwoot refused the access token")
	}
	return fail(http.StatusBadGateway, err.Error())
}

type chatwootInbox struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Channel string `json:"channel"`
	UsedBy  string `json:"used_by"` // its slug in Nexus, or ""
}

// chatwootInboxes are the inboxes of an account, to choose from.
func (s *Server) chatwootInboxes(_ http.ResponseWriter, r *http.Request) (any, error) {
	account, err := s.chatwootAccount(r.Context(), r.PathValue("slug"))
	if err != nil {
		return nil, err
	}
	inboxes, err := account.Inboxes(r.Context())
	if err != nil {
		return nil, chatwootFailed(err)
	}
	mine, err := s.q.ListChatwoots(r.Context())
	if err != nil {
		return nil, err
	}
	out := []chatwootInbox{}
	for _, i := range inboxes {
		one := chatwootInbox{ID: i.ID, Name: i.Name, Channel: strings.TrimPrefix(i.Channel, "Channel::")}
		for _, c := range mine {
			if c.Integration == r.PathValue("slug") && c.InboxID == i.ID {
				one.UsedBy = c.Slug
			}
		}
		out = append(out, one)
	}
	return out, nil
}

// chatwootHook is where an inbox's robot tells what happens.
func (s *Server) chatwootHook(slug string) (string, error) {
	public := strings.TrimRight(string(s.publicURL), "/")
	if public == "" {
		return "", fail(http.StatusConflict, "Chatwoot needs an address to call: set NEXUS_PUBLIC_URL on the server")
	}
	return public + "/hooks/chatwoot/" + slug, nil
}

// createChatwoot makes a robot in the account and puts it in the inbox. An
// inbox has one, so one that has another's is refused.
func (s *Server) createChatwoot(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Slug        string `json:"slug"`
		Name        string `json:"name"`
		Integration string `json:"integration"` // may be left out when there is one
		InboxID     int64  `json:"inbox_id"`
		BotName     string `json:"bot_name"` // the name if empty
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	in.Name = strings.TrimSpace(in.Name)
	in.BotName = cmp.Or(strings.TrimSpace(in.BotName), in.Name)
	if !slugPattern.MatchString(in.Slug) || in.Name == "" || in.InboxID == 0 {
		return nil, fail(http.StatusBadRequest, "slug, name and inbox_id are required: the slug has lowercase letters, digits, - and _")
	}
	if in.Integration == "" {
		list, err := s.q.ListIntegrations(r.Context())
		if err != nil {
			return nil, err
		}
		list = slices.DeleteFunc(list, func(i db.Integration) bool { return i.Kind != "chatwoot" })
		if len(list) != 1 {
			return nil, fail(http.StatusBadRequest, fmt.Sprintf("integration is required: the slug of the account, of %d", len(list)))
		}
		in.Integration = list[0].Slug
	}
	hook, err := s.chatwootHook(in.Slug)
	if err != nil {
		return nil, err
	}
	if _, err := s.q.GetChatwoot(r.Context(), in.Slug); err == nil {
		return nil, fail(http.StatusConflict, "there is already an inbox "+in.Slug)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	account, err := s.chatwootAccount(r.Context(), in.Integration)
	if err != nil {
		return nil, err
	}
	inboxes, err := account.Inboxes(r.Context())
	if err != nil {
		return nil, chatwootFailed(err)
	}
	at := slices.IndexFunc(inboxes, func(i chatwoot.Inbox) bool { return i.ID == in.InboxID })
	if at < 0 {
		return nil, fail(http.StatusBadRequest, fmt.Sprintf("the account has no inbox %d", in.InboxID))
	}
	if other, err := account.BotOf(r.Context(), in.InboxID); err != nil {
		return nil, chatwootFailed(err)
	} else if other != nil {
		return nil, fail(http.StatusConflict, fmt.Sprintf("the inbox already has the robot %q, and Chatwoot takes one for each: take it out there first", other.Name))
	}
	bot, err := account.CreateBot(r.Context(), in.BotName, hook)
	if err != nil {
		return nil, chatwootFailed(err)
	}
	undo := func() {
		if err := account.DeleteBot(context.WithoutCancel(r.Context()), bot.ID); err != nil {
			log.Printf("chatwoot %s: the robot %d stays in Chatwoot: %v", in.Slug, bot.ID, err)
		}
	}
	created, err := s.q.CreateChatwoot(r.Context(), db.CreateChatwootParams{
		Slug: in.Slug, Integration: in.Integration, Name: in.Name, InboxID: in.InboxID, InboxName: inboxes[at].Name,
		Channel: strings.TrimPrefix(inboxes[at].Channel, "Channel::"), BotID: bot.ID, BotName: in.BotName, BotToken: bot.Token, BotSecret: bot.Secret,
	})
	if err != nil {
		undo()
		return nil, err
	}
	if err := account.SetBot(r.Context(), in.InboxID, bot.ID); err != nil {
		s.q.DeleteChatwoot(context.WithoutCancel(r.Context()), in.Slug)
		undo()
		return nil, chatwootFailed(err)
	}
	return viewChatwoot(created), nil
}

// updateChatwoot changes its name, the robot's, and whether it is on: off,
// the robot leaves the inbox, whose new conversations go straight to the team.
func (s *Server) updateChatwoot(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Name    string `json:"name"`
		BotName string `json:"bot_name"`
		Enabled *bool  `json:"enabled"` // left out, it stays as it is
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	was, err := s.q.GetChatwoot(r.Context(), r.PathValue("slug"))
	if err != nil {
		return nil, err
	}
	in.Name = strings.TrimSpace(in.Name)
	in.BotName = cmp.Or(strings.TrimSpace(in.BotName), was.BotName)
	on := was.Enabled
	if in.Enabled != nil {
		on = *in.Enabled
	}
	if in.Name == "" {
		return nil, fail(http.StatusBadRequest, "name is required")
	}
	if in.BotName != was.BotName || on != was.Enabled {
		account, err := s.chatwootAccount(r.Context(), was.Integration)
		if err != nil {
			return nil, err
		}
		hook, err := s.chatwootHook(was.Slug)
		if err != nil {
			return nil, err
		}
		if err := account.UpdateBot(r.Context(), was.BotID, in.BotName, hook); err != nil {
			return nil, chatwootFailed(err)
		}
		if on != was.Enabled {
			bot := was.BotID
			if !on {
				bot = 0
			}
			if err := account.SetBot(r.Context(), was.InboxID, bot); err != nil {
				return nil, chatwootFailed(err)
			}
		}
	}
	saved, err := s.q.UpdateChatwoot(r.Context(), db.UpdateChatwootParams{Slug: was.Slug, Name: in.Name, BotName: in.BotName, Enabled: &on})
	return viewChatwoot(saved), err
}

// deleteChatwoot takes the inbox out of Nexus, and the robot, which only
// served it, out of Chatwoot. The inbox and its conversations stay.
func (s *Server) deleteChatwoot(_ http.ResponseWriter, r *http.Request) (any, error) {
	c, err := s.q.GetChatwoot(r.Context(), r.PathValue("slug"))
	if err != nil {
		return nil, err
	}
	s.dropBot(r.Context(), c)
	return nil, found(s.q.DeleteChatwoot(r.Context(), c.Slug))
}

// dropBot deletes an inbox's robot in Chatwoot. If it can't, the robot is left
// calling an address that no longer answers, and Chatwoot then gives every
// conversation to the team.
func (s *Server) dropBot(ctx context.Context, c db.Chatwoot) {
	account, err := s.chatwootAccount(ctx, c.Integration)
	if err == nil {
		err = account.DeleteBot(ctx, c.BotID)
	}
	if err != nil {
		log.Printf("chatwoot %s: the robot %d stays in Chatwoot: %v", c.Slug, c.BotID, err)
	}
}

// chatwootRoutes are what the call route takes, under the account. The token
// is an administrator's, who could do anything there, and those who write to
// the agents are strangers: so only what answering a customer needs, nothing
// that deletes, and not the inboxes, which come with their channels' keys.
var chatwootRoutes = map[string]*regexp.Regexp{
	"GET": regexp.MustCompile(`^/(conversations(/\d+(/(messages|labels|attachments))?|/meta|/search)?|contacts(/\d+(/(conversations|labels|notes))?|/search)?|` +
		`labels|canned_responses|teams(/\d+(/team_members)?)?|agents|custom_attribute_definitions)$`),
	"POST": regexp.MustCompile(`^/(conversations/filter|contacts/filter|conversations/\d+/(assignments|labels|toggle_priority|custom_attributes)|contacts/\d+/(labels|notes))$`),
	"PUT":  regexp.MustCompile(`^/contacts/\d+$`),
}

// callChatwoot calls the API of the account of an inbox.
func (s *Server) callChatwoot(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Method string          `json:"method"`
		Path   string          `json:"path"`
		Body   json.RawMessage `json:"body"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	in.Method = strings.ToUpper(cmp.Or(in.Method, "GET"))
	at, err := url.Parse(in.Path)
	if err != nil || at.IsAbs() || at.Host != "" || at.RawPath != "" || at.Fragment != "" {
		return nil, fail(http.StatusBadRequest, "path is a route under the account, like /conversations/12/messages")
	}
	if routes := chatwootRoutes[in.Method]; routes == nil || !routes.MatchString(at.Path) {
		return nil, fail(http.StatusBadRequest, fmt.Sprintf("%s %s isn't a call this makes: see the ones it does in GET /api/docs. To answer, hand over or close, create an event chatwoot.%s.send",
			in.Method, at.Path, r.PathValue("slug")))
	}
	c, err := s.q.GetChatwoot(r.Context(), r.PathValue("slug"))
	if err != nil {
		return nil, err
	}
	if !c.Enabled {
		return nil, fail(http.StatusConflict, "the inbox "+c.Slug+" is off")
	}
	account, err := s.chatwootAccount(r.Context(), c.Integration)
	if err != nil {
		return nil, err
	}
	contentType := ""
	if len(in.Body) > 0 && string(in.Body) != "null" {
		contentType = "application/json"
	} else {
		in.Body = nil
	}
	status, answer, err := account.Do(r.Context(), in.Method, at.RequestURI(), contentType, bytes.NewReader(in.Body))
	if err != nil {
		return nil, fail(http.StatusBadGateway, err.Error())
	}
	out := map[string]any{"status": status}
	if json.Valid(answer) {
		out["body"] = json.RawMessage(answer)
	} else {
		out["body"] = strings.ToValidUTF8(string(answer), "�")
	}
	return out, nil
}
