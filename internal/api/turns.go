package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nexus/internal/agent"
	"nexus/internal/caller"
	"nexus/internal/db"
)

const (
	turnsPerPage    = 30
	messagesPerPage = 200
)

// who names the caller, for what is done in someone's name.
func (s *Server) who(r *http.Request) string {
	if agent := caller.Agent(r.Context()); agent != "" {
		return "agent " + agent
	}
	if user, err := s.q.UserBySession(r.Context(), sessionHash(r)); err == nil {
		return user.Name
	}
	return "an API token"
}

// agentView is an agent with its open turn, or else its last one, and the
// commands it left running on servers.
type agentView struct {
	db.ListAgentsRow
	Turn *db.Turn  `json:"turn"`
	Jobs []jobView `json:"jobs"`
	Wake *wakeView `json:"wake"` // the wake-up it set for itself, if any
	// Preamble is what Nexus says in front of its rules, by what it was granted.
	Preamble string `json:"preamble"`
	// Said is what it wrote as text in its open turn, the last lines, the
	// oldest first: what it says while it works.
	Said []saidView `json:"said"`
}

// saidView is a line an agent wrote while it worked.
type saidView struct {
	At   time.Time `json:"at"`
	Text string    `json:"text"`
}

const (
	saidLines = 4   // of an open turn, that a listing of the agents has
	saidChars = 600 // of each
)

// wakeView is when an agent asked to be called again, and its note.
type wakeView struct {
	At        time.Time `json:"at"`
	Note      string    `json:"note"`
	CreatedAt time.Time `json:"created_at"`
}

// jobView is a command that runs on a server by itself.
type jobView struct {
	ID         string    `json:"id"`
	Connection string    `json:"connection"`
	Command    string    `json:"command"`
	LastLine   *string   `json:"last_line"` // the last it wrote, when last looked at
	StartedAt  time.Time `json:"started_at"`
}

func (s *Server) listAgents(_ http.ResponseWriter, r *http.Request) (any, error) {
	agents, err := s.q.ListAgents(r.Context())
	if err != nil {
		return nil, err
	}
	turns, err := s.q.LastTurns(r.Context())
	if err != nil {
		return nil, err
	}
	last := map[string]*db.Turn{}
	for i := range turns {
		last[turns[i].AgentSlug] = &turns[i]
	}
	running, err := s.q.RunningJobs(r.Context())
	if err != nil {
		return nil, err
	}
	jobs := map[string][]jobView{}
	for _, j := range running {
		jobs[j.AgentSlug] = append(jobs[j.AgentSlug], jobView{j.ID, j.Connection, j.Command, j.LastLine, j.StartedAt})
	}
	set, err := s.q.ListWakes(r.Context())
	if err != nil {
		return nil, err
	}
	wakes := map[string]*wakeView{}
	for _, w := range set {
		wakes[w.AgentSlug] = &wakeView{w.At, w.Note, w.CreatedAt}
	}
	out := make([]agentView, len(agents))
	for i, a := range agents {
		preamble, err := agent.PreambleOf(r.Context(), s.q, a.Slug, s.browsers != nil)
		if err != nil {
			return nil, err
		}
		out[i] = agentView{a, last[a.Slug], jobs[a.Slug], wakes[a.Slug], preamble, []saidView{}}
		if out[i].Jobs == nil {
			out[i].Jobs = []jobView{}
		}
		if t := last[a.Slug]; t != nil && (t.Status == "running" || t.Status == "waiting") {
			said, err := s.q.TurnSaid(r.Context(), db.TurnSaidParams{TurnID: t.ID, MaxLines: saidLines})
			if err != nil {
				return nil, err
			}
			for _, line := range slices.Backward(said) {
				text := strings.TrimSpace(line.Text)
				if r := []rune(text); len(r) > saidChars {
					text = string(r[:saidChars]) + "…"
				}
				out[i].Said = append(out[i].Said, saidView{line.CreatedAt, text})
			}
		}
	}
	return out, nil
}

