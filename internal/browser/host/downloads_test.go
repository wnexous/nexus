package host

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestTidy keeps the downloads from filling the disk.
func TestTidy(t *testing.T) {
	now := time.Now()
	put := func(dir string) {
		for i, name := range []string{"old", "a", "b", "c"} {
			file := filepath.Join(dir, name)
			os.WriteFile(file, make([]byte, 100), 0o600)
			at := now.Add(time.Duration(i-10) * time.Minute)
			if name == "old" {
				at = now.Add(-7 * time.Hour)
			}
			os.Chtimes(file, at, at)
		}
	}
	for _, c := range []struct {
		most, short int64
		want        string
	}{{1000, 0, "a b c"}, {200, 0, "b c"}, {1000, 150, "b c"}, {0, 0, ""}} {
		dir := t.TempDir()
		put(dir)
		tidy(dir, now.Add(-downloadsKept), c.most, c.short)
		var left []string
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			left = append(left, e.Name())
		}
		if got := strings.Join(left, " "); got != c.want {
			t.Errorf("at most %d, %d short: left %q, want %q", c.most, c.short, got, c.want)
		}
	}
}

// TestDownloaded gives a download by its id, and nothing else of the disk.
func TestDownloaded(t *testing.T) {
	h := &Host{cfg: Config{Data: t.TempDir(), Token: token}}
	id := "0a1b2c3d-0000-4000-8000-0123456789ab"
	os.WriteFile(filepath.Join(mkdir(h.downloads("loja")), id), []byte("video"), 0o600)
	os.WriteFile(filepath.Join(h.cfg.Data, "key"), []byte("no"), 0o600)
	for path, want := range map[string]int{
		"/v1/browsers/loja/downloads/" + id:              200,
		"/v1/browsers/outra/downloads/" + id:             404,
		"/v1/browsers/loja/downloads/..%2F..%2F..%2Fkey": 400,
		"/v1/browsers/loja/downloads/key":                400,
	} {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		h.routes().ServeHTTP(w, r)
		if w.Code != want || want == http.StatusOK && w.Body.String() != "video" {
			t.Errorf("%s: %d %q, want %d", path, w.Code, w.Body, want)
		}
	}
}
