// Package host keeps the browsers running: it is the program of the
// container where Chrome lives, apart from Nexus, so that a page can't reach
// what Nexus holds and a deploy of Nexus closes no browser. It knows nothing
// of agents or events: it starts and stops one Chrome for each saved browser,
// each with its own data, and relays the DevTools protocol to Nexus.
package host

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/coder/websocket"

	"nexus/internal/browser/cdp"
)

const (
	// ownIDs is where the ids of the host's own calls start: Nexus counts
	// from 1, and Chrome takes ids of 32 bits.
	ownIDs    = 2_000_000_000
	stopGrace = 8 * time.Second
	width     = 1280
	height    = 800
)

var slugs = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

// Config is what the host needs.
type Config struct {
	Addr   string // where it listens, like :9333
	Token  string // what every request must carry
	Data   string // the folder of the browsers' data, on a volume
	Chrome string // the program, like google-chrome
}

// Host runs the browsers.
type Host struct {
	cfg     Config
	version string // of Chrome, like 159.0.8154.58
	sandbox bool   // whether Chrome's own sandbox starts here
	proxy   string // where Chrome finds the way out: only to the internet

	mu      sync.Mutex
	running map[string]*chrome
	sizes   map[string]sized
}

type sized struct {
	bytes int64
	at    time.Time
}

// chrome is one running browser.
type chrome struct {
	slug    string
	cmd     *exec.Cmd
	pipes   *cdp.Pipes
	started time.Time
	exited  chan struct{}

	mu       sync.Mutex
	client   *websocket.Conn
	sessions map[string]bool // the tabs Nexus is attached to
	own      int64
	files    []*fetched // what its pages downloaded, the oldest first
}

// Run serves until ctx ends, and then closes the browsers.
func Run(ctx context.Context, cfg Config) error {
	if len(cfg.Token) < 16 {
		return errors.New("NEXUS_BROWSER_TOKEN must have 16 characters or more")
	}
	h := &Host{cfg: cfg, running: map[string]*chrome{}, sizes: map[string]sized{}}
	out, err := exec.CommandContext(ctx, cfg.Chrome, "--version").Output()
	if err != nil {
		return fmt.Errorf("%s --version: %w", cfg.Chrome, err)
	}
	fields := strings.Fields(string(out))
	if len(fields) == 0 {
		return fmt.Errorf("%s --version said nothing", cfg.Chrome)
	}
	h.version = fields[len(fields)-1]
	os.RemoveAll(filepath.Join(cfg.Data, "tmp", "uploads")) // of pages that closed with the host
	os.RemoveAll(filepath.Join(cfg.Data, "tmp", "downloads"))
	for _, dir := range []string{"profiles", "cache", "tmp"} {
		if err := os.MkdirAll(filepath.Join(cfg.Data, dir), 0o700); err != nil {
			return err
		}
	}
	go h.sweep(ctx)
	h.sandbox = h.probe(ctx)
	if !h.sandbox {
		log.Printf("Chrome's sandbox doesn't start in this container: the browsers run without it, and the container is what holds a page")
	}
	way, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	h.proxy = "http://" + way.Addr().String()
	out2 := &http.Server{Handler: proxy(), ReadHeaderTimeout: 10 * time.Second}
	go out2.Serve(way)
	defer out2.Close()

	listener, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return err
	}
	server := &http.Server{Handler: h.routes(), ReadHeaderTimeout: 10 * time.Second}
	errs := make(chan error, 1)
	go func() { errs <- server.Serve(listener) }()
	log.Printf("the browsers' host is listening on %s: Chrome %s, sandbox %v", listener.Addr(), h.version, h.sandbox)
	select {
	case err = <-errs:
	case <-ctx.Done():
	}
	server.Close()
	h.mu.Lock()
	all := make([]*chrome, 0, len(h.running))
	for _, c := range h.running {
		all = append(all, c)
	}
	h.mu.Unlock()
	var wg sync.WaitGroup
	for _, c := range all {
		wg.Go(func() { c.stop() })
	}
	wg.Wait()
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return err
}

