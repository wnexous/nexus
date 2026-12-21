package api

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"nexus/internal/db"
)

const spentMost = 31 // days

// spent is what the agents spent of the models lately, and what each plan
// said last of its limits.
func (s *Server) spent(_ http.ResponseWriter, r *http.Request) (any, error) {
	days := 1
	if asked := r.URL.Query().Get("days"); asked != "" {
		n, err := strconv.Atoi(asked)
		if err != nil || n < 1 || n > spentMost {
			return nil, fail(http.StatusBadRequest, fmt.Sprintf("days is from 1, only today, to %d", spentMost))
		}
		days = n
	}
	now := time.Now()
	since := time.Date(now.Year(), now.Month(), now.Day()-days+1, 0, 0, 0, 0, now.Location())
	agents, err := s.q.Spent(r.Context(), since)
	if err != nil {
		return nil, err
	}
	providers, err := s.q.ListProviders(r.Context())
	if err != nil {
		return nil, err
	}
	plans := s.lookAtPlans(r.Context(), providers)
	limits, err := s.q.ListLimits(r.Context())
	if err != nil {
		return nil, err
	}
	return struct {
		Since  time.Time          `json:"since"`
		Agents []db.SpentRow      `json:"agents"`
		Limits []db.ProviderLimit `json:"limits"`
		Plans  []plan             `json:"plans"`
	}{since, agents, limits, plans}, nil
}
