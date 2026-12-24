package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5"

	"nexus/internal/agent"
	"nexus/internal/caller"
	"nexus/internal/db"
	"nexus/internal/phone"
)

// The phones: real Androids, each a container on a server of the
// environments, that agents drive and people watch and touch. A phone's row
// is here; what it has, apps and logins, is in its container's volume.

// phoneAllowed tells whether the caller may use a phone: a person may use
// any that is on, an agent the ones it was given.
func (s *Server) phoneAllowed(r *http.Request, slug string) error {
	row, err := s.q.GetPhone(r.Context(), slug)
	if err != nil {
		return err
	}
	if !row.Enabled {
		return fail(http.StatusConflict, "this phone is off")
	}
	agent := caller.Agent(r.Context())
	if agent == "" {
		return nil
	}
	mine, err := s.q.AgentPhones(r.Context(), agent)
	if err != nil {
		return err
	}
	for _, p := range mine {
		if p.Slug == slug {
			return nil
		}
	}
	return fail(http.StatusForbidden, "this phone wasn't given to you: GET /api/phones shows each one's agents")
}

type phoneView struct {
	db.ListPhonesRow
	State phone.State `json:"state"`
}

func (s *Server) listPhones(_ http.ResponseWriter, r *http.Request) (any, error) {
	rows, err := s.q.ListPhones(r.Context())
	if err != nil {
		return nil, err
	}
	out := struct {
		Phones []phoneView `json:"phones"`
		Image  string      `json:"image"`  // the Android a new phone runs
		Memory string      `json:"memory"` // the most memory each takes
	}{Phones: make([]phoneView, len(rows)), Image: phone.Image, Memory: phone.Memory}
	for i, row := range rows {
		out.Phones[i] = phoneView{ListPhonesRow: row, State: s.phones.State(row.Slug)}
	}
	return out, nil
}

type phoneInput struct {
	Name        string   `json:"name"`
	Description string   `json:"description"` // for agents: what it is for, what is logged in
	Agents      []string `json:"agents"`      // that may use it
	All         bool     `json:"all_agents"`  // every agent may, the new ones too
}

func (s *Server) createPhone(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Slug        string `json:"slug"`
		Environment string `json:"environment"` // the SSH environment it runs on
		Width       int32  `json:"width"`       // of its screen, in pixels; 720 if 0
		Height      int32  `json:"height"`      // 1440 if 0
		DPI         int32  `json:"dpi"`         // 320 if 0
		phoneInput
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	c, err := s.q.GetConnection(r.Context(), in.Environment)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && c.Kind != "ssh") {
		return nil, fail(http.StatusBadRequest, "environment is the slug of an SSH environment: GET /api/connections lists them")
	} else if err != nil {
		return nil, err
	}
	if in.Width == 0 {
		in.Width = 720
	}
	if in.Height == 0 {
		in.Height = 1440
	}
	if in.DPI == 0 {
		in.DPI = 320
	}
	err = s.inTx(r.Context(), func(q *db.Queries) error {
		taken, err := q.PhonePorts(r.Context(), in.Environment)
		if err != nil {
			return err
		}
		err = q.CreatePhone(r.Context(), db.CreatePhoneParams{Slug: in.Slug, Name: in.Name, Description: in.Description, Environment: in.Environment,
			Port: phone.Port(taken), Width: in.Width, Height: in.Height, Dpi: in.DPI, AllAgents: in.All})
		if err != nil {
			return err
		}
		return q.AddPhoneAgents(r.Context(), db.AddPhoneAgentsParams{Slug: in.Slug, Agents: in.Agents})
	})
	if err == nil {
		s.phones.Changed(in.Slug)
	}
	return nil, err
}

