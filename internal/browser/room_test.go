package browser

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Any number of browsers may be open: only a host with its memory almost full
// opens no other, and says which take the most.
func TestRoom(t *testing.T) {
	health := Health{MemoryLimit: 4 << 30}
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/health" {
			json.NewEncoder(w).Encode(health)
			return
		}
		json.NewEncoder(w).Encode([]Stored{{Slug: "small", Memory: 100 << 20}, {Slug: "big", Memory: 900 << 20}})
	}))
	defer host.Close()
	m := New(nil, host.URL, "token")
	for _, slug := range []string{"small", "big", "a", "b", "c", "d"} {
		m.open[slug] = &Browser{m: m, slug: slug, used: time.Now()}
	}
	for _, free := range []Health{{Memory: 3 << 30, MemoryLimit: 4 << 30}, {Memory: 9 << 30}} { // with room, and with no limit
		health = free
		if err := m.room(context.Background()); err != nil {
			t.Errorf("%+v: %v", free, err)
		}
	}
	health = Health{Memory: 3900 << 20, MemoryLimit: 4 << 30}
	err := m.room(context.Background())
	var mistake Mistake
	if !errors.As(err, &mistake) || !strings.Contains(err.Error(), "3900 of 4096 MB") || !strings.Contains(err.Error(), "browser_close: big (900 MB, idle for 0 minutes), small (100 MB") {
		t.Errorf("a full host: %v", err)
	}
}
