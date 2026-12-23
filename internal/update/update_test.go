package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestNewer(t *testing.T) {
	for _, tt := range []struct {
		a, b string
		want bool
	}{
		{"0.2.0", "0.1.0", true},
		{"v0.10.0", "0.9.1", true},
		{"0.1.0", "0.1.0", false},
		{"0.1.0", "0.2.0", false},
		{"1.0.0", "1.0.0-rc1", true},
		{"1.0.0-rc1", "1.0.0", false},
		{"1.2", "1.1.9", true},
	} {
		if got := Newer(tt.a, tt.b); got != tt.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", tt.a, tt.b, got, tt.want)
		}
	}
}

// The checker reads GitHub's latest release and says whether this build is
// older; with nothing released, it isn't.
func TestCheck(t *testing.T) {
	tag := "v0.2.0"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/someone/nexus/releases/latest" || r.Header.Get("User-Agent") == "" {
			http.Error(w, "no", http.StatusBadRequest)
			return
		}
		if tag == "" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"tag_name": "` + tag + `", "html_url": "https://github.com/someone/nexus/releases/tag/` + tag + `"}`))
	}))
	defer srv.Close()
	c := &Checker{Current: "0.1.0", Repo: "someone/nexus", API: srv.URL}
	c.Check(context.Background())
	s := c.State()
	if !s.Outdated || s.Version != "0.1.0" || s.Latest.Version != "0.2.0" || s.Latest.URL == "" || s.Latest.Error != "" || !s.Checking {
		t.Errorf("state = %+v", s)
	}
	tag = ""
	c.Check(context.Background())
	if s := c.State(); s.Outdated || s.Latest.Version != "" {
		t.Errorf("with nothing released: %+v", s)
	}
}

// Off, it does nothing, and Nexus, which stops when one of its parts ends,
// goes on.
func TestOff(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	off := &Checker{Current: "0.1.0", Off: true}
	go func() { done <- off.Run(ctx) }()
	select {
	case <-done:
		t.Fatal("it ended by itself")
	case <-time.After(50 * time.Millisecond):
	}
	stop()
	if err := <-done; err != nil || off.State().Checking {
		t.Errorf("an off checker: %v, %+v", err, off.State())
	}
}
