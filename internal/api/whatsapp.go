package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"nexus/internal/db"
	"nexus/internal/whatsapp"
)

// WhatsApp numbers, instances that already exist in an Evolution Go server,
// an integration (see integrations.go). The instances' tokens are never
// shown: the routes use them.

// fetchEventMedia fetches again the media of a WhatsApp message whose event
// has none in the files.
func (s *Server) fetchEventMedia(_ http.ResponseWriter, r *http.Request) (any, error) {
	about, err := (&whatsapp.Runner{Pool: s.pool, Files: s.files.Store}).Refetch(r.Context(), r.PathValue("id"))
	if errors.Is(err, whatsapp.ErrMedia) {
		return nil, fail(http.StatusBadGateway, err.Error())
	}
	return about, err
}

// evolutionFailed explains a failure of the Evolution Go server.
func evolutionFailed(err error) error {
	var e *whatsapp.Error
	if errors.As(err, &e) {
		return fail(http.StatusBadGateway, e.Error())
	}
	return fail(http.StatusBadGateway, "Evolution Go: "+err.Error())
}

type instanceView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Connected bool   `json:"connected"`
	Phone     string `json:"phone"`
	Events    string `json:"events"`    // the categories it sends
	WebSocket bool   `json:"websocket"` // whether it sends on WebSockets
	Webhook   bool   `json:"webhook"`   // whether it has one, for another system
	UsedBy    string `json:"used_by"`   // the slug of its number in Nexus, if any
}

// listInstances lists the instances of an integration's server, without
// their tokens.
func (s *Server) listInstances(_ http.ResponseWriter, r *http.Request) (any, error) {
	e, err := s.evolution(r.Context(), r.PathValue("slug"))
	if err != nil {
		return nil, err
	}
	all, err := e.Instances(r.Context())
	if err != nil {
		return nil, evolutionFailed(err)
	}
	numbers, err := s.q.ListWhatsapps(r.Context())
	if err != nil {
		return nil, err
	}
	views := []instanceView{}
	for _, i := range all {
		v := instanceView{ID: i.ID, Name: i.Name, Connected: i.Connected, Phone: i.Phone(), Events: i.Events,
			WebSocket: i.WebSocketEnable == "enabled" || i.WebSocketEnable == "true", Webhook: i.Webhook != "" && i.Webhook != "disabled"}
		for _, w := range numbers {
			if w.InstanceID == i.ID && w.Integration == r.PathValue("slug") {
				v.UsedBy = w.Slug
			}
		}
		views = append(views, v)
	}
	return views, nil
}

type whatsappView struct {
	Slug        string     `json:"slug"`
	Name        string     `json:"name"`
	Integration string     `json:"integration"` // the server it is on
	Kinds       []string   `json:"kinds"`
	Enabled     bool       `json:"enabled"`
	Connected   bool       `json:"connected"`
	Listening   bool       `json:"listening"`
	Phone       string     `json:"phone"`
	LastEventAt *time.Time `json:"last_event_at"`
	LastError   string     `json:"last_error"`
	InstanceID  string     `json:"instance_id"`
}

func viewWhatsapp(w db.Whatsapp) whatsappView {
	return whatsappView{w.Slug, w.Name, w.Integration, w.Kinds, w.Enabled, w.Connected, w.Listening, w.Phone, w.LastEventAt, w.LastError, w.InstanceID}
}

func (s *Server) listWhatsapps(_ http.ResponseWriter, r *http.Request) (any, error) {
	list, err := s.q.ListWhatsapps(r.Context())
	views := []whatsappView{}
	for _, w := range list {
		views = append(views, viewWhatsapp(w))
	}
	return map[string]any{"numbers": views, "kinds": whatsapp.Kinds, "default_kinds": whatsapp.DefaultKinds}, err
}

func checkKinds(kinds []string) error {
	for _, k := range kinds {
		if !slices.Contains(whatsapp.Kinds, k) {
			return fail(http.StatusBadRequest, fmt.Sprintf("unknown kind %q: they are %s", k, strings.Join(whatsapp.Kinds, ", ")))
		}
	}
	return nil
}

