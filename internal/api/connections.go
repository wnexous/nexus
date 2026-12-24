package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"nexus/internal/agent"
	"nexus/internal/connection"
	"nexus/internal/connection/ssh"
	"nexus/internal/db"
	"nexus/internal/engine"
)

// Connections are listed and changed without their secrets, which only go
// in: a connection is never sent with its secret.

func (s *Server) listConnections(_ http.ResponseWriter, r *http.Request) (any, error) {
	return s.q.ListConnections(r.Context())
}

type connectionInput struct {
	Name   string          `json:"name"`
	Config json.RawMessage `json:"config"`
	Secret string          `json:"secret"`     // a password or private key; empty keeps the old one
	Agents []string        `json:"agents"`     // that may use it
	All    bool            `json:"all_agents"` // every agent may, the new ones too
}

func (s *Server) createConnection(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Slug string `json:"slug"`
		Kind string `json:"kind"`
		connectionInput
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	// An environment is where Nexus takes an agent's engine, with its
	// provider's key: one an agent points at a machine of its choosing
	// waits for a person.
	if err := s.asks(w, r, agent.Words{
		EN: "create the environment " + named(in.Slug) + " at " + named(hostOf(in.Config)),
		PT: "criar o ambiente " + named(in.Slug) + " em " + named(hostOf(in.Config)),
	}, in); err != nil {
		return nil, err
	}
	kind, ok := connection.Kinds[in.Kind]
	if !ok {
		return nil, fail(http.StatusBadRequest, "unknown kind of connection")
	}
	saved, err := kind.Setup(nil, in.Config, in.Secret)
	if err != nil {
		return nil, fail(http.StatusBadRequest, err.Error())
	}
	return nil, s.inTx(r.Context(), func(q *db.Queries) error {
		err := q.CreateConnection(r.Context(), db.CreateConnectionParams{
			Slug: in.Slug, Kind: in.Kind, Name: in.Name, Config: saved.Config, Info: saved.Info, Secret: saved.Secret,
			AllAgents: in.All,
		})
		if err != nil {
			return err
		}
		return q.AddConnectionAgents(r.Context(), db.AddConnectionAgentsParams{Slug: in.Slug, Agents: in.Agents})
	})
}

func (s *Server) updateConnection(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Enabled *bool `json:"enabled"` // left out, it stays as it is
		connectionInput
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	slug := r.PathValue("slug")
	if err := s.asks(w, r, agent.Words{
		EN: "change the environment " + named(slug) + " (" + named(hostOf(in.Config)) + ")",
		PT: "mudar o ambiente " + named(slug) + " (" + named(hostOf(in.Config)) + ")",
	}, in); err != nil {
		return nil, err
	}
	return nil, s.inTx(r.Context(), func(q *db.Queries) error {
		old, err := q.GetConnection(r.Context(), slug)
		if err != nil {
			return err
		}
		saved, err := connection.Kinds[old.Kind].Setup(&old, in.Config, in.Secret)
		if err != nil {
			return fail(http.StatusBadRequest, err.Error())
		}
		_, err = q.UpdateConnection(r.Context(), db.UpdateConnectionParams{
			Slug: slug, Name: in.Name, Enabled: in.Enabled, Config: saved.Config, Info: saved.Info, Secret: saved.Secret,
			AllAgents: in.All,
		})
		if err != nil {
			return err
		}
		agents := db.RemoveOtherConnectionAgentsParams{Slug: slug, Agents: in.Agents}
		if err := q.RemoveOtherConnectionAgents(r.Context(), agents); err != nil {
			return err
		}
		return q.AddConnectionAgents(r.Context(), db.AddConnectionAgentsParams{Slug: slug, Agents: in.Agents})
	})
}

func (s *Server) deleteConnection(_ http.ResponseWriter, r *http.Request) (any, error) {
	return nil, found(s.q.DeleteConnection(r.Context(), r.PathValue("slug")))
}

