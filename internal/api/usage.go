package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"nexus/internal/connection/ssh"
	"nexus/internal/db"
)

const (
	usageEvery = 4 * time.Second // the most often a server is asked
	usageKept  = 180             // readings of each server
	usageLimit = 25 * time.Second
)

// meters are what each environment told of its use, in memory: a server is
// only asked while someone looks, and once for all who look together.
type meters struct {
	mu   sync.Mutex
	each map[string]*meter
}

type meter struct {
	mu      sync.Mutex
	config  json.RawMessage // of the connection that was read: another machine starts over
	at      time.Time
	now     ssh.Usage
	history []reading
}

// reading is one point of a server's history.
type reading struct {
	At     int64   `json:"at"` // unix seconds
	CPU    float64 `json:"cpu"`
	Memory int64   `json:"memory"`
}

func (m *meters) of(slug string) *meter {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.each == nil {
		m.each = map[string]*meter{}
	}
	if m.each[slug] == nil {
		m.each[slug] = &meter{}
	}
	return m.each[slug]
}

// environmentUsage is what an environment uses of its machine: now, and
// what it told lately.
func (s *Server) environmentUsage(_ http.ResponseWriter, r *http.Request) (any, error) {
	c, err := s.q.GetConnection(r.Context(), r.PathValue("slug"))
	if err != nil {
		return nil, err
	}
	if !c.Enabled {
		return nil, fail(http.StatusConflict, "the environment is off")
	}
	m := s.meters.of(c.Slug)
	m.mu.Lock()
	defer m.mu.Unlock()
	if !bytes.Equal(m.config, c.Config) {
		m.config, m.at, m.history = c.Config, time.Time{}, nil
	}
	if time.Since(m.at) >= usageEvery {
		if err := s.readUsage(r.Context(), c, m); err != nil {
			return nil, err
		}
	}
	return map[string]any{"at": m.at, "now": m.now, "history": m.history}, nil
}

// readUsage asks the server, with the meter locked.
func (s *Server) readUsage(ctx context.Context, c db.Connection, m *meter) error {
	out, err := ssh.RunFor(ctx, c, ssh.UsageCommand(), usageLimit)
	if out.Info != nil {
		if err := s.q.SetConnectionInfo(ctx, db.SetConnectionInfoParams{Slug: c.Slug, Info: out.Info}); err != nil {
			return err
		}
	}
	if err != nil {
		if ctx.Err() != nil {
			return err
		}
		return fail(http.StatusBadGateway, err.Error())
	}
	usage, err := ssh.ParseUsage(out.Stdout)
	if err != nil {
		return fail(http.StatusBadGateway, err.Error())
	}
	m.at, m.now = time.Now(), usage
	m.history = append(m.history, reading{At: m.at.Unix(), CPU: usage.CPU, Memory: usage.Memory})
	if extra := len(m.history) - usageKept; extra > 0 {
		m.history = append([]reading(nil), m.history[extra:]...)
	}
	return nil
}
