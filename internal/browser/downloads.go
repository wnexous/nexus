package browser

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"nexus/internal/browser/cdp"
	"nexus/internal/browser/host"
	"nexus/internal/files"
)

// What a page downloads goes to a folder of the browsers' host, and from
// there to the files, or to the computer of a person, when someone asks.

// Download is a file that a page downloaded.
type Download struct {
	N     int       `json:"n"` // what agents and people call it
	Name  string    `json:"name"`
	Size  int64     `json:"size"` // in bytes, 0 while it isn't known
	Got   int64     `json:"got"`
	State string    `json:"state"` // coming, ready or failed
	Tab   int       `json:"tab"`   // where it came from, 0 if that tab is gone
	At    time.Time `json:"at"`

	id    string // Chrome's
	frame string // of the page it came from
	tab   *Tab
	who   string // who drove the tab then
	why   string // why it failed
	taken string // where in the files it went last
}

const (
	downloadsTold = 20               // the downloads of a browser that are remembered
	arriveWait    = 60 * time.Second // for one that is coming to be whole
)

// startWait is how long a download has to begin: after the click, a page may
// take a while to make the file.
var startWait = 15 * time.Second

// begun is Chrome telling that a page started to download a file.
func (b *Browser) begun(e cdp.Event) {
	var p struct {
		Frame string `json:"frameId"`
		ID    string `json:"guid"`
		Name  string `json:"suggestedFilename"`
		At    int64  `json:"at"` // of one from before Nexus came back, told again by the host
	}
	if json.Unmarshal(e.Params, &p) != nil || p.ID == "" {
		return
	}
	b.mu.Lock()
	t := b.byTarget(p.Frame) // the page's own frame has the name of its tab
	if t == nil {
		t = b.framed[p.Frame]
	}
	if t == nil {
		t = b.current
	}
	b.downloaded++
	d := &Download{N: b.downloaded, Name: fileName(p.Name), State: "coming", At: time.Now(), id: p.ID, frame: p.Frame, tab: t}
	if p.At > 0 {
		d.At = time.UnixMilli(p.At)
	}
	if t != nil {
		d.who = t.driven()
	}
	b.downloads = append(b.downloads, d)
	if len(b.downloads) > downloadsTold {
		b.downloads = slices.Delete(b.downloads, 0, len(b.downloads)-downloadsTold)
	}
	b.mu.Unlock()
	b.changed()
}

// arrived is Chrome telling how much of a download came.
func (b *Browser) arrived(e cdp.Event) {
	var p struct {
		ID    string  `json:"guid"`
		Total float64 `json:"totalBytes"`
		Got   float64 `json:"receivedBytes"`
		State string  `json:"state"`
	}
	if json.Unmarshal(e.Params, &p) != nil {
		return
	}
	b.mu.Lock()
	i := slices.IndexFunc(b.downloads, func(d *Download) bool { return d.id == p.ID })
	if i < 0 {
		b.mu.Unlock()
		return
	}
	d := b.downloads[i]
	was := d.State
	d.Size, d.Got = max(0, int64(p.Total)), int64(p.Got)
	switch {
	case p.State == "completed":
		d.State, d.Size = "ready", d.Got
	case p.State == "canceled":
		d.State = "failed"
		d.why = cmp.Or(d.why, "it was cut short")
	case d.why == "" && max(d.Size, d.Got) > host.MaxDownload:
		d.why = fmt.Sprintf("it has more than %d MB", host.MaxDownload>>20)
		go b.call(context.Background(), "", "Browser.cancelDownload", map[string]string{"guid": d.id}, nil)
	}
	tell := d.State != was || time.Since(b.progress) > time.Second
	if tell {
		b.progress = time.Now()
	}
	b.mu.Unlock()
	if tell {
		b.changed()
	}
}

// fileName is a name that a page gives to a file, safe as the last part of
// a path.
func fileName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f || r == '/' || r == '\\' {
			return '_'
		}
		return r
	}, strings.ToValidUTF8(name, "_"))
	name = strings.TrimSpace(name)
	if name == "" || strings.Trim(name, ".") == "" {
		return "download"
	}
	for len(name) > 150 { // the end says what it is
		_, name, _ = strings.Cut(name, string([]rune(name)[:1]))
	}
	return name
}

// told is a download in a few words.
func (d *Download) told() string {
	switch s := fmt.Sprintf("%d %q", d.N, short(d.Name, 80)); d.State {
	case "ready":
		return s + " (" + size(d.Size) + ", ready)"
	case "failed":
		return s + " (failed: " + d.why + ")"
	default:
		if d.Size > 0 {
			return s + " (coming, " + size(d.Got) + " of " + size(d.Size) + ")"
		}
		return s + " (coming, " + size(d.Got) + " so far)"
	}
}

func size(n int64) string {
	if n < 1<<20 {
		return fmt.Sprintf("%d KB", (n+1023)>>10)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
}

// ofTab lists the last downloads of a tab, the newest first, for who reads
// its page.
func (b *Browser) ofTab(t *Tab) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []string
	for _, d := range slices.Backward(b.downloads) {
		if d.tab == t && len(out) < 5 {
			out = append(out, d.told())
		}
	}
	return strings.Join(out, " | ")
}

