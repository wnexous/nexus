package api

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"nexus/internal/agent"
	"nexus/internal/db"
	"nexus/internal/engine/claude"
	"nexus/internal/provider"
)

const (
	planEvery   = 5 * time.Minute // at most, for each plan
	planTimeout = time.Minute
)

// plan is how a person's plan is, as its owner said when it was last asked.
// It is asked only while someone looks (GET /api/usage).
type plan struct {
	ProviderSlug string     `json:"provider_slug"`
	SignedIn     bool       `json:"signed_in"` // to the account, which tells how much is used
	Account      string     `json:"account"`   // its email; "" if it wasn't told
	Asking       bool       `json:"asking"`
	Error        string     `json:"error"` // why the last time failed; "" if it didn't
	AskedAt      *time.Time `json:"asked_at"`
}

// plans are what the plans said, in memory: Nexus starting again asks anew.
type plans struct {
	mu  sync.Mutex
	of  map[string]plan
	one sync.Mutex // one is asked at a time: each starts a program in the motor
}

// lookAtPlans tells how the plans that say how much is used are, and has
// those that weren't asked lately asked, beside the request.
func (s *Server) lookAtPlans(ctx context.Context, providers []db.ListProvidersRow) []plan {
	s.plans.mu.Lock()
	defer s.plans.mu.Unlock()
	all := []plan{}
	for _, p := range providers {
		keeper, _ := provider.Kinds[p.Kind].Keeper()
		if s.motor == nil || !p.Connected || keeper == "" || !provider.Kinds[p.Kind].TellsLimits() {
			continue
		}
		now := s.plans.of[p.Slug]
		now.ProviderSlug = p.Slug
		if !now.Asking && (now.AskedAt == nil || time.Since(*now.AskedAt) > planEvery) {
			now.Asking = true
			go s.askPlan(context.WithoutCancel(ctx), keeper, p.Slug)
		}
		s.plans.of[p.Slug] = now
		all = append(all, now)
	}
	return all
}

func (s *Server) askPlan(ctx context.Context, keeper, slug string) {
	s.plans.one.Lock()
	defer s.plans.one.Unlock()
	ctx, cancel := context.WithTimeout(ctx, planTimeout)
	defer cancel()
	said, err := s.motor.Limits(ctx, keeper, slug)
	if err == nil && said.SignedIn {
		err = s.keepLimits(ctx, slug, said.Limits)
	}
	at := time.Now()
	now := plan{ProviderSlug: slug, SignedIn: said.SignedIn, Account: said.Account, AskedAt: &at}
	s.plans.mu.Lock()
	defer s.plans.mu.Unlock()
	was := s.plans.of[slug]
	if !was.Asking {
		return // its sign-in changed meanwhile (askAgain)
	}
	if err != nil {
		log.Printf("provider %s: asking how much of the plan is used: %v", slug, err)
		// The motor fails only for an account that is signed in; one that
		// doesn't answer tells nothing.
		now.SignedIn, now.Account, now.Error = was.SignedIn || !errors.Is(err, claude.ErrDown), was.Account, err.Error()
	}
	s.plans.of[slug] = now
}

// keepLimits keeps all the limits a plan has now: one it no longer tells of
// goes away.
func (s *Server) keepLimits(ctx context.Context, slug string, limits []claude.Limit) error {
	return s.inTx(ctx, func(q *db.Queries) error {
		names := []string{}
		for _, l := range limits {
			names = append(names, l.Name)
			if err := agent.KeepLimit(ctx, q, slug, l); err != nil {
				return err
			}
		}
		return q.DropOtherLimits(ctx, db.DropOtherLimitsParams{ProviderSlug: slug, Names: names})
	})
}

// askAgain has a plan asked the next time someone looks, since its sign-in
// changed.
func (s *Server) askAgain(slug string) {
	s.plans.mu.Lock()
	defer s.plans.mu.Unlock()
	delete(s.plans.of, slug)
}
