package llm

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A busy server is tried again, and an answer that won't change is not.
func TestRetry(t *testing.T) {
	old := RetryWaits
	RetryWaits = []time.Duration{time.Millisecond, time.Millisecond}
	t.Cleanup(func() { RetryWaits = old })

	var calls int
	status := http.StatusBadGateway
	failures := 2
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls <= failures {
			w.WriteHeader(status)
			io.WriteString(w, `{"error":{"message":"The model is temporarily unavailable."}}`)
			return
		}
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"hi"}}]}`)
	}))
	defer srv.Close()
	c := Retry{&OpenAI{BaseURL: srv.URL, APIKey: "k"}}
	chat := func() (Reply, error) { return c.Chat(context.Background(), Request{Model: "m", Messages: nil}) }

	if got, err := chat(); err != nil || got.Content != "hi" || calls != 3 {
		t.Errorf("after 2 failures: %q, %v, %d calls", got.Content, err, calls)
	}

	calls, failures = 0, 10
	if _, err := chat(); err == nil || !strings.Contains(err.Error(), "502 Bad Gateway") ||
		!strings.Contains(err.Error(), "tried 3 times") || calls != 3 {
		t.Errorf("always failing: %v, %d calls", err, calls)
	}

	calls, status = 0, http.StatusBadRequest
	if _, err := chat(); err == nil || calls != 1 {
		t.Errorf("400: %v, %d calls", err, calls)
	}

	// A server that hangs until the client gives up is tried again too.
	wait := httpClient.Timeout
	httpClient.Timeout = 50 * time.Millisecond
	t.Cleanup(func() { httpClient.Timeout = wait })
	hang := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		time.Sleep(200 * time.Millisecond)
	}))
	defer hang.Close()
	calls = 0
	if _, err := (Retry{&OpenAI{BaseURL: hang.URL, APIKey: "k"}}).Chat(context.Background(), Request{Model: "m"}); err == nil ||
		!strings.Contains(err.Error(), "tried 3 times") || calls != 3 {
		t.Errorf("hanging: %v, %d calls", err, calls)
	}
	httpClient.Timeout = wait

	srv.Close() // no answer at all
	calls = 0
	if _, err := chat(); err == nil || !strings.Contains(err.Error(), "tried 3 times") {
		t.Errorf("unreachable: %v", err)
	}
}
