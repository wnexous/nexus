package api

import (
	"cmp"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"nexus/internal/db"
	"nexus/internal/engine"
	"nexus/internal/engine/claude"
)

// Engines are what makes agents think: each is a kind of loop on a model of
// a provider, and agents are connected to one.

func (s *Server) listEngineKinds(_ http.ResponseWriter, r *http.Request) (any, error) {
	type kind struct {
		Kind      string   `json:"kind"`
		Name      string   `json:"name"`
		Providers []string `json:"providers"` // the kinds of provider it runs on
		// Ready tells whether an engine of the kind can run here now, and
		// Note what it runs on, or why it can't.
		Ready bool   `json:"ready"`
		Note  string `json:"note"`
		// Installs is what an engine of the kind needs installed in the
		// environment of an agent that works in one, like "Claude Code
		// 2.1.346"; "" for a kind that runs in Nexus and needs nothing there.
		Installs string `json:"installs"`
	}
	kinds := []kind{}
	for slug, k := range engine.Kinds {
		ready, note, installs := true, "", ""
		if engine.InMotor(slug) {
			var v claude.Versions
			ready, note, v = s.motorState(r)
			switch {
			case !ready:
			case v.Errors[slug] != "":
				ready, note = false, "it doesn't load in the motor, which carries the newest of it: "+v.Errors[slug]
			case slug == "claude":
				note, installs = "Agent SDK "+v.SDK+", Claude Code "+v.Claude, "Claude Code "+v.Claude
			case slug == "codex" && v.Codex != "":
				note = "Codex " + v.Codex
			case slug == "opencode" && v.OpenCode != "":
				note = "OpenCode " + v.OpenCode
			case slug == "antigravity" && v.Antigravity != "":
				note = "Antigravity CLI " + v.Antigravity
			default:
				ready, note = false, "the motor here is from before it had "+k.Name+": deploy it again (deploy/motor)"
			}
		}
		kinds = append(kinds, kind{slug, k.Name, engine.Providers(slug), ready, note, installs})
	}
	slices.SortFunc(kinds, func(a, b kind) int { return cmp.Compare(a.Name, b.Name) })
	return kinds, nil
}

// motorState tells whether the motor answers, and what it is made of, or
// why not.
func (s *Server) motorState(r *http.Request) (ready bool, note string, v claude.Versions) {
	if s.motor == nil {
		return false, "not set up here: Nexus needs NEXUS_ENGINE_URL and the motor it names (deploy/motor)", v
	}
	v, err := s.motor.Health(r.Context())
	if err != nil {
		return false, err.Error(), v
	}
	return true, "", v
}

func (s *Server) listEngines(_ http.ResponseWriter, r *http.Request) (any, error) {
	return s.q.ListEngines(r.Context())
}

type engineInput struct {
	Name         string `json:"name"`
	ProviderSlug string `json:"provider_slug"`
	Model        string `json:"model"`
	Effort       string `json:"effort"`
	SummaryAt    int32  `json:"summary_at"` // tokens of a conversation when it is summed up; 0 for Nexus's own number
	// Instructions are what the engine is told before anything, in the place
	// of its maker's own; "" keeps the maker's.
	Instructions string `json:"instructions"`
}

const maxInstructions = 50_000 // characters of an engine's instructions

// check refuses what an engine of a kind can't be, in words that say what it can.
func (in engineInput) check(r *http.Request, q *db.Queries, kind string) error {
	if at := in.SummaryAt; at != 0 && (at < 20_000 || at > 2_000_000) {
		return fail(http.StatusBadRequest, "summary_at is 0, for Nexus's own number, or from 20000 to 2000000 tokens")
	}
	if strings.TrimSpace(in.Model) == "" {
		return fail(http.StatusBadRequest, "model is required")
	}
	if utf8.RuneCountInString(in.Instructions) > maxInstructions {
		return fail(http.StatusBadRequest, fmt.Sprintf("instructions take up to %d characters", maxInstructions))
	}
	if engine.InMotor(kind) && in.SummaryAt != 0 {
		return fail(http.StatusBadRequest, "summary_at is for engines of kind nexus: "+engine.Kinds[kind].Name+" sums a conversation up by itself")
	}
	if in.ProviderSlug == "" {
		return nil // unplugged: its agents wait until it has one
	}
	p, err := q.GetProvider(r.Context(), in.ProviderSlug)
	if err != nil {
		return fail(http.StatusBadRequest, "there is no provider "+in.ProviderSlug)
	}
	if err := engine.Check(kind, p.Kind); err != nil {
		return fail(http.StatusBadRequest, err.Error())
	}
	return nil
}

func (s *Server) createEngine(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Slug string `json:"slug"`
		Kind string `json:"kind"`
		engineInput
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if in.ProviderSlug == "" {
		return nil, fail(http.StatusBadRequest, "provider_slug is required: an engine starts plugged into a provider")
	}
	if err := in.check(r, s.q, in.Kind); err != nil {
		return nil, err
	}
	if engine.InMotor(in.Kind) && s.motor == nil {
		return nil, fail(http.StatusBadRequest, engine.Kinds[in.Kind].Name+" isn't set up here: Nexus needs NEXUS_ENGINE_URL and the motor it names")
	}
	return s.q.CreateEngine(r.Context(), db.CreateEngineParams{
		Slug: in.Slug, Kind: in.Kind, Name: in.Name, ProviderSlug: in.ProviderSlug, Model: strings.TrimSpace(in.Model),
		Effort: strings.TrimSpace(in.Effort), SummaryAt: in.SummaryAt, Instructions: strings.TrimSpace(in.Instructions),
	})
}

// updateEngine changes an engine for every agent on it, from each one's next
// turn; a turn that waits for the provider it had goes on now, with the new.
func (s *Server) updateEngine(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in engineInput
	if err := read(r, &in); err != nil {
		return nil, err
	}
	slug := r.PathValue("slug")
	var out db.Engine
	moved := false // to another provider or model
	err := s.inTx(r.Context(), func(q *db.Queries) error {
		was, err := q.GetEngine(r.Context(), slug)
		if err != nil {
			return err
		}
		if err := in.check(r, q, was.Kind); err != nil {
			return err
		}
		moved = orEmpty(was.ProviderSlug) != in.ProviderSlug || was.Model != strings.TrimSpace(in.Model)
		out, err = q.UpdateEngine(r.Context(), db.UpdateEngineParams{
			Slug: slug, Name: in.Name, ProviderSlug: in.ProviderSlug, Model: strings.TrimSpace(in.Model),
			Effort: strings.TrimSpace(in.Effort), SummaryAt: in.SummaryAt, Instructions: strings.TrimSpace(in.Instructions),
		})
		return err
	})
	if err == nil && moved {
		s.hurry(r, slug)
	}
	return out, err
}

// hurry takes up the turns that wait for a provider, of the agents of an
// engine that now has another.
func (s *Server) hurry(r *http.Request, engine string) {
	agents, err := s.q.HurryEngineTurns(r.Context(), engine)
	if err != nil {
		log.Printf("engine %s: taking up the turns that wait: %v", engine, err)
		return
	}
	for _, a := range agents {
		if err := s.q.WakeAgents(r.Context(), a); err != nil {
			log.Printf("agent %s: waking it: %v", a, err)
		}
	}
}

// deleteEngine takes an engine away. The agents on it are unplugged: they
// wait, with what comes for them, until they are on another engine.
func (s *Server) deleteEngine(_ http.ResponseWriter, r *http.Request) (any, error) {
	return nil, found(s.q.DeleteEngine(r.Context(), r.PathValue("slug")))
}
