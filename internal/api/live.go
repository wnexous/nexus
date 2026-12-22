package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nexus/internal/db"
)

// Hub sends every new or changed event to the connected browsers, as it is
// in GET /api/events, every turn that changes, as {"turn": ...}, and the id
// of every task that changes, as {"task": "<id>"}, and so of every question
// and every approval.
type Hub struct {
	pool  *pgxpool.Pool
	ready chan struct{} // closed once it is listening

	mu      sync.Mutex
	clients map[chan []byte]bool
}

func NewHub(pool *pgxpool.Pool) *Hub {
	return &Hub{pool: pool, ready: make(chan struct{}), clients: map[chan []byte]bool{}}
}

// Run listens for changes until ctx is done; call it once. It fails if it
// loses its connection, since it could miss some.
func (h *Hub) Run(ctx context.Context) error {
	err := h.run(ctx)
	if ctx.Err() != nil {
		return nil
	}
	return err
}

func (h *Hub) run(ctx context.Context) error {
	conn, err := pgx.ConnectConfig(ctx, h.pool.Config().ConnConfig.Copy())
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	if _, err := conn.Exec(ctx, "LISTEN events; LISTEN turns; LISTEN tasks; LISTEN questions; LISTEN approvals; LISTEN browsers; LISTEN phones"); err != nil {
		return err
	}
	close(h.ready)
	q := db.New(h.pool)
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return err
		}
		var changed any
		if n.Channel == "tasks" {
			// Whoever shows tasks reads them again: one may be gone.
			changed = map[string]any{"task": n.Payload}
		} else if n.Channel == "questions" {
			changed = map[string]any{"question": n.Payload}
		} else if n.Channel == "approvals" {
			changed = map[string]any{"approval": n.Payload}
		} else if n.Channel == "browsers" {
			// Whoever shows the browsers reads them again.
			changed = map[string]any{"browser": n.Payload}
		} else if n.Channel == "phones" {
			// Whoever shows the phones reads them again.
			changed = map[string]any{"phone": n.Payload}
		} else if n.Channel == "turns" {
			turn, err := q.GetTurn(ctx, n.Payload)
			if errors.Is(err, pgx.ErrNoRows) {
				continue // already deleted
			} else if err != nil {
				return err
			}
			changed = map[string]any{"turn": turn}
		} else {
			event, err := q.GetEvent(ctx, n.Payload)
			if errors.Is(err, pgx.ErrNoRows) {
				continue // already deleted
			} else if err != nil {
				return err
			}
			changed = event
		}
		message, err := json.Marshal(changed)
		if err != nil {
			return err
		}
		h.send(message)
	}
}

func (h *Hub) send(message []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		select {
		case c <- message:
		default: // too slow: drop it, and it reconnects and reloads
			delete(h.clients, c)
			close(c)
		}
	}
}

func (h *Hub) join() chan []byte {
	c := make(chan []byte, 256)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.clients[c] = true
	return c
}

func (h *Hub) leave(c chan []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.clients, c)
}

// checkEvery is how often a connection is checked: that it is alive and that
// its user is still logged in.
var checkEvery = 30 * time.Second

// stepTime is how long each send or check may take.
var stepTime = 10 * time.Second

// live sends events as they are created or changed. A browser must load the
// list after it connects, so it misses nothing in between.
func (s *Server) live(w http.ResponseWriter, r *http.Request) {
	select {
	case <-s.hub.ready:
	case <-r.Context().Done():
		return
	}
	events := s.hub.join()
	defer s.hub.leave(events)
	conn, err := websocket.Accept(w, r, nil) // refuses other origins
	if err != nil {
		return
	}
	defer conn.CloseNow()
	ctx := conn.CloseRead(r.Context())
	check := time.NewTicker(checkEvery)
	defer check.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case message, ok := <-events:
			if !ok {
				conn.Close(websocket.StatusTryAgainLater, "too slow")
				return
			}
			err = limit(ctx, func(ctx context.Context) error {
				return conn.Write(ctx, websocket.MessageText, message)
			})
		case <-check.C:
			err = limit(ctx, func(ctx context.Context) error {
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

// limit gives f stepTime, counted from now.
func limit(ctx context.Context, f func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, stepTime)
	defer cancel()
	return f(ctx)
}
