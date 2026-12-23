package host

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/coder/websocket"
)

const (
	// downloadsKept is how long what a page downloaded stays in the host,
	// for Nexus to take it to the files.
	downloadsKept = 6 * time.Hour
	// downloadsMost is the most that the downloads of a browser take: over
	// it, the oldest go.
	downloadsMost = 2 << 30
)

// downloadIDs are the names Chrome gives to what it downloads.
var downloadIDs = regexp.MustCompile(`^[0-9A-Fa-f-]{32,40}$`)

func (h *Host) downloads(slug string) string {
	return filepath.Join(h.cfg.Data, "tmp", "downloads", slug)
}

// download tells a Chrome that just started to keep what its pages download
// in a folder of the browser, each file by an id, and to tell of each one.
// The host does it, not Nexus, so that it holds while Nexus restarts.
func (c *chrome) download(dir string) error {
	c.mu.Lock()
	c.own++
	raw, _ := json.Marshal(map[string]any{"id": c.own, "method": "Browser.setDownloadBehavior",
		"params": map[string]any{"behavior": "allowAndName", "downloadPath": dir, "eventsEnabled": true}})
	c.mu.Unlock()
	return c.pipes.Write(context.Background(), raw)
}

// fetched is a download, in Chrome's words: that it began, and the last that
// was told of how it goes.
type fetched struct {
	id              string
	began, progress []byte
}

// fetchedMost are the downloads of a browser that are remembered.
const fetchedMost = 20

// note keeps what Chrome tells of a download, to tell it again to a Nexus
// that comes back: it may have been away meanwhile. The caller holds c.mu.
func (c *chrome) note(raw []byte) {
	if !bytes.Contains(raw, []byte(`"Browser.download`)) {
		return
	}
	var m struct {
		Method string         `json:"method"`
		Params map[string]any `json:"params"`
	}
	if json.Unmarshal(raw, &m) != nil {
		return
	}
	id, _ := m.Params["guid"].(string)
	switch m.Method {
	case "Browser.downloadWillBegin":
		m.Params["at"] = time.Now().UnixMilli()
		began, err := json.Marshal(m)
		if err != nil {
			return
		}
		c.files = append(c.files, &fetched{id: id, began: began})
		if len(c.files) > fetchedMost {
			c.files = slices.Delete(c.files, 0, len(c.files)-fetchedMost)
		}
	case "Browser.downloadProgress":
		for _, f := range c.files {
			if f.id == id {
				f.progress = slices.Clone(raw)
			}
		}
	}
}

// retell tells a Nexus that just came of the downloads so far. The caller
// holds c.mu.
func (c *chrome) retell(ctx context.Context, to *websocket.Conn) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for _, f := range c.files {
		for _, raw := range [][]byte{f.began, f.progress} {
			if raw != nil && to.Write(ctx, websocket.MessageText, raw) != nil {
				return
			}
		}
	}
}

// downloaded gives a file that a page downloaded.
func (h *Host) downloaded(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !downloadIDs.MatchString(id) {
		answer(w, http.StatusBadRequest, map[string]string{"error": "invalid id"})
		return
	}
	f, err := os.Open(filepath.Join(h.downloads(r.PathValue("slug")), id))
	if err != nil {
		answer(w, http.StatusNotFound, map[string]string{"error": "the file isn't here any more"})
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, "", time.Time{}, f)
}

// sweep deletes, every minute until ctx ends, the downloads that are old and
// those that take too much room.
func (h *Host) sweep(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		dirs, _ := filepath.Glob(h.downloads("*"))
		for _, dir := range dirs {
			free, known := h.diskFree()
			short := int64(0)
			if known {
				short = max(0, spareDisk-free)
			}
			tidy(dir, time.Now().Add(-downloadsKept), downloadsMost, short)
		}
	}
}

// tidy deletes the files of a folder last written before a time, and then
// the oldest until the rest takes at most most bytes and short more are free.
func tidy(dir string, before time.Time, most, short int64) {
	entries, _ := os.ReadDir(dir)
	var kept []fs.FileInfo
	total := int64(0)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
			kept = append(kept, info)
			total += info.Size()
		}
	}
	slices.SortFunc(kept, func(a, b fs.FileInfo) int { return a.ModTime().Compare(b.ModTime()) })
	for _, f := range kept {
		if !f.ModTime().Before(before) && total <= most && short <= 0 {
			return
		}
		if err := os.Remove(filepath.Join(dir, f.Name())); err != nil {
			log.Printf("downloads: %v", err)
			continue
		}
		total -= f.Size()
		short -= f.Size()
	}
}
