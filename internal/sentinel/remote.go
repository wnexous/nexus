package sentinel

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

// Executor runs a sentinel's script once: Deno here, or Remote, a sandbox of
// its own.
//
// Why a sandbox: Deno's permissions keep a script off the disk, but a script
// can still import a local file as text, like /proc/1/environ. In Nexus's own
// container that is Nexus's environment, with the database's password and
// the services' tokens. In a container of its own, with nothing but its
// token, a script finds nothing there.
type Executor interface {
	Exec(ctx context.Context, code string, in Input) (output, log string, err error)
}

// Remote is a sentinels' host: `nexus sentinel-host`, in a container of its
// own, reached with a token.
type Remote struct {
	URL   string // like http://sentinels:9555
	Token string
}

// request and answer are what goes to a host and back.
type request struct {
	Code  string `json:"code"`
	Input Input  `json:"input"`
}

type answer struct {
	Output string  `json:"output"`
	Log    string  `json:"log"`
	Error  *string `json:"error"`
}

// maxRequest is the most a host reads: a script, its event and its secrets.
const maxRequest = 4 << 20

// Exec runs a script in the host.
func (r Remote) Exec(ctx context.Context, code string, in Input) (string, string, error) {
	body, err := json.Marshal(request{Code: code, Input: in})
	if err != nil {
		return "", "", err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout+30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(r.URL, "/")+"/run", bytes.NewReader(body))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Authorization", "Bearer "+r.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("the sentinels' sandbox can't be reached: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxOutput+maxLog+(64<<10)))
	if err != nil {
		return "", "", fmt.Errorf("the sentinels' sandbox: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("the sentinels' sandbox answered %s: %.200s", resp.Status, raw)
	}
	var a answer
	if err := json.Unmarshal(raw, &a); err != nil {
		return "", "", fmt.Errorf("the sentinels' sandbox said something else: %.200s", raw)
	}
	if a.Error != nil {
		return a.Output, a.Log, errors.New(*a.Error)
	}
	return a.Output, a.Log, nil
}

// Host is the HTTP side of `nexus sentinel-host`: it runs each script it is
// given with exec, for whoever has the token.
func Host(token string, exec Executor) (http.Handler, error) {
	if len(token) < 16 {
		return nil, errors.New("NEXUS_SENTINEL_TOKEN must be set, with 16 characters or more")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /run", func(w http.ResponseWriter, r *http.Request) {
		given := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(given), []byte(token)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var in request
		if err := json.NewDecoder(io.LimitReader(r.Body, maxRequest)).Decode(&in); err != nil {
			http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
			return
		}
		var a answer
		var err error
		a.Output, a.Log, err = exec.Exec(r.Context(), in.Code, in.Input)
		if err != nil {
			text := err.Error()
			a.Error = &text
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(a)
	})
	return mux, nil
}

// ServeHost runs a sentinels' host on addr until ctx is done.
func ServeHost(ctx context.Context, addr, token string) error {
	h, err := Host(token, Local())
	if err != nil {
		return err
	}
	srv := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(shut)
	}()
	log.Printf("sentinel-host is listening on %s", addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
