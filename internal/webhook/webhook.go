// Package webhook sends events to the webhooks that listen to their types:
// a POST of the event as JSON, with the webhook's own headers. One that
// fails is tried again after 1, 2, 4 and 8 minutes.
package webhook

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nexus/internal/db"
)

const (
	poll    = 30 * time.Second // for retries
	timeout = 15 * time.Second
	batch   = 50
)

var client = &http.Client{Timeout: timeout}

// Event is what a webhook gets.
type Event struct {
	ID        string    `json:"id"`
	Type      string    `json:"type"`
	Context   string    `json:"context"`
	Source    string    `json:"source"`
	ParentIDs []string  `json:"parent_ids"`
	CreatedAt time.Time `json:"created_at"`
}

// Send posts an event to a webhook. It returns the status of the answer, if
// there was one, and an error unless it was 2xx.
func Send(ctx context.Context, w db.Webhook, e Event) (*int32, error) {
	if e.ParentIDs == nil {
		e.ParentIDs = []string{}
	}
	body, err := json.Marshal(e)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.Url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Nexus-Webhook")
	req.Header.Set("X-Nexus-Event", e.Type)
	req.Header.Set("X-Nexus-Delivery", e.ID)
	var headers map[string]string
	if err := json.Unmarshal(w.Headers, &headers); err != nil {
		return nil, fmt.Errorf("reading its headers: %w", err)
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	status := int32(resp.StatusCode)
	if resp.StatusCode/100 != 2 {
		answer, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return &status, fmt.Errorf("answered %s: %s", resp.Status, strings.TrimSpace(strings.ToValidUTF8(string(answer), "")))
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	return &status, nil
}

// Runner sends what is due, as events come.
type Runner struct {
	Pool *pgxpool.Pool
}

// Run sends until ctx is done.
func (r *Runner) Run(ctx context.Context) error {
	err := r.run(ctx)
	if ctx.Err() != nil {
		return nil
	}
	return err
}

func (r *Runner) run(ctx context.Context) error {
	// Not from the pool, which it would keep one less.
	conn, err := pgx.ConnectConfig(ctx, r.Pool.Config().ConnConfig.Copy())
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	if _, err := conn.Exec(ctx, "LISTEN events"); err != nil {
		return err
	}
	for {
		if err := r.SendDue(ctx); err != nil && ctx.Err() == nil {
			log.Printf("webhooks: %v", err)
		}
		wait, cancel := context.WithTimeout(ctx, poll)
		_, err := conn.WaitForNotification(wait)
		timedOut := wait.Err() != nil
		cancel()
		if err != nil && (!timedOut || ctx.Err() != nil) {
			return err
		}
	}
}

// SendDue sends what is due now.
func (r *Runner) SendDue(ctx context.Context) error {
	q := db.New(r.Pool)
	for {
		due, err := q.DueWebhookDeliveries(ctx, batch)
		if err != nil || len(due) == 0 {
			return err
		}
		for _, d := range due {
			if err := r.send(ctx, q, d.WebhookSlug, d.EventID); err != nil {
				return err
			}
		}
		if len(due) < batch {
			return nil
		}
	}
}

func (r *Runner) send(ctx context.Context, q *db.Queries, slug, eventID string) error {
	w, err := q.GetWebhook(ctx, slug)
	if err != nil {
		return err
	}
	e, err := q.GetEvent(ctx, eventID)
	if err != nil {
		return err
	}
	status, err := Send(ctx, w, Event{ID: e.ID, Type: e.EventType, Context: e.Context, Source: e.Source, ParentIDs: e.ParentIds, CreatedAt: e.CreatedAt})
	if ctx.Err() != nil {
		return ctx.Err() // sent again after the restart
	}
	if err == nil {
		return q.WebhookSent(ctx, db.WebhookSentParams{Slug: slug, EventID: eventID, Status: status})
	}
	var reason string
	if errors.Is(err, context.DeadlineExceeded) {
		reason = fmt.Sprintf("no answer in %s", timeout)
	} else {
		reason = strings.ReplaceAll(err.Error(), "\x00", "")
	}
	return q.WebhookFailed(ctx, db.WebhookFailedParams{Slug: slug, EventID: eventID, Status: status, Error: reason})
}
