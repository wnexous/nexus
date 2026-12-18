package llm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

// RetryWaits are the waits between tries of a call that failed in a way that
// may pass: about 3.5 minutes in all.
var RetryWaits = []time.Duration{5 * time.Second, 20 * time.Second, time.Minute, 2 * time.Minute}

// Retry is a Client that tries a call again when the model's server is busy,
// unavailable or unreachable, so a passing failure doesn't end a turn.
type Retry struct{ Client }

func (r Retry) Chat(ctx context.Context, req Request) (Reply, error) {
	for i := 0; ; i++ {
		reply, err := r.Client.Chat(ctx, req)
		if err == nil || !Passing(err) || ctx.Err() != nil {
			return reply, err
		}
		if i == len(RetryWaits) {
			return reply, fmt.Errorf("%w (tried %d times in %s)", err, i+1, total(RetryWaits))
		}
		select {
		case <-ctx.Done():
			return Reply{}, ctx.Err()
		case <-time.After(RetryWaits[i]):
		}
	}
}

func total(waits []time.Duration) time.Duration {
	var t time.Duration
	for _, w := range waits {
		t += w
	}
	return t
}

// StatusError is a model's server answering with an error status.
type StatusError struct {
	Status string // like "502 Bad Gateway"
	Code   int
	Body   string
}

func (e *StatusError) Error() string { return fmt.Sprintf("model: %s: %s", e.Status, e.Body) }

// netError is a request that got no answer.
type netError struct{ err error }

func (e *netError) Error() string { return "model: " + e.err.Error() }
func (e *netError) Unwrap() error { return e.err }

// Passing tells whether trying again may work: the server busy or
// unavailable, too many requests, or no answer at all, as when it hangs
// until the client gives up. Whether the caller gave up is the caller's to
// check, in its context.
func Passing(err error) bool {
	if errors.Is(err, context.Canceled) {
		return false
	}
	var n *netError
	if errors.As(err, &n) {
		return true
	}
	code := 0
	var s *StatusError
	var a *anthropic.Error
	switch {
	case errors.As(err, &s):
		code = s.Code
	case errors.As(err, &a):
		code = a.StatusCode
	}
	switch code {
	case http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusBadGateway,
		http.StatusServiceUnavailable, http.StatusGatewayTimeout, 529: // 529: Anthropic overloaded
		return true
	}
	return false
}