// pick finds a download by its number, or for 0 the last one of who, of the
// tab they are in or that began while they drove, that didn't go to the files
// yet: the one they just asked the page for may not have begun. The caller
// holds b.mu.
func (b *Browser) pick(who string, n int) *Download {
	for _, d := range slices.Backward(b.downloads) {
		if d.N == n || n == 0 && d.taken == "" && (d.who == who || d.tab != nil && d.tab == b.at[who]) {
			return d
		}
	}
	return nil
}

// Downloaded opens a file that a page downloaded: the one with a number, or
// the last one of who for 0. It waits a while for one that is on its way.
// Whoever asks closes it.
func (m *Manager) Downloaded(ctx context.Context, who, slug string, n int) (Download, io.ReadCloser, error) {
	b := m.Get(slug)
	if b == nil {
		return Download{}, nil, Mistake("the browser is closed, and what its pages downloaded is gone with it: open the page and download the file again")
	}
	since := time.Now()
	for {
		b.mu.Lock()
		var d Download
		at := b.pick(who, n)
		if at != nil {
			d = *at
		}
		var others []string
		for _, o := range b.downloads {
			if o.taken != "" {
				others = append(others, o.told()+" in "+o.taken+" already")
			} else {
				others = append(others, o.told())
			}
		}
		b.mu.Unlock()
		waited := time.Since(since)
		switch {
		case at == nil && (n != 0 || waited > startWait):
			what := "nothing new was downloaded in your tab: click what downloads the file first, or give the number of a download"
			if n != 0 {
				what = fmt.Sprintf("there is no download %d", n)
			}
			if len(others) > 0 {
				what += ". The downloads of this browser are: " + strings.Join(others, " | ")
			}
			return d, nil, Mistake(what)
		case d.State == "failed":
			return d, nil, Mistake(fmt.Sprintf("the download failed: %s. Try it again in the page", d.why))
		case d.State == "coming" && waited > arriveWait:
			return d, nil, Mistake("the file is still coming: " + d.told() + ". Ask for it again in a while")
		case d.State == "ready":
			body, err := m.fetch(ctx, slug, d.id)
			return d, body, err
		}
		select {
		case <-ctx.Done():
			return d, nil, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// fetch asks the host for a file that a page downloaded.
func (m *Manager) fetch(ctx context.Context, slug, id string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.url+"/v1/browsers/"+slug+"/downloads/"+id, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+m.token)
	resp, err := m.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		log.Printf("browsers: %v", err)
		return nil, ErrDown
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound {
			return nil, Mistake("the file is gone: what a page downloads is kept for a few hours. Download it again in the page")
		}
		return nil, fmt.Errorf("the browsers' host answered %d for a download", resp.StatusCode)
	}
	return resp.Body, nil
}

// SaveDownload puts a file that a page downloaded in the files, and says
// where. A file that ends with / is a folder: there it keeps its own name,
// and takes the place of no other.
func (m *Manager) SaveDownload(ctx context.Context, who, slug string, n int, file string, store files.Files) (string, error) {
	file = strings.TrimSpace(file)
	if file == "" {
		return "", Mistake("give file, the path in the files where it goes, or a folder, ending with /, to keep its name")
	}
	d, body, err := m.Downloaded(ctx, who, slug, n)
	if err != nil {
		return "", err
	}
	defer body.Close()
	if strings.HasSuffix(file, "/") {
		if file, err = freeName(ctx, store, file, d.Name); err != nil {
			return "", err
		}
	}
	// Through a file of this machine: a long video isn't held whole.
	kept, err := os.CreateTemp("", "nexus-download-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(kept.Name())
	defer kept.Close()
	got, err := io.Copy(kept, io.LimitReader(body, host.MaxDownload+1))
	switch {
	case err != nil:
		return "", err
	case got > host.MaxDownload:
		return "", Mistake(fmt.Sprintf("the file has more than %d MB", host.MaxDownload>>20))
	case got != d.Size:
		return "", fmt.Errorf("the download came cut: %d of %d bytes", got, d.Size)
	}
	head := make([]byte, 512)
	h, _ := kept.ReadAt(head, 0)
	if _, err := kept.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	kind := files.TypeOf(file, head[:h])
	version, err := store.Keep(ctx, file, kept, got, kind)
	if err != nil {
		return "", err
	}
	if b := m.Get(slug); b != nil {
		b.mu.Lock()
		for _, o := range b.downloads {
			if o.id == d.id {
				o.taken = file
			}
		}
		b.mu.Unlock()
	}
	m.record(slug, who, "download", "", d.Name+" → "+file)
	return fmt.Sprintf("ok, download %d, %q, begun %s ago, is in %s: %d bytes, %s, version %s",
		d.N, d.Name, time.Since(d.At).Round(time.Second), file, got, kind, version), nil
}

// freeName is a path for a file in a folder that no other file has.
func freeName(ctx context.Context, store files.Files, dir, name string) (string, error) {
	dir, ext := strings.TrimPrefix(dir, "/"), path.Ext(name)
	there, err := store.List(ctx, dir+strings.TrimSuffix(name, ext))
	if err != nil {
		return "", err
	}
	for i := 1; ; i++ {
		as := dir + name
		if i > 1 {
			as = fmt.Sprintf("%s%s (%d)%s", dir, strings.TrimSuffix(name, ext), i, ext)
		}
		if !slices.ContainsFunc(there, func(f files.Info) bool { return f.Path == as }) {
			return as, nil
		}
	}
}
