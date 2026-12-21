package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"nexus/internal/caller"
)

// maxAPIAnswer is how much of an answer of the API the model sees.
const maxAPIAnswer = 20_000

// api calls the API that the web app uses, as the agent: agents may do all
// that people do there.
func (t *turn) api(ctx context.Context, method, path string, body json.RawMessage) (string, error) {
	if t.handler == nil {
		return "error: the API isn't set up", nil
	}
	method = strings.ToUpper(method)
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete:
	default:
		return "error: method must be GET, POST, PUT or DELETE", nil
	}
	if !strings.HasPrefix(path, "/api/") {
		return "error: path must start with /api/, like /api/crons; GET /api/docs lists them", nil
	}
	status, out, err := t.callAPI(ctx, method, path, body)
	if err != nil {
		return "error: " + err.Error(), nil
	}
	if len(out) > maxAPIAnswer {
		out = out[:maxAPIAnswer] + "\n[... cut: ask for less, like a narrower list ...]"
	}
	return clean(fmt.Sprintf("%d %s\n%s", status, http.StatusText(status), out)), nil
}

// callAPI calls the API as the agent, and gives its status and what it said.
func (t *turn) callAPI(ctx context.Context, method, path string, body json.RawMessage) (int, string, error) {
	var in io.Reader = http.NoBody
	if len(body) > 0 && string(body) != "null" {
		in = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(caller.WithTurn(ctx, caller.Turn{
		Agent: t.agent, Parents: t.parents, NewSession: func() { t.newSession = true },
	}), method, path, in)
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	w := &answer{header: http.Header{}, status: http.StatusOK}
	t.handler.ServeHTTP(w, req)
	return w.status, strings.TrimSpace(w.body.String()), nil
}

// answer keeps what a handler answers.
type answer struct {
	header http.Header
	status int
	body   bytes.Buffer
	wrote  bool
}

func (a *answer) Header() http.Header { return a.header }

func (a *answer) WriteHeader(status int) {
	if !a.wrote {
		a.status, a.wrote = status, true
	}
}

func (a *answer) Write(b []byte) (int, error) {
	a.wrote = true
	return a.body.Write(b)
}
