package browser

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestGlance: however many ask at once, the host is asked once, and again
// only when what it told is old.
func TestGlance(t *testing.T) {
	var asked atomic.Int32
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/health" {
			w.Write([]byte(`{"memory":7}`))
			return
		}
		asked.Add(1)
		w.Write([]byte(`[{"slug":"one","disk":3}]`))
	}))
	defer host.Close()
	m := New(nil, host.URL, "token")
	var all sync.WaitGroup
	for range 20 {
		all.Go(func() {
			health, stored, err := m.Glance(t.Context())
			if err != nil || health.Memory != 7 || stored["one"].Disk != 3 {
				t.Errorf("Glance = %+v, %+v, %v", health, stored, err)
			}
		})
	}
	all.Wait()
	if n := asked.Load(); n != 1 {
		t.Errorf("20 at once asked the host %d times, want 1", n)
	}
	m.glance.at = time.Now().Add(-glanceTime)
	m.Glance(t.Context())
	if n := asked.Load(); n != 2 {
		t.Errorf("asked %d times once it was old, want 2", n)
	}
}