// testConnection connects, even if the connection is off.
func (s *Server) testConnection(_ http.ResponseWriter, r *http.Request) (any, error) {
	c, err := s.q.GetConnection(r.Context(), r.PathValue("slug"))
	if err != nil {
		return nil, err
	}
	result, info, err := connection.Kinds[c.Kind].Test(r.Context(), c)
	if info != nil {
		if err := s.q.SetConnectionInfo(r.Context(), db.SetConnectionInfoParams{Slug: c.Slug, Info: info}); err != nil {
			return nil, err
		}
	}
	if err != nil {
		if r.Context().Err() != nil {
			return nil, err
		}
		return map[string]any{"ok": false, "result": err.Error()}, nil
	}
	// What the engines that run inside an environment find there is part of
	// the answer: an agent on one of them can only work where it is installed.
	out := map[string]any{"ok": true, "result": result, "engines": s.enginesThere(r, c)}
	return out, nil
}

// engineThere is what an engine that runs inside an environment finds
// there: what it has, what it needs, and whether that is enough.
type engineThere struct {
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	Has   string `json:"has"`   // like "Claude Code 2.1.346"; "" if it isn't there
	Needs string `json:"needs"` // like "Claude Code 2.1.346", or newer
	OK    bool   `json:"ok"`
}

// enginesThere looks at an environment for what each such engine needs.
// Today that is one: the Claude Agent SDK, which runs Claude Code there.
func (s *Server) enginesThere(r *http.Request, c db.Connection) []engineThere {
	out := []engineThere{}
	if s.motor == nil {
		return out
	}
	m, err := s.motor.Health(r.Context())
	if err != nil {
		return out
	}
	there := engineThere{Kind: "claude", Name: engine.Kinds["claude"].Name, Needs: "Claude Code " + m.Claude}
	if v, err := ssh.Run(r.Context(), c, ssh.ClaudeCodeVersion()); err == nil {
		if have := strings.TrimSpace(v.Stdout); have != "" {
			there.Has, there.OK = "Claude Code "+have, ssh.AtLeast(have, m.Claude)
		}
	}
	return append(out, there)
}

// installEngine installs on an environment what an engine of a kind needs
// to run there, for an agent on it that works there. Nexus's own engine
// needs nothing: it runs in Nexus. The Claude Agent SDK needs Claude Code,
// of the version the motor carries: it is installed with Anthropic's own
// installer, for the user of the connection. It may be asked again: it then
// updates what is there. Nexus never does this by itself.
func (s *Server) installEngine(_ http.ResponseWriter, r *http.Request) (any, error) {
	c, err := s.q.GetConnection(r.Context(), r.PathValue("slug"))
	if err != nil {
		return nil, err
	}
	switch kind := r.PathValue("kind"); {
	case kind == "nexus":
		return nil, fail(http.StatusBadRequest, "an engine of kind nexus runs in Nexus: it needs nothing installed in an environment")
	case kind == "codex", kind == "opencode", kind == "antigravity":
		return nil, fail(http.StatusBadRequest, "an engine of kind "+kind+" runs in the motor: it needs nothing installed in an environment")
	case kind != "claude":
		return nil, fail(http.StatusBadRequest, "unknown kind of engine")
	case s.motor == nil:
		return nil, fail(http.StatusBadRequest, "the Claude Agent SDK isn't set up here, so no environment needs it")
	}
	m, err := s.motor.Health(r.Context())
	if err != nil {
		return nil, fail(http.StatusBadGateway, err.Error())
	}
	done, err := ssh.RunFor(r.Context(), c, ssh.InstallClaudeCode(m.Claude), 8*time.Minute)
	if done.Info != nil {
		if err := s.q.SetConnectionInfo(r.Context(), db.SetConnectionInfoParams{Slug: c.Slug, Info: done.Info}); err != nil {
			return nil, err
		}
	}
	if err != nil {
		if r.Context().Err() != nil {
			return nil, err
		}
		return map[string]any{"ok": false, "result": err.Error(), "engines": []engineThere{}}, nil
	}
	there := s.enginesThere(r, c)
	return map[string]any{
		"ok": len(there) > 0 && there[0].OK, "result": strings.TrimSpace(done.Stdout + done.Stderr), "engines": there,
	}, nil
}

// hostOf is the host a connection's config names, for the sentence a person
// reads; "" if it names none.
func hostOf(config json.RawMessage) string {
	var c struct {
		Host string `json:"host"`
	}
	json.Unmarshal(config, &c)
	return c.Host
}
