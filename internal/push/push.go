// Package push notifies people on their devices, also with Nexus closed, by
// Web Push: what an agent answers them, and when one needs a person. What is
// sent goes by the maker of the device's browser, encrypted for the device.
package push

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nexus/internal/db"
	"nexus/internal/web"
)

const (
	poll    = time.Minute
	timeout = 15 * time.Second
	keep    = 24 * time.Hour // how long a device that is off still gets it
	most    = 400            // letters of the text
)

// Message is what a device shows. Path is where a touch on it goes.
type Message struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Path  string `json:"path"`
	Tag   string `json:"tag"` // the same one twice shows once
}

// ErrGone is a device that is no longer there.
var ErrGone = errors.New("the device no longer takes notifications")

// Pusher sends notifications.
type Pusher struct {
	pool   *pgxpool.Pool
	q      *db.Queries
	client *http.Client
	waits  []time.Duration // before each new try
	told   map[int64]bool  // the events after push_state.seen that were told; only look uses it

	mu  sync.Mutex
	key *ecdsa.PrivateKey
}

func New(pool *pgxpool.Pool) *Pusher {
	// A device's address is told by its browser: only the internet is called.
	dialer := &net.Dialer{Timeout: 10 * time.Second, Control: web.Public}
	return &Pusher{
		pool: pool, q: db.New(pool), told: map[int64]bool{}, waits: []time.Duration{2 * time.Second, 15 * time.Second},
		client: &http.Client{
			Timeout:       timeout,
			Transport:     &http.Transport{DialContext: dialer.DialContext, TLSHandshakeTimeout: 10 * time.Second, IdleConnTimeout: time.Minute},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// signer is the key of this Nexus, made the first time it is needed.
func (p *Pusher) signer(ctx context.Context) (*ecdsa.PrivateKey, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.key != nil {
		return p.key, nil
	}
	state, err := p.q.PushState(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return nil, err
		}
		der, err := x509.MarshalECPrivateKey(key)
		if err != nil {
			return nil, err
		}
		if err := p.q.StartPush(ctx, der); err != nil {
			return nil, err
		}
		if state, err = p.q.PushState(ctx); err != nil { // another may have been first
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	p.key, err = x509.ParseECPrivateKey(state.PrivateKey)
	return p.key, err
}

// Key is what a browser needs to give an address for this Nexus, in base64url.
func (p *Pusher) Key(ctx context.Context) (string, error) {
	key, err := p.signer(ctx)
	if err != nil {
		return "", err
	}
	public, err := publicKey(key)
	return b64.EncodeToString(public), err
}

// Check tells what is wrong with what a browser gave as a device's.
func Check(endpoint string, p256dh, auth []byte) error {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || len(endpoint) > 2000 {
		return errors.New("endpoint is the https address that the browser gave")
	}
	if len(auth) != 16 {
		return errors.New("auth has 16 bytes")
	}
	_, err = seal(nil, p256dh, auth)
	return err
}

// Send sends a message to a device, once. ErrGone is the end of the device.
func (p *Pusher) Send(ctx context.Context, endpoint string, p256dh, auth []byte, m Message) error {
	_, err := p.send(ctx, endpoint, p256dh, auth, m)
	return err
}

// send tells too whether it may work later.
func (p *Pusher) send(ctx context.Context, endpoint string, p256dh, auth []byte, m Message) (again bool, err error) {
	key, err := p.signer(ctx)
	if err != nil {
		return false, err
	}
	text, err := json.Marshal(m)
	if err != nil {
		return false, err
	}
	body, err := seal(text, p256dh, auth)
	if err != nil {
		return false, err
	}
	allowed, err := authorization(endpoint, key, time.Now())
	if err != nil {
		return false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return false, errors.New("the device's address isn't one")
	}
	req.Header.Set("Authorization", allowed)
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", fmt.Sprint(int(keep.Seconds())))
	req.Header.Set("Urgency", "high")
	resp, err := p.client.Do(req)
	if err != nil {
		// Without the address: who has it may write to the device.
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err
		}
		return true, fmt.Errorf("%s: %w", req.URL.Host, err)
	}
	defer resp.Body.Close()
	answer, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
	switch {
	case resp.StatusCode/100 == 2:
		return false, nil
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return false, ErrGone
	}
	return resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500,
		fmt.Errorf("%s answered %s: %s", req.URL.Host, resp.Status, strings.TrimSpace(strings.ToValidUTF8(string(answer), "")))
}

// Run notifies as events come, until ctx is done.
func (p *Pusher) Run(ctx context.Context) error {
	err := p.run(ctx)
	if ctx.Err() != nil {
		return nil
	}
	return err
}

func (p *Pusher) run(ctx context.Context) error {
	if _, err := p.signer(ctx); err != nil {
		return err
	}
	// Not from the pool, which it would keep one less.
	conn, err := pgx.ConnectConfig(ctx, p.pool.Config().ConnConfig.Copy())
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	if _, err := conn.Exec(ctx, "LISTEN events"); err != nil {
		return err
	}
	var sending sync.WaitGroup
	defer sending.Wait()
	for {
		if err := p.look(ctx, &sending); err != nil && ctx.Err() == nil {
			log.Printf("notifications: %v", err)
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

// look notifies of the events that it didn't tell of yet.
func (p *Pusher) look(ctx context.Context, sending *sync.WaitGroup) error {
	settled, err := p.q.SettledEvent(ctx)
	if err != nil {
		return err
	}
	state, err := p.q.PushState(ctx)
	if err != nil {
		return err
	}
	for after, more := state.Seen, true; more; {
		events, err := p.q.EventsToPush(ctx, after)
		if err != nil {
			return err
		}
		for _, e := range events {
			after = e.Seq
			if p.told[e.Seq] {
				continue
			}
			if err := p.tell(ctx, sending, e); err != nil {
				return err
			}
			p.told[e.Seq] = true
		}
		more = len(events) == 50
	}
	if settled <= state.Seen {
		return nil
	}
	maps.DeleteFunc(p.told, func(seq int64, _ bool) bool { return seq <= settled })
	return p.q.SetPushSeen(ctx, settled)
}

// tell notifies the people an event is for, if it is for any.
func (p *Pusher) tell(ctx context.Context, sending *sync.WaitGroup, e db.EventFeed) error {
	m := Message{Tag: e.ID, Body: Text(e.Context)}
	var people []string // none: everyone
	if rest, ok := strings.CutPrefix(e.EventType, "question."); ok {
		// For whom it names, a person: an agent has no device.
		var q struct {
			Question string `json:"question"`
			Title    string `json:"title"`
			By       string `json:"by"`
			Text     string `json:"text"`
			Files    []any  `json:"files"`
		}
		if json.Unmarshal([]byte(e.Context), &q) != nil {
			return nil
		}
		to, kind, _ := cutLast(rest, ".")
		if q.Text == "" && len(q.Files) == 0 {
			if kind != "new" {
				return nil // it closed, with nothing said
			}
			m.Body = "" // the title says it all
		}
		people = []string{to}
		m.Title, m.Path = q.By+": "+q.Title, "/questions?id="+strings.TrimPrefix(q.Question, "Q-")
		if profile, err := p.q.GetProfile(ctx, q.By); err == nil {
			m.Title = profile.Name + ": " + q.Title
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
	} else if slug, ok := strings.CutPrefix(e.Source, "agent:"); ok {
		var err error
		if people, err = p.q.WhoAsked(ctx, db.WhoAskedParams{Parents: e.ParentIds, EventType: e.EventType}); err != nil {
			return err
		}
		// An answer is for who asked. What an agent says by itself is for
		// everyone, where everyone talks: in the chat.
		if len(people) == 0 && e.EventType != "chat" {
			return nil
		}
		m.Title, m.Path = slug, "/agents/"+slug
		if profile, err := p.q.GetProfile(ctx, slug); err == nil {
			m.Title = profile.Name
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
	} else {
		about, kind, _ := cutLast(strings.TrimPrefix(e.EventType, "nexus.agent."), ".")
		if kind == "waiting" {
			return nil // it goes on by itself
		}
		m.Title, m.Path = "Nexus", "/"
		switch kind {
		case "failed":
			m.Path = "/agents/" + about
		case "approval", "navegador":
			m.Path = "/questions" // where a person answers it
		}
	}
	devices, err := p.q.PushDevices(ctx, people)
	if err != nil {
		return err
	}
	for _, d := range devices {
		sending.Go(func() { p.insist(ctx, d.Endpoint, d.P256dh, d.Auth, d.Handle, m) })
	}
	return nil
}

// insist sends to a device, again if it may work later.
func (p *Pusher) insist(ctx context.Context, endpoint string, p256dh, auth []byte, handle string, m Message) {
	for i := 0; ; i++ {
		again, err := p.send(ctx, endpoint, p256dh, auth, m)
		switch {
		case err == nil || ctx.Err() != nil:
			return
		case errors.Is(err, ErrGone):
			if err := p.q.DropPushDevice(ctx, endpoint); err != nil {
				log.Printf("notifications: %v", err)
			}
			return
		case !again || i >= len(p.waits):
			log.Printf("notifications: to a device of %s: %v", handle, err)
			return
		}
		select {
		case <-time.After(p.waits[i]):
		case <-ctx.Done():
			return
		}
	}
}

func cutLast(s, sep string) (before, after string, found bool) {
	if i := strings.LastIndex(s, sep); i >= 0 {
		return s[:i], s[i+len(sep):], true
	}
	return s, "", false
}

// Text is what an event says, for a notification: without the marks of
// Markdown, and cut. Of a message with files, its text or their names.
func Text(content string) string {
	var said struct {
		Text  string `json:"text"`
		Files []struct {
			Name string `json:"name"`
			File string `json:"file"`
		} `json:"files"`
	}
	if strings.HasPrefix(strings.TrimSpace(content), "{") && json.Unmarshal([]byte(content), &said) == nil && (said.Text != "" || len(said.Files) > 0) {
		content = said.Text
		if content == "" {
			names := []string{}
			for _, f := range said.Files {
				_, name, ok := cutLast(f.File, "/")
				if !ok {
					name = f.File
				}
				if f.Name != "" {
					name = f.Name
				}
				names = append(names, name)
			}
			content = strings.Join(names, ", ")
		}
	}
	content = strings.TrimSpace(strings.NewReplacer("**", "", "`", "").Replace(content))
	if utf8.RuneCountInString(content) > most {
		content = strings.TrimSpace(string([]rune(content)[:most])) + "…"
	}
	return content
}
