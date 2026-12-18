package api

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// What is allowed of wrong logins, in triesWindow: of an address, and of a
// user from addresses it never logged in from. Past that, a login waits. An
// address the user logged in from isn't held by the second: someone who
// tries a user's password from elsewhere can't keep the user out.
const (
	triesWindow     = 15 * time.Minute
	triesPerAddress = 10
	triesPerUser    = 20
)

// tries counts attempts by key, in the last triesWindow. They are in memory:
// Nexus starting again forgets them.
type tries struct {
	mu sync.Mutex
	at map[string][]time.Time
}

func newTries() *tries { return &tries{at: map[string][]time.Time{}} }

// take notes an attempt of a key, unless it had max already.
func (t *tries) take(key string, max int, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.at) > 10_000 { // of keys that nobody asked about again
		for k, times := range t.at {
			if recent(times, now) == 0 {
				delete(t.at, k)
			}
		}
	}
	times := t.at[key]
	times = times[len(times)-recent(times, now):]
	if len(times) >= max {
		t.at[key] = times
		return false
	}
	t.at[key] = append(times, now)
	return true
}

// forgive takes back the attempt of a key noted at a time: it was right.
func (t *tries) forgive(key string, at time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	times := t.at[key]
	for i, x := range times {
		if x.Equal(at) {
			t.at[key] = append(times[:i:i], times[i+1:]...)
			break
		}
	}
	if len(t.at[key]) == 0 {
		delete(t.at, key)
	}
}

// recent counts the times in the window. They are in order.
func recent(times []time.Time, now time.Time) int {
	for i, x := range times {
		if now.Sub(x) < triesWindow {
			return len(times) - i
		}
	}
	return 0
}

// ClientAddress names the headers in which a proxy in front of Nexus tells
// the address of who calls, like CF-Connecting-IP or X-Forwarded-For: the
// first that a request has is believed, and of a list its last address,
// which the nearest proxy wrote. Without them, or without a proxy that sets
// them, anyone can write them: name only what the proxy in front sets.
type ClientAddress []string

// from is the address of who calls, as wrong logins are counted: an IPv6
// one by its /64, which is what one network has.
func (s *Server) from(r *http.Request) string {
	for _, header := range s.address {
		list := strings.Join(r.Header.Values(header), ",")
		if a, err := netip.ParseAddr(strings.TrimSpace(list[strings.LastIndex(list, ",")+1:])); err == nil {
			return network(a)
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if a, err := netip.ParseAddr(host); err == nil {
		return network(a)
	}
	return host
}

func network(a netip.Addr) string {
	a = a.Unmap().WithZone("")
	if a.Is6() {
		if p, err := a.Prefix(64); err == nil {
			return p.String()
		}
	}
	return a.String()
}
