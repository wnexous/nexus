package browser

import (
	"testing"
	"time"
)

// TestGone is when a person who drives a browser lets it go.
func TestGone(t *testing.T) {
	now := time.Now()
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	for _, c := range []struct {
		name             string
		watched          bool
		unwatched, drove time.Time
		left, idle       bool
	}{
		{"watching and acting", true, time.Time{}, ago(10 * time.Second), false, false},
		{"watching, still for 3 minutes", true, time.Time{}, ago(3 * time.Minute), true, true},
		{"page loaded again a moment ago", false, ago(5 * time.Second), ago(time.Minute), false, false},
		{"left 20 seconds ago", false, ago(20 * time.Second), ago(time.Minute), true, false},
		{"took it by the API a moment ago, never watched", false, time.Time{}, ago(5 * time.Second), false, false},
		{"took it by the API, never watched, still", false, time.Time{}, ago(time.Minute), true, false},
	} {
		left, idle := gone(c.watched, now, c.unwatched, c.drove)
		if left != c.left || idle != c.idle {
			t.Errorf("%s: left %v idle %v, want %v %v", c.name, left, idle, c.left, c.idle)
		}
	}
}

// Who drives a tab and leaves is gone, even if another person still watches it.
func TestAttended(t *testing.T) {
	tab := &Tab{driver: "user:bia"}
	bia, carla := &Viewer{who: "user:bia", tab: tab}, &Viewer{who: "user:carla", tab: tab}
	b := &Browser{viewers: map[*Viewer]bool{bia: true, carla: true}}
	if !b.attended(tab) {
		t.Error("she watches it")
	}
	delete(b.viewers, bia)
	if b.attended(tab) || !b.watched(tab) {
		t.Error("she left, and the other watches")
	}
}