var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// createWhatsapp adds an instance of the server as a number. Nexus turns on
// its events on the WebSocket next, keeping what it had.
func (s *Server) createWhatsapp(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Slug        string    `json:"slug"`
		Name        string    `json:"name"`
		Integration string    `json:"integration"` // the server; may be left out when there is one
		Instance    string    `json:"instance"`    // its id or name
		Kinds       *[]string `json:"kinds"`       // null for the default ones
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	kinds := whatsapp.DefaultKinds
	if in.Kinds != nil {
		kinds = *in.Kinds
	}
	if err := checkKinds(kinds); err != nil {
		return nil, err
	}
	if !slugPattern.MatchString(in.Slug) || strings.TrimSpace(in.Name) == "" {
		return nil, fail(http.StatusBadRequest, "slug and name are required: the slug has lowercase letters, digits, - and _")
	}
	if in.Integration == "" {
		list, err := s.q.ListIntegrations(r.Context())
		if err != nil {
			return nil, err
		}
		list = slices.DeleteFunc(list, func(i db.Integration) bool { return i.Kind != "evolution" })
		if len(list) != 1 {
			return nil, fail(http.StatusBadRequest, fmt.Sprintf("integration is required: the slug of the Evolution Go server, of %d", len(list)))
		}
		in.Integration = list[0].Slug
	}
	e, err := s.evolution(r.Context(), in.Integration)
	if err != nil {
		return nil, err
	}
	all, err := e.Instances(r.Context())
	if err != nil {
		return nil, evolutionFailed(err)
	}
	i := slices.IndexFunc(all, func(i whatsapp.Instance) bool { return i.ID == in.Instance || i.Name == in.Instance })
	if i < 0 {
		return nil, fail(http.StatusBadRequest, fmt.Sprintf("there is no instance %q in Evolution Go", in.Instance))
	}
	created, err := s.q.CreateWhatsapp(r.Context(), db.CreateWhatsappParams{
		Slug: in.Slug, Name: strings.TrimSpace(in.Name), Integration: in.Integration, InstanceID: all[i].ID, Token: all[i].Token, Kinds: kinds,
	})
	return viewWhatsapp(created), err
}

func (s *Server) updateWhatsapp(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Name    string   `json:"name"`
		Kinds   []string `json:"kinds"`
		Enabled *bool    `json:"enabled"` // left out, it stays as it is
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if in.Kinds == nil {
		in.Kinds = []string{}
	}
	if err := checkKinds(in.Kinds); err != nil {
		return nil, err
	}
	w, err := s.q.UpdateWhatsapp(r.Context(), db.UpdateWhatsappParams{
		Slug: r.PathValue("slug"), Name: strings.TrimSpace(in.Name), Kinds: in.Kinds, Enabled: in.Enabled,
	})
	return viewWhatsapp(w), err
}

// deleteWhatsapp only removes the number from Nexus: the instance stays.
func (s *Server) deleteWhatsapp(_ http.ResponseWriter, r *http.Request) (any, error) {
	return nil, found(s.q.DeleteWhatsapp(r.Context(), r.PathValue("slug")))
}

// number is a number and its server, for the routes of a number.
func (s *Server) number(r *http.Request) (db.Whatsapp, whatsapp.Evolution, error) {
	w, err := s.q.GetWhatsapp(r.Context(), r.PathValue("slug"))
	if err != nil {
		return w, whatsapp.Evolution{}, err
	}
	e, err := s.evolution(r.Context(), w.Integration)
	return w, e, err
}

func (s *Server) whatsappStatus(_ http.ResponseWriter, r *http.Request) (any, error) {
	w, e, err := s.number(r)
	if err != nil {
		return nil, err
	}
	status, err := e.Status(r.Context(), w.Token)
	if err != nil {
		return nil, evolutionFailed(err)
	}
	return status, nil
}

// whatsappGroups are the groups the number is in, without who is in each:
// that is most of what Evolution Go says of them.
func (s *Server) whatsappGroups(_ http.ResponseWriter, r *http.Request) (any, error) {
	w, e, err := s.number(r)
	if err != nil {
		return nil, err
	}
	groups, err := e.Groups(r.Context(), w.Token)
	if err != nil {
		return nil, evolutionFailed(err)
	}
	return map[string]any{"groups": groups}, nil
}

// whatsappCall calls any route of Evolution Go as the number: all it does is
// there.
func (s *Server) whatsappCall(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Method string          `json:"method"`
		Path   string          `json:"path"`
		Body   json.RawMessage `json:"body"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	in.Method = strings.ToUpper(in.Method)
	if !slices.Contains([]string{"GET", "POST", "PUT", "DELETE"}, in.Method) {
		return nil, fail(http.StatusBadRequest, "method is GET, POST, PUT or DELETE")
	}
	if !strings.HasPrefix(in.Path, "/") || strings.Contains(in.Path, "..") || strings.Contains(in.Path, "//") {
		return nil, fail(http.StatusBadRequest, "path is like /send/text")
	}
	w, e, err := s.number(r)
	if err != nil {
		return nil, err
	}
	status, answer, err := e.Do(r.Context(), in.Method, in.Path, w.Token, in.Body)
	if err != nil {
		return nil, evolutionFailed(err)
	}
	var body any = json.RawMessage(answer)
	if !json.Valid(answer) {
		body = string(answer)
	}
	return map[string]any{"status": status, "body": body}, nil
}
