// Package update tells whether a newer Nexus was released: it asks GitHub
// for the latest release of the repository now and then, and compares its
// version with this build's.
package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Repo is where Nexus is released.
const Repo = "wnexous/nexus"

// every is how often GitHub is asked: four times a day is far from its
// limit of 60 an hour without a key.
const every = 6 * time.Hour

// Latest is the newest release there is, as last seen.
type Latest struct {
	Version string    `json:"version"` // like 0.2.0
	URL     string    `json:"url"`     // its page, with what changed
	Checked time.Time `json:"checked"` // when GitHub was asked
	Error   string    `json:"error"`   // why the last ask failed; "" if it didn't
}

// Checker asks GitHub, unless it is off.
type Checker struct {
	Current string // this build's version
	Repo    string // owner/name; Repo if ""
	Off     bool   // never ask: NEXUS_UPDATE_CHECK=off
	API     string // https://api.github.com if "": tests change it
	Client  *http.Client

	mu     sync.Mutex
	latest Latest
}

// Run asks now and every few hours, until ctx is done.
func (c *Checker) Run(ctx context.Context) error {
	if c.Off {
		<-ctx.Done() // Nexus stops when one of its parts ends
		return nil
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		c.Check(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}

// Check asks GitHub once.
func (c *Checker) Check(ctx context.Context) {
	l, err := c.ask(ctx)
	if err != nil {
		log.Printf("update: %v", err)
		c.mu.Lock()
		c.latest.Error, c.latest.Checked = err.Error(), time.Now()
		c.mu.Unlock()
		return
	}
	c.mu.Lock()
	c.latest = l
	c.mu.Unlock()
}

func (c *Checker) ask(ctx context.Context) (Latest, error) {
	api, repo, client := c.API, c.Repo, c.Client
	if api == "" {
		api = "https://api.github.com"
	}
	if repo == "" {
		repo = Repo
	}
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, api+"/repos/"+repo+"/releases/latest", nil)
	if err != nil {
		return Latest{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "nexus-update-check")
	resp, err := client.Do(req)
	if err != nil {
		return Latest{}, fmt.Errorf("asking GitHub for the latest release: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return Latest{Checked: time.Now()}, nil // nothing released yet
	}
	if resp.StatusCode != http.StatusOK {
		return Latest{}, fmt.Errorf("GitHub answered %s for the latest release", resp.Status)
	}
	var r struct {
		Tag string `json:"tag_name"`
		URL string `json:"html_url"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&r); err != nil {
		return Latest{}, fmt.Errorf("reading GitHub's latest release: %w", err)
	}
	return Latest{Version: strings.TrimPrefix(r.Tag, "v"), URL: r.URL, Checked: time.Now()}, nil
}

// State is this build's version, the newest released one, and whether this
// one is older.
type State struct {
	Version  string `json:"version"`
	Checking bool   `json:"checking"` // false with NEXUS_UPDATE_CHECK=off
	Latest   Latest `json:"latest"`
	Outdated bool   `json:"outdated"`
}

// State is what is known now.
func (c *Checker) State() State {
	c.mu.Lock()
	l := c.latest
	c.mu.Unlock()
	return State{Version: c.Current, Checking: !c.Off, Latest: l, Outdated: l.Version != "" && Newer(l.Version, c.Current)}
}

// Newer tells whether version a is newer than b, by their numbers: 0.10.0
// is newer than 0.9.1. A version with a suffix, like 1.0.0-rc1, is older
// than the same without it.
func Newer(a, b string) bool {
	na, sa := parse(a)
	nb, sb := parse(b)
	for i := range 3 {
		if na[i] != nb[i] {
			return na[i] > nb[i]
		}
	}
	return sa == "" && sb != ""
}

func parse(v string) (n [3]int, suffix string) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v, suffix = v[:i], v[i:]
	}
	for i, part := range strings.SplitN(v, ".", 3) {
		n[i], _ = strconv.Atoi(part)
	}
	return n, suffix
}