func (s *Server) updatePhone(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Enabled *bool `json:"enabled"` // left out, it stays as it is
		phoneInput
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	slug := r.PathValue("slug")
	// A phone keeps the logins people made in it: who may use it is a
	// person's to change.
	if caller.Agent(r.Context()) != "" {
		list, err := s.q.ListPhones(r.Context())
		if err != nil {
			return nil, err
		}
		for _, p := range list {
			if p.Slug == slug && (p.AllAgents != in.All || !sameSet(p.Agents, in.Agents)) {
				if err := s.asks(w, r, agent.Words{
					EN: "change which agents use the phone " + named(slug),
					PT: "mudar quais agentes usam o celular " + named(slug),
				}, in); err != nil {
					return nil, err
				}
			}
		}
	}
	err := s.inTx(r.Context(), func(q *db.Queries) error {
		err := found(q.UpdatePhone(r.Context(), db.UpdatePhoneParams{Slug: slug, Name: in.Name, Description: in.Description, Enabled: in.Enabled, AllAgents: in.All}))
		if err != nil {
			return err
		}
		if err := q.RemoveOtherPhoneAgents(r.Context(), db.RemoveOtherPhoneAgentsParams{Slug: slug, Agents: in.Agents}); err != nil {
			return err
		}
		return q.AddPhoneAgents(r.Context(), db.AddPhoneAgentsParams{Slug: slug, Agents: in.Agents})
	})
	if err == nil && isFalse(in.Enabled) && s.phones.State(slug).Running {
		err = s.phones.Stop(r.Context(), slug, s.driver(r)) // off, it doesn't run
	}
	if err == nil {
		s.phones.Changed(slug)
	}
	return nil, err
}

// deletePhone deletes a phone and what it had: its apps and logins are lost.
func (s *Server) deletePhone(w http.ResponseWriter, r *http.Request) (any, error) {
	slug := r.PathValue("slug")
	if _, err := s.q.GetPhone(r.Context(), slug); err != nil {
		return nil, err
	}
	if err := s.asks(w, r, agent.Words{
		EN: "delete the phone " + named(slug) + ", with its apps and logins",
		PT: "apagar o celular " + named(slug) + ", com os apps e logins",
	}, struct{}{}); err != nil {
		return nil, err
	}
	if err := s.phones.Forget(r.Context(), slug); err != nil {
		return nil, err
	}
	err := found(s.q.DeletePhone(r.Context(), slug))
	if err == nil {
		s.phones.Drop(slug)
		s.phones.Changed(slug)
	}
	return nil, err
}

func (s *Server) startPhone(_ http.ResponseWriter, r *http.Request) (any, error) {
	slug := r.PathValue("slug")
	if err := s.phoneAllowed(r, slug); err != nil {
		return nil, err
	}
	if err := s.phones.Start(r.Context(), slug, s.driver(r)); err != nil {
		return nil, err
	}
	return s.phones.State(slug), nil
}

// takePhone makes the person the driver of a phone; givePhone ends it, and
// tells the agent that waits.
func (s *Server) takePhone(_ http.ResponseWriter, r *http.Request) (any, error) {
	return s.handPhone(r, s.phones.Take)
}

func (s *Server) givePhone(_ http.ResponseWriter, r *http.Request) (any, error) {
	return s.handPhone(r, s.phones.Give)
}

func (s *Server) handPhone(r *http.Request, do func(who, slug string)) (any, error) {
	if caller.Agent(r.Context()) != "" {
		return nil, fail(http.StatusForbidden, "only a person does this")
	}
	slug := r.PathValue("slug")
	if err := s.phoneAllowed(r, slug); err != nil {
		return nil, err
	}
	if state := s.phones.State(slug); !state.Running || state.Booting {
		return nil, fail(http.StatusConflict, "the phone is stopped")
	}
	do(s.driver(r), slug)
	return s.phones.State(slug), nil
}

func (s *Server) stopPhone(_ http.ResponseWriter, r *http.Request) (any, error) {
	slug := r.PathValue("slug")
	if err := s.phoneAllowed(r, slug); err != nil {
		return nil, err
	}
	return nil, s.phones.Stop(r.Context(), slug, s.driver(r))
}