// getAgent is one agent, as the list has it.
func (s *Server) getAgent(w http.ResponseWriter, r *http.Request) (any, error) {
	all, err := s.listAgents(w, r)
	if err != nil {
		return nil, err
	}
	for _, a := range all.([]agentView) {
		if a.Slug == r.PathValue("slug") {
			return a, nil
		}
	}
	return nil, pgx.ErrNoRows
}

func (s *Server) listTurns(_ http.ResponseWriter, r *http.Request) (any, error) {
	return s.q.AgentTurns(r.Context(), db.AgentTurnsParams{Agent: r.PathValue("slug"), MaxTurns: turnsPerPage})
}

// turnMessage is one message of a turn's journal.
type turnMessage struct {
	At           string          `json:"at"` // where it is: "<session>:<seq>", to ask for what comes after
	CreatedAt    time.Time       `json:"created_at"`
	TookMs       *int32          `json:"took_ms,omitempty"`
	TokensIn     *int32          `json:"tokens_in,omitempty"`
	TokensOut    *int32          `json:"tokens_out,omitempty"`
	TokensCached *int32          `json:"tokens_cached,omitempty"`
	Message      json.RawMessage `json:"message"`
}

func (s *Server) turnMessages(_ http.ResponseWriter, r *http.Request) (any, error) {
	turn, err := s.q.GetTurn(r.Context(), r.PathValue("id"))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fail(http.StatusNotFound, "there is no such turn")
	} else if err != nil {
		return nil, err
	}
	var session int64
	var seq int
	if after := r.URL.Query().Get("after"); after != "" {
		a, b, ok := strings.Cut(after, ":")
		session, err = strconv.ParseInt(a, 10, 64)
		if seq, _ = strconv.Atoi(b); !ok || err != nil {
			return nil, fail(http.StatusBadRequest, "after is the at of a message, like 12:40")
		}
	}
	rows, err := s.q.TurnMessages(r.Context(), db.TurnMessagesParams{
		TurnID: &turn.ID, AfterSession: session, AfterSeq: int32(seq), MaxMessages: messagesPerPage,
	})
	if err != nil {
		return nil, err
	}
	messages := make([]turnMessage, len(rows))
	for i, m := range rows {
		messages[i] = turnMessage{
			At: strconv.FormatInt(m.SessionID, 10) + ":" + strconv.Itoa(int(m.Seq)), CreatedAt: m.CreatedAt,
			TookMs: m.TookMs, TokensIn: m.TokensIn, TokensOut: m.TokensOut, TokensCached: m.TokensCached,
			Message: json.RawMessage(m.Body),
		}
	}
	return map[string]any{"turn": turn, "messages": messages, "more": len(rows) == messagesPerPage}, nil
}

// stopTurn asks the agent's open turn to stop: it does between two steps.
func (s *Server) stopTurn(_ http.ResponseWriter, r *http.Request) (any, error) {
	slug := r.PathValue("slug")
	n, err := s.q.StopTurn(r.Context(), db.StopTurnParams{Agent: slug, By: s.who(r)})
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, fail(http.StatusConflict, "the agent has no turn going")
	}
	return nil, s.q.WakeAgents(r.Context(), slug)
}

// cancelWake drops the wake-up an agent set for itself.
func (s *Server) cancelWake(_ http.ResponseWriter, r *http.Request) (any, error) {
	return nil, found(s.q.CancelWake(r.Context(), r.PathValue("slug")))
}

// continueTurn makes a turn that waits for its provider try again now.
func (s *Server) continueTurn(_ http.ResponseWriter, r *http.Request) (any, error) {
	slug := r.PathValue("slug")
	n, err := s.q.HurryTurn(r.Context(), slug)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, fail(http.StatusConflict, "the agent has no turn waiting")
	}
	return nil, s.q.WakeAgents(r.Context(), slug)
}
