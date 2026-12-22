package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"nexus/internal/agent"
	"nexus/internal/caller"
	"nexus/internal/db"
	"nexus/internal/web"
)

// A few things an agent asks for wait for a person's tap:
// a new API token (it would act as a person, outside of any turn), another
// agent's rules, and a sentinel that reads secrets. The call is kept as the
// agent wrote it; a person, logged in on the web, approves or denies it, and
// an approved one runs then as the agent's. Everything else agents do as
// people do.

type approvedKey struct{}

// maxApprovalAnswer is how much of an approved call's answer is kept.
const maxApprovalAnswer = 20_000

// asks makes an agent's call wait for a person: it answers 202 with the
// approval and returns errWritten. It returns nil for a person, and for a
// call that was approved and runs now. what says the call in a sentence, for
// the person, kept in Nexus's language; in is what the agent sent.
func (s *Server) asks(w http.ResponseWriter, r *http.Request, what agent.Words, in any) error {
	slug := caller.Agent(r.Context())
	if slug == "" || r.Context().Value(approvedKey{}) != nil {
		return nil
	}
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	lang := agent.Language(r.Context(), s.q)
	asked, err := s.q.AskApproval(r.Context(), db.AskApprovalParams{
		AgentSlug: slug, What: what.In(lang), Method: r.Method, Path: r.URL.Path, Body: string(body),
	})
	if err != nil {
		return err
	}
	if asked.Created {
		name := slug
		if a, err := s.q.GetAgent(r.Context(), slug); err == nil {
			name = a.Name
		}
		agent.Notice(r.Context(), s.q, slug, "approval", agent.Words{
			EN: fmt.Sprintf("%s asked to %s (A-%d). It only runs if you approve it, in Questions.", name, what.EN, asked.ID),
			PT: fmt.Sprintf("%s pediu pra %s (A-%d). Só roda se você aprovar, em Perguntas.", name, what.PT, asked.ID),
		}.In(lang))
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusAccepted)
	json.NewEncoder(w).Encode(map[string]string{
		"approval": fmt.Sprintf("A-%d", asked.ID), "status": "waiting",
		"note": fmt.Sprintf("Not done yet: this waits for a person to approve, as A-%d. If approved it runs exactly as you wrote it, "+
			"and you get an event approval.%s.approved that says how it went; if denied, approval.%s.denied. "+
			"Don't send it again and don't wait for it in this turn: go on with the rest, or end the turn.", asked.ID, slug, slug),
	})
	return errWritten
}

// asksInside makes an agent's call wait for a person when it points Nexus at
// an address that isn't on the internet: this machine, its network, or a
// cloud's metadata. Nexus reaches those where agents' own tools don't.
func (s *Server) asksInside(w http.ResponseWriter, r *http.Request, url string, what agent.Words, in any) error {
	if caller.Agent(r.Context()) == "" || web.Outside(r.Context(), url) {
		return nil
	}
	return s.asks(w, r, agent.Words{
		EN: what.EN + ", which points at " + named(url) + ", outside the internet",
		PT: what.PT + ", que aponta para " + named(url) + ", fora da internet",
	}, in)
}

// named quotes what an agent wrote, for the sentence a person reads: it
// can't pass for Nexus's own words, nor be long.
func named(names ...string) string {
	quoted := make([]string, 0, len(names))
	for _, name := range names[:min(len(names), 10)] {
		r := []rune(strings.TrimSpace(name))
		if len(r) > 60 {
			r = append(r[:60], '…')
		}
		quoted = append(quoted, strconv.Quote(string(r)))
	}
	if len(names) > 10 {
		quoted = append(quoted, fmt.Sprintf("+%d", len(names)-10))
	}
	return strings.Join(quoted, ", ")
}

func (s *Server) listApprovals(_ http.ResponseWriter, r *http.Request) (any, error) {
	return s.q.ListApprovals(r.Context())
}