// actPhone does in a phone what the agents' tools do, and answers with the
// same text: the screen as it is then.
func (s *Server) actPhone(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in phone.Action
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if !slices.Contains(phone.Kinds, in.Kind) {
		return nil, fail(http.StatusBadRequest, "action is "+strings.Join(phone.Kinds, ", "))
	}
	slug := r.PathValue("slug")
	if err := s.phoneAllowed(r, slug); err != nil {
		return nil, err
	}
	if in.Kind == "install" && in.File != "" {
		f, err := s.filesFor(r).Media(r.Context(), in.File)
		if err != nil {
			return nil, err
		}
		in.Content = f.Content
	}
	text, err := s.phones.Act(r.Context(), s.driver(r), slug, in)
	if err != nil {
		return nil, err
	}
	return map[string]string{"text": text}, nil
}

func (s *Server) phoneScreenshot(w http.ResponseWriter, r *http.Request) (any, error) {
	slug := r.PathValue("slug")
	if err := s.phoneAllowed(r, slug); err != nil {
		return nil, err
	}
	if !s.phones.State(slug).Running {
		return nil, fail(http.StatusConflict, "the phone is stopped")
	}
	shot, err := s.phones.Screenshot(r.Context(), slug, s.driver(r))
	if err != nil {
		return nil, err
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(shot)
	return nil, errWritten
}

// livePhone shows a phone as it is: pictures and its state go down, and what
// the person does on the picture comes up. Binary messages are frames of its
// video, for who asks with ?video=1, or PNGs; text ones are JSON.
func (s *Server) livePhone(w http.ResponseWriter, r *http.Request) {
	refuse := func(err error) {
		handle(func(http.ResponseWriter, *http.Request) (any, error) { return nil, err })(w, r)
	}
	slug := r.PathValue("slug")
	if err := s.phoneAllowed(r, slug); err != nil {
		refuse(err)
		return
	}
	me := s.driver(r)
	viewer, err := s.phones.Watch(r.Context(), me, slug, r.URL.Query().Get("video") == "1")
	if err != nil {
		refuse(err)
		return
	}
	defer s.phones.Unwatch(slug, viewer)
	conn, err := websocket.Accept(w, r, nil) // refuses other origins
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(1 << 16)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	problems := make(chan string, 4)
	go func() {
		defer cancel()
		for {
			_, raw, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var in phone.Input
			if json.Unmarshal(raw, &in) != nil {
				continue
			}
			if err := s.phones.Input(ctx, me, slug, in); err != nil {
				if ctx.Err() != nil {
					return
				}
				select {
				case problems <- explain(err).message:
				default:
				}
			}
		}
	}()
	check := time.NewTicker(checkEvery)
	defer check.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case problem := <-problems:
			message, _ := json.Marshal(map[string]string{"error": problem})
			err = limit(ctx, func(ctx context.Context) error { return conn.Write(ctx, websocket.MessageText, message) })
		case <-viewer.Wake:
			frames, state, ended := viewer.Next()
			if state != nil {
				err = limit(ctx, func(ctx context.Context) error { return conn.Write(ctx, websocket.MessageText, state) })
			}
			for _, frame := range frames {
				if err == nil {
					err = limit(ctx, func(ctx context.Context) error { return conn.Write(ctx, websocket.MessageBinary, frame) })
				}
			}
			if ended {
				conn.Close(websocket.StatusGoingAway, "the phone stopped")
				return
			}
		case <-check.C:
			err = limit(ctx, func(ctx context.Context) error {
				if ok, _ := s.bearer(r); ok {
					return nil
				}
				_, err := s.q.UserBySession(ctx, sessionHash(r))
				return err
			})
			if errors.Is(err, pgx.ErrNoRows) {
				conn.Close(websocket.StatusPolicyViolation, "logged out")
			} else if err == nil {
				err = limit(ctx, conn.Ping)
			}
		}
		if err != nil {
			return
		}
	}
}