// probe tells whether Chrome starts with its sandbox, which needs what most
// containers don't give.
func (h *Host) probe(ctx context.Context) bool {
	dir, err := os.MkdirTemp(filepath.Join(h.cfg.Data, "tmp"), "probe")
	if err != nil {
		return false
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, h.cfg.Chrome, "--headless=new", "--disable-gpu", "--disable-dev-shm-usage",
		"--user-data-dir="+dir, "--dump-dom", "data:text/html,<p>nexus</p>").Output()
	return err == nil && bytes.Contains(out, []byte("nexus"))
}

func (h *Host) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", h.health)
	mux.HandleFunc("GET /v1/browsers", h.list)
	mux.HandleFunc("POST /v1/browsers/{slug}/start", h.start)
	mux.HandleFunc("POST /v1/browsers/{slug}/stop", h.stop)
	mux.HandleFunc("GET /v1/browsers/{slug}/cdp", h.relay)
	mux.HandleFunc("DELETE /v1/browsers/{slug}", h.remove)
	mux.HandleFunc("POST /v1/browsers/{slug}/copy", h.copy)
	mux.HandleFunc("PUT /v1/browsers/{slug}/upload", h.upload)
	mux.HandleFunc("GET /v1/browsers/{slug}/downloads/{id}", h.downloaded)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		given := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(given), []byte(h.cfg.Token)) != 1 {
			answer(w, http.StatusUnauthorized, map[string]string{"error": "the token is wrong"})
			return
		}
		if slug := slugOf(r); slug != "" && !slugs.MatchString(slug) {
			answer(w, http.StatusBadRequest, map[string]string{"error": "invalid slug"})
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// slugOf is the browser a request is about, read from its path: the check
// runs before the routes are matched.
func slugOf(r *http.Request) string {
	rest, ok := strings.CutPrefix(r.URL.Path, "/v1/browsers/")
	if !ok {
		return ""
	}
	slug, _, _ := strings.Cut(rest, "/")
	if slug == "" {
		return "/"
	}
	return slug
}

func answer(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// Health is how the host is.
type Health struct {
	Chrome      string `json:"chrome"`
	Sandbox     bool   `json:"sandbox"`
	Memory      int64  `json:"memory"`       // bytes the container uses, without the files the system lets go when it needs room
	MemoryLimit int64  `json:"memory_limit"` // 0: none
	DiskFree    int64  `json:"disk_free"`
}

// idleFiles is, in a memory.stat, what is kept of files that nobody used
// lately: it isn't in the way of anything.
func idleFiles(stat string) int64 {
	for line := range strings.Lines(stat) {
		if of, ok := strings.CutPrefix(line, "inactive_file "); ok {
			n, _ := strconv.ParseInt(strings.TrimSpace(of), 10, 64)
			return n
		}
	}
	return 0
}

func (h *Host) health(w http.ResponseWriter, _ *http.Request) {
	out := Health{Chrome: h.version, Sandbox: h.sandbox}
	stat, _ := os.ReadFile("/sys/fs/cgroup/memory.stat")
	out.Memory = max(0, number("/sys/fs/cgroup/memory.current")-idleFiles(string(stat)))
	out.MemoryLimit = number("/sys/fs/cgroup/memory.max")
	out.DiskFree, _ = h.diskFree()
	answer(w, http.StatusOK, out)
}

// diskFree is how many bytes the disk with the browsers' data still takes,
// if the system tells.
func (h *Host) diskFree() (int64, bool) {
	var st syscall.Statfs_t
	if syscall.Statfs(h.cfg.Data, &st) != nil {
		return 0, false
	}
	return int64(st.Bavail) * st.Bsize, true
}

func number(path string) int64 {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	n, _ := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	return n
}

// Browser is a browser that has data here.
type Browser struct {
	Slug      string     `json:"slug"`
	Running   bool       `json:"running"`
	StartedAt *time.Time `json:"started_at,omitempty"`
	Memory    int64      `json:"memory"` // bytes its processes use, 0 if it isn't running
	Disk      int64      `json:"disk"`   // bytes of its saved data
}

func (h *Host) list(w http.ResponseWriter, _ *http.Request) {
	entries, _ := os.ReadDir(filepath.Join(h.cfg.Data, "profiles"))
	out := []Browser{}
	for _, e := range entries {
		if !e.IsDir() || !slugs.MatchString(e.Name()) {
			continue
		}
		b := Browser{Slug: e.Name(), Disk: h.size(e.Name())}
		h.mu.Lock()
		c := h.running[e.Name()]
		h.mu.Unlock()
		if c != nil {
			b.Running, b.StartedAt, b.Memory = true, &c.started, memoryOf(c.cmd.Process.Pid)
		}
		out = append(out, b)
	}
	answer(w, http.StatusOK, out)
}

// size is the bytes of a browser's data, counted at most once a minute.
func (h *Host) size(slug string) int64 {
	h.mu.Lock()
	s, ok := h.sizes[slug]
	h.mu.Unlock()
	if ok && time.Since(s.at) < time.Minute {
		return s.bytes
	}
	var total int64
	filepath.WalkDir(filepath.Join(h.cfg.Data, "profiles", slug), func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	h.mu.Lock()
	h.sizes[slug] = sized{total, time.Now()}
	h.mu.Unlock()
	return total
}

// memoryOf adds up what the processes of a group use, sharing what they
// share: Chrome is a dozen processes that map the same program.
func memoryOf(group int) int64 {
	entries, _ := os.ReadDir("/proc")
	var total int64
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		stat, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		// pid (comm) state ppid pgrp: comm may have spaces and brackets.
		i := bytes.LastIndexByte(stat, ')')
		fields := strings.Fields(string(stat[i+1:]))
		if i < 0 || len(fields) < 3 || fields[2] != strconv.Itoa(group) {
			continue
		}
		rollup, err := os.ReadFile("/proc/" + e.Name() + "/smaps_rollup")
		if err != nil {
			continue
		}
		for line := range strings.SplitSeq(string(rollup), "\n") {
			if f := strings.Fields(line); len(f) >= 2 && f[0] == "Pss:" {
				kb, _ := strconv.ParseInt(f[1], 10, 64)
				total += kb << 10
			}
		}
	}
	return total
}

func (h *Host) start(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.running[slug] != nil {
		answer(w, http.StatusOK, map[string]bool{"started": false})
		return
	}
	c, err := h.launch(slug, r.URL.Query().Get("notifications") == "1")
	if err != nil {
		log.Printf("browser %s: %v", slug, err)
		answer(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	h.running[slug] = c
	go func() {
		<-c.exited
		h.mu.Lock()
		if h.running[slug] == c {
			delete(h.running, slug)
		}
		h.mu.Unlock()
	}()
	answer(w, http.StatusOK, map[string]bool{"started": true})
}

// launch starts the Chrome of a browser, with its saved data. With
// notifications, its sites may show them without asking; else none may.
func (h *Host) launch(slug string, notifications bool) (*chrome, error) {
	profile := filepath.Join(h.cfg.Data, "profiles", slug)
	if err := os.MkdirAll(profile, 0o700); err != nil {
		return nil, err
	}
	if err := allowNotifications(profile, notifications); err != nil {
		return nil, err
	}
	// Chrome's own lock names the container that held it, which is gone.
	if locks, _ := filepath.Glob(filepath.Join(profile, "Singleton*")); locks != nil {
		for _, l := range locks {
			os.Remove(l)
		}
	}
	major, _, _ := strings.Cut(h.version, ".")
	args := []string{
		"--headless=new", "--remote-debugging-pipe", "--user-data-dir=" + profile,
		fmt.Sprintf("--window-size=%d,%d", width, height), "--lang=pt-BR", "--accept-lang=pt-BR,pt,en", "--password-store=basic",
		"--no-first-run", "--no-default-browser-check", "--disable-sync", "--disable-component-update",
		"--disable-background-networking", "--disable-dev-shm-usage",
		// With no graphics card, pages are drawn by the processor, and WebGL, which
		// photo editors need, only works if it is asked for. --disable-gpu would
		// take it away, and --use-angle=swiftshader would draw whole pages that way,
		// at half the speed.
		"--enable-unsafe-swiftshader",
		// A page that draws too much ends the process that draws, and after a few
		// times Chrome would end itself, with everyone's tabs.
		"--disable-gpu-process-crash-limit",
		"--disable-blink-features=AutomationControlled",
		// Chrome's own windows open over the page: no picture shows them, and
		// they take every click and key. Without the one to sign in with an
		// account of another site, sites open a page to sign in, as they did
		// before it; nor is there one to show a document of a phone's wallet, or
		// one to pay. policy.json refuses the one that shares the screen, and
		// the one that asks to open an app, of the apps it names.
		"--disable-features=FedCm,WebIdentityDigitalCredentials,WebIdentityDigitalCredentialsCreation,WebPayments",
		// A tab that nobody looks at goes on as if someone did: a script that
		// watches a page there isn't slowed down.
		"--disable-background-timer-throttling", "--disable-backgrounding-occluded-windows", "--disable-renderer-backgrounding",
		"--proxy-server=" + h.proxy, "--proxy-bypass-list=<-loopback>", "--disable-quic",
		"--disk-cache-dir=" + filepath.Join(h.cfg.Data, "cache", slug), "--disk-cache-size=104857600",
		// Headless Chrome says so in its name, and sites refuse it for that alone.
		"--user-agent=Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/" + major + ".0.0.0 Safari/537.36",
	}
	if !h.sandbox {
		args = append(args, "--no-sandbox")
	}
	toRead, toWrite, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	fromRead, fromWrite, err := os.Pipe()
	if err != nil {
		toRead.Close()
		toWrite.Close()
		return nil, err
	}
	cmd := exec.Command(h.cfg.Chrome, args...)
	cmd.ExtraFiles = []*os.File{toRead, fromWrite} // 3 and 4 there: what Chrome reads and writes
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// On Linux Chrome takes its language from here, not from --lang.
	cmd.Env = append(os.Environ(), "LANGUAGE=pt_BR:pt:en", "LANG=pt_BR.UTF-8")
	err = cmd.Start()
	toRead.Close()
	fromWrite.Close()
	if err != nil {
		toWrite.Close()
		fromRead.Close()
		return nil, err
	}
	c := &chrome{slug: slug, cmd: cmd, started: time.Now(), exited: make(chan struct{}), sessions: map[string]bool{}, own: ownIDs,
		pipes: cdp.NewPipes(fromRead, toWrite, func() error { toWrite.Close(); return fromRead.Close() })}
	go c.read()
	os.RemoveAll(h.downloads(slug)) // of the Chrome before, whose names are lost
	if err := c.download(mkdir(h.downloads(slug))); err != nil {
		log.Printf("browser %s: its downloads: %v", slug, err)
	}
	go func() {
		cmd.Wait()
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // what it left behind
		c.pipes.Close()
		close(c.exited)
		log.Printf("browser %s: Chrome ended", slug)
	}()
	log.Printf("browser %s: Chrome started", slug)
	return c, nil
}

// allowNotifications writes in a profile's preferences whether its sites may
// show notifications: 1 lets every site, without the question nobody would
// be there to answer, and 2 lets none. Chrome reads it when it starts, and
// keeps it while Nexus is away.
func allowNotifications(profile string, allow bool) error {
	dir := filepath.Join(profile, "Default")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	file := filepath.Join(dir, "Preferences")
	prefs := map[string]any{}
	if raw, err := os.ReadFile(file); err == nil {
		read := json.NewDecoder(bytes.NewReader(raw))
		read.UseNumber() // Chrome's numbers stay as they were written
		if read.Decode(&prefs) != nil {
			prefs = map[string]any{} // Chrome makes it again from what it can
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	inner := func(m map[string]any, key string) map[string]any {
		next, ok := m[key].(map[string]any)
		if !ok {
			next = map[string]any{}
			m[key] = next
		}
		return next
	}
	setting := 2
	if allow {
		setting = 1
	}
	inner(inner(prefs, "profile"), "default_content_setting_values")["notifications"] = setting
	raw, err := json.Marshal(prefs)
	if err != nil {
		return err
	}
	return os.WriteFile(file, raw, 0o600)
}

// read passes what Chrome says on to Nexus, when it is listening.
func (c *chrome) read() {
	for {
		raw, err := c.pipes.Read(context.Background())
		if err != nil {
			c.mu.Lock()
			if c.client != nil {
				c.client.Close(websocket.StatusGoingAway, "Chrome ended")
				c.client = nil
			}
			c.mu.Unlock()
			return
		}
		if bytes.Contains(raw, []byte(`"Target.attachedToTarget"`)) || bytes.Contains(raw, []byte(`"Target.detachedFromTarget"`)) {
			var m struct {
				Method string `json:"method"`
				Params struct {
					SessionID string `json:"sessionId"`
				} `json:"params"`
			}
			if json.Unmarshal(raw, &m) == nil && m.Params.SessionID != "" {
				c.mu.Lock()
				if m.Method == "Target.attachedToTarget" {
					c.sessions[m.Params.SessionID] = true
				} else if m.Method == "Target.detachedFromTarget" {
					delete(c.sessions, m.Params.SessionID)
				}
				c.mu.Unlock()
			}
		}
		if own(raw) {
			continue
		}
		c.mu.Lock()
		c.note(raw)
		client := c.client
		c.mu.Unlock()
		if client == nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		err = client.Write(ctx, websocket.MessageText, raw)
		cancel()
		if err != nil {
			client.Close(websocket.StatusPolicyViolation, "too slow")
		}
	}
}

// own tells an answer to one of the host's own calls, which Nexus mustn't get.
func own(raw []byte) bool {
	if !bytes.HasPrefix(raw, []byte(`{"id":`)) {
		return false
	}
	var m struct {
		ID int64 `json:"id"`
	}
	return json.Unmarshal(raw, &m) == nil && m.ID >= ownIDs
}

// relay is the conversation between Nexus and a browser. There is one at a
// time: a new one ends the one before.
func (h *Host) relay(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	c := h.running[r.PathValue("slug")]
	h.mu.Unlock()
	if c == nil {
		answer(w, http.StatusConflict, map[string]string{"error": "the browser isn't running"})
		return
	}
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	conn.SetReadLimit(cdp.MaxMessage)
	c.mu.Lock()
	if c.client != nil {
		c.client.Close(websocket.StatusGoingAway, "another connection took over")
	}
	c.forget()
	c.retell(r.Context(), conn) // before anything new, which waits for c.mu
	c.client = conn
	c.mu.Unlock()
	for {
		_, raw, err := conn.Read(r.Context())
		if err != nil {
			break
		}
		if c.pipes.Write(r.Context(), raw) != nil {
			break
		}
	}
	conn.Close(websocket.StatusNormalClosure, "")
	c.mu.Lock()
	if c.client == conn {
		c.client = nil
		c.forget()
	}
	c.mu.Unlock()
}

// forget detaches from the tabs the last conversation was attached to: what
// it had turned on in them, like a screencast, would go on for nobody.
// The caller holds c.mu.
func (c *chrome) forget() {
	for session := range c.sessions {
		c.own++
		raw, _ := json.Marshal(map[string]any{"id": c.own, "method": "Target.detachFromTarget", "params": map[string]string{"sessionId": session}})
		c.pipes.Write(context.Background(), raw)
	}
	c.sessions = map[string]bool{}
}

func (h *Host) stop(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	c := h.running[r.PathValue("slug")]
	h.mu.Unlock()
	if c != nil {
		c.stop()
	}
	answer(w, http.StatusOK, map[string]bool{"stopped": c != nil})
}

// stop asks Chrome to end, which is when it writes what it had to save, and
// ends it if it doesn't.
func (c *chrome) stop() {
	c.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-c.exited:
	case <-time.After(stopGrace):
		syscall.Kill(-c.cmd.Process.Pid, syscall.SIGKILL)
		<-c.exited
	}
}

// MaxUpload is the most a file put in a page may have: a long video.
const MaxUpload = 300 << 20

// MaxDownload is the most a file taken from a page may have.
const MaxDownload = MaxUpload

// spareDisk is what a file put in a page leaves free in the disk, which the
// browsers' logins are in too.
const spareDisk = 2 << 30

// uploadsKept is how long a file put in a page stays in the host: a page
// reads it when the form is sent, which is soon after.
const uploadsKept = time.Hour

// upload keeps a file that a page of a browser is about to get, in a folder
// of its own, and answers where it is, for Chrome to read.
func (h *Host) upload(w http.ResponseWriter, r *http.Request) {
	slug, name := r.PathValue("slug"), r.URL.Query().Get("name")
	if name == "" || name != filepath.Base(name) || name == "." || name == ".." || len(name) > 200 || strings.ContainsAny(name, "\x00") {
		answer(w, http.StatusBadRequest, map[string]string{"error": "invalid file name"})
		return
	}
	if r.ContentLength > MaxUpload {
		answer(w, http.StatusRequestEntityTooLarge, map[string]string{"error": fmt.Sprintf("a file has up to %d MB", MaxUpload>>20)})
		return
	}
	if free, ok := h.diskFree(); ok && free-max(0, r.ContentLength) < spareDisk {
		answer(w, http.StatusInsufficientStorage, map[string]string{"error": fmt.Sprintf("the browsers' disk has %d MB free, too little for this file", free>>20)})
		return
	}
	dir, err := os.MkdirTemp(mkdir(filepath.Join(h.cfg.Data, "tmp", "uploads", slug)), "")
	if err != nil {
		answer(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	path := filepath.Join(dir, name)
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err == nil {
		var n int64
		n, err = io.Copy(out, io.LimitReader(r.Body, MaxUpload+1))
		err = errors.Join(err, out.Close())
		if err == nil && n > MaxUpload {
			os.RemoveAll(dir)
			answer(w, http.StatusRequestEntityTooLarge, map[string]string{"error": fmt.Sprintf("a file has up to %d MB", MaxUpload>>20)})
			return
		}
	}
	if err != nil {
		os.RemoveAll(dir)
		answer(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	time.AfterFunc(uploadsKept, func() { os.RemoveAll(dir) })
	answer(w, http.StatusOK, map[string]string{"path": path})
}

// mkdir makes a folder and its parents, and returns it.
func mkdir(dir string) string {
	os.MkdirAll(dir, 0o700)
	return dir
}

// copy makes another browser out of what one saved, its logins above all.
// The one copied may not be running, so that Chrome has written everything,
// and the new one must have nothing saved yet.
func (h *Host) copy(w http.ResponseWriter, r *http.Request) {
	from, to := r.PathValue("slug"), r.URL.Query().Get("to")
	if !slugs.MatchString(to) || to == from {
		answer(w, http.StatusBadRequest, map[string]string{"error": "invalid slug to copy to"})
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.running[from] != nil || h.running[to] != nil {
		answer(w, http.StatusConflict, map[string]string{"error": "the browser is running: stop it first"})
		return
	}
	source, target := filepath.Join(h.cfg.Data, "profiles", from), filepath.Join(h.cfg.Data, "profiles", to)
	if _, err := os.Stat(target); err == nil {
		answer(w, http.StatusConflict, map[string]string{"error": "there is already a browser saved as " + to})
		return
	}
	if _, err := os.Stat(source); errors.Is(err, fs.ErrNotExist) {
		answer(w, http.StatusOK, map[string]bool{"copied": false}) // nothing saved yet
		return
	}
	// Into a folder of its own first, so that a copy cut halfway is never
	// taken for a browser.
	partial := filepath.Join(h.cfg.Data, "tmp", "copy-"+to)
	os.RemoveAll(partial)
	if err := copyTree(source, partial); err != nil {
		os.RemoveAll(partial)
		answer(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if err := os.Rename(partial, target); err != nil {
		os.RemoveAll(partial)
		answer(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	answer(w, http.StatusOK, map[string]bool{"copied": true})
}

// copyTree copies a Chrome profile: its folders and files, without the
// links Chrome makes to say it is running.
func copyTree(from, to string) error {
	return filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, path)
		dest := filepath.Join(to, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(dest, info.Mode().Perm()|0o700)
		case !info.Mode().IsRegular(): // SingletonLock and the like
			return nil
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm())
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}

// remove stops a browser and deletes what it saved: its logins are lost.
func (h *Host) remove(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	h.mu.Lock()
	c := h.running[slug]
	h.mu.Unlock()
	if c != nil {
		c.stop()
	}
	var err error
	for _, dir := range []string{"profiles", "cache"} {
		err = errors.Join(err, os.RemoveAll(filepath.Join(h.cfg.Data, dir, slug)))
	}
	h.mu.Lock()
	delete(h.sizes, slug)
	h.mu.Unlock()
	err = errors.Join(err, os.RemoveAll(h.downloads(slug)))
	if err != nil {
		answer(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	answer(w, http.StatusOK, map[string]bool{"removed": true})
}