// getApproval shows one. Who asked gets the call's answer with it, once.
func (s *Server) getApproval(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := approvalID(r)
	if err != nil {
		return nil, err
	}
	a, err := s.q.GetApproval(r.Context(), id)
	if err != nil {
		return nil, err
	}
	a.Answer = nil
	if slug := caller.Agent(r.Context()); slug == a.AgentSlug {
		if a.Answer, err = s.q.TakeApprovalAnswer(r.Context(), db.TakeApprovalAnswerParams{ID: id, AgentSlug: slug}); err != nil {
			return nil, err
		}
	}
	return a, nil
}

func approvalID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(strings.TrimPrefix(r.PathValue("id"), "A-"), 10, 64)
	if err != nil {
		return 0, fail(http.StatusNotFound, "not found")
	}
	return id, nil
}

// decideApproval approves or denies what an agent asked. An approved call
// runs now, as the agent's, and the agent is told how it went.
func (s *Server) decideApproval(status string) handler {
	return func(_ http.ResponseWriter, r *http.Request) (any, error) {
		id, err := approvalID(r)
		if err != nil {
			return nil, err
		}
		var in struct {
			Note string `json:"note"`
		}
		if r.ContentLength != 0 {
			if err := read(r, &in); err != nil {
				return nil, err
			}
		}
		by, err := s.q.HandleBySession(r.Context(), sessionHash(r))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fail(http.StatusForbidden, "only a person, logged in on the web, decides this")
		} else if err != nil {
			return nil, err
		}
		a, err := s.q.DecideApproval(r.Context(), db.DecideApprovalParams{ID: id, Status: status, DecidedBy: by, Note: strings.TrimSpace(in.Note)})
		if errors.Is(err, pgx.ErrNoRows) {
			if _, err := s.q.GetApproval(r.Context(), id); err != nil {
				return nil, err
			}
			return nil, fail(http.StatusConflict, "it was decided already")
		} else if err != nil {
			return nil, err
		}
		about := map[string]any{
			"approval": fmt.Sprintf("A-%d", a.ID), "status": status, "by": by, "asked": a.Method + " " + a.Path, "what": a.What,
		}
		kind := "denied"
		if a.Note != "" {
			about["note"] = a.Note
		}
		if status == "approved" {
			// Between the mark and the answer Nexus may stop: then it shows as
			// approved with no answer, and the agent asks again.
			kind = "approved"
			code, answer := s.runApproved(r.Context(), a)
			if err := s.q.AnswerApproval(r.Context(), db.AnswerApprovalParams{ID: a.ID, AnswerCode: &code, Answer: &answer}); err != nil {
				return nil, err
			}
			a.AnswerCode = &code
			about["answered"] = fmt.Sprintf("%d %s", code, http.StatusText(int(code)))
			about["answer"] = fmt.Sprintf("GET /api/approvals/%d gives you what it answered, once", a.ID)
		}
		context, err := json.Marshal(about)
		if err != nil {
			return nil, err
		}
		if _, err := s.q.CreateEvent(r.Context(), db.CreateEventParams{
			EventType: "approval." + a.AgentSlug + "." + kind, Context: string(context), Agents: []string{a.AgentSlug}, Source: "nexus",
		}); err != nil {
			log.Printf("approval A-%d: telling %s: %v", a.ID, a.AgentSlug, err)
		}
		a.Answer = nil
		return a, nil
	}
}

// runApproved makes the call an agent asked for, as that agent.
func (s *Server) runApproved(ctx context.Context, a db.Approval) (int32, string) {
	ctx = context.WithValue(caller.WithTurn(context.WithoutCancel(ctx), caller.Turn{Agent: a.AgentSlug}), approvedKey{}, true)
	req, err := http.NewRequestWithContext(ctx, a.Method, a.Path, bytes.NewReader([]byte(a.Body)))
	if err != nil {
		return http.StatusBadRequest, err.Error()
	}
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, req)
	answer := strings.TrimSpace(w.Body.String())
	if len(answer) > maxApprovalAnswer {
		answer = answer[:maxApprovalAnswer] + "\n[... cut ...]"
	}
	return int32(w.Code), strings.ReplaceAll(answer, "\x00", "")
}
