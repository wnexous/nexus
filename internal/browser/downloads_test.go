package browser

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"nexus/internal/browser/host"
	"nexus/internal/db"
	"nexus/internal/db/dbtest"
	"nexus/internal/files"
)

func TestFileName(t *testing.T) {
	for name, want := range map[string]string{
		"clipe.mp4": "clipe.mp4", "": "download", "..": "download", "../a/b.txt": ".._a_b.txt", "a\nb\\c": "a_b_c",
		strings.Repeat("é", 100) + ".mp4": strings.Repeat("é", 73) + ".mp4",
	} {
		if got := fileName(name); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}

// TestNewDownload gives, without a number, only what wasn't taken yet: of a
// page that is still making the second file, not the first again.
func TestNewDownload(t *testing.T) {
	defer func(was time.Duration) { startWait = was }(startWait)
	startWait = 600 * time.Millisecond
	pool := dbtest.New(t)
	ctx := t.Context()
	if err := db.New(pool).CreateBrowser(ctx, db.CreateBrowserParams{Slug: "videos", Name: "Vídeos", IdleMinutes: 15}); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "scene "+path.Base(r.URL.Path))
	}))
	defer server.Close()
	m := New(pool, server.URL, "token")
	tab := &Tab{n: 1}
	b := &Browser{m: m, slug: "videos", tabs: []*Tab{tab}, at: map[string]*Tab{"agent:ana": tab}}
	m.open["videos"] = b
	add := func(n int, id string) {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.downloads = append(b.downloads, &Download{N: n, Name: "cena.mp4", Size: 7, State: "ready", At: time.Now(), id: id, tab: tab})
	}
	store := files.Files{Store: &files.Memory{}, Agent: "ana"}
	take := func(n int, want string) {
		t.Helper()
		said, err := m.SaveDownload(ctx, "agent:ana", "videos", n, "files/v/x.mp4", store)
		if err != nil {
			t.Fatal(err)
		}
		if f, _ := store.Read(ctx, "files/v/x.mp4"); string(f.Content) != want {
			t.Errorf("download %d gave %q, want %q (%s)", n, f.Content, want, said)
		}
	}
	add(1, "1")
	take(0, "scene 1")
	time.AfterFunc(300*time.Millisecond, func() { add(2, "2") }) // the page was still making it
	take(0, "scene 2")
	if _, err := m.SaveDownload(ctx, "agent:ana", "videos", 0, "files/v/x.mp4", store); err == nil ||
		!strings.Contains(err.Error(), `nothing new was downloaded`) || !strings.Contains(err.Error(), `1 "cena.mp4" (1 KB, ready) in files/v/x.mp4 already`) {
		t.Errorf("with nothing new: %v", err)
	}
	take(1, "scene 1") // by its number, again
}

// A page that makes a video and downloads it, as Gemini's does: from the page,
// from a frame in it, and in a tab that opens only for that.
const videoPage = `<!doctype html><html lang=pt><meta charset=utf-8><title>Vídeos</title><body>
<button onclick="save('clipe', 'clipe.mp4')">Baixar vídeo</button>
<button onclick="save('outro clipe', 'clipe.mp4')">Baixar o segundo</button>
<button onclick="aside('de outra aba', 'aba.bin')">Abrir para baixar</button>
<button onclick="save(new Uint8Array(301 << 20), 'filme.mp4')">Baixar o enorme</button>
<iframe srcdoc="<button onclick=&quot;const a = document.createElement('a'); a.href = window.URL.createObjectURL(new Blob(['do quadro'])); a.download = 'quadro.txt'; a.click()&quot;>Baixar do quadro</button>"></iframe>
<button onclick="document.querySelector('iframe').contentDocument.querySelector('button').click()">Clicar no quadro</button>
<script>
const make = (what) => URL.createObjectURL(new Blob([what], {type: 'application/octet-stream'}))
const save = (what, name) => { const a = document.createElement('a'); a.href = make(what); a.download = name; a.click() }
const aside = (what, name) => { const w = window.open(''), a = w.document.createElement('a'); a.href = make(what); a.download = name; w.document.body.append(a); a.click(); setTimeout(() => w.close(), 700) }
</script></body></html>`

// TestDownload takes what a page downloads to the files. It needs a
// browsers' host.
func TestDownload(t *testing.T) {
	where := os.Getenv("NEXUS_TEST_BROWSER_URL")
	if where == "" {
		t.Skip("NEXUS_TEST_BROWSER_URL is not set")
	}
	pool := dbtest.New(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err := db.New(pool).CreateBrowser(ctx, db.CreateBrowserParams{Slug: "videos", Name: "Vídeos", IdleMinutes: 15}); err != nil {
		t.Fatal(err)
	}
	m := New(pool, where, os.Getenv("NEXUS_TEST_BROWSER_TOKEN"))
	m.AllowLocal()
	m.Forget(ctx, "videos", User)
	defer m.Forget(context.Background(), "videos", User)
	store := files.Files{Store: &files.Memory{}, Agent: "ana"}
	defer func(was time.Duration) { startWait = was }(startWait)
	startWait = 2 * time.Second
	const ana, bia = "agent:ana", "agent:bia"
	text, err := m.Act(ctx, ana, "videos", Action{Kind: "open", URL: "data:text/html," + url.PathEscape(videoPage)})
	if err != nil {
		t.Fatal(err)
	}
	click := func(label string) {
		t.Helper()
		found := regexp.MustCompile(`\[(\d+)\] button "` + label + `"`).FindStringSubmatch(text)
		if found == nil {
			t.Fatalf("no %q in the page:\n%s", label, text)
		}
		ref, _ := strconv.Atoi(found[1])
		if text, err = m.Act(ctx, ana, "videos", Action{Kind: "click", Ref: ref}); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
	}
	has := func(file, want string) {
		t.Helper()
		if f, err := store.Read(ctx, file); err != nil || string(f.Content) != want {
			t.Errorf("%s has %q, %v; want %q", file, f.Content, err, want)
		}
	}
	take := func(who string, n int, file string) string {
		t.Helper()
		said, err := m.SaveDownload(ctx, who, "videos", n, file, store)
		if err != nil {
			t.Fatalf("download %d to %s: %v", n, file, err)
		}
		return said
	}
	var mistake Mistake
	if _, err := m.SaveDownload(ctx, ana, "videos", 0, "files/v/", store); !errors.As(err, &mistake) || !strings.Contains(err.Error(), "nothing new was downloaded") {
		t.Errorf("with nothing downloaded: %v", err)
	}
	click("Baixar vídeo")
	if said := take(ana, 0, "files/v/"); !strings.Contains(said, "files/v/clipe.mp4: 5 bytes") {
		t.Errorf("said %q", said)
	}
	has("files/v/clipe.mp4", "clipe")
	click("Baixar o segundo")
	time.Sleep(time.Second)
	take(ana, 0, "files/v/") // of the same name: it takes no other's place
	has("files/v/clipe.mp4", "clipe")
	has("files/v/clipe (2).mp4", "outro clipe")
	take(ana, 1, "files/v/primeiro.mp4")
	has("files/v/primeiro.mp4", "clipe")
	text, _ = m.Act(ctx, ana, "videos", Action{Kind: "read"})
	if !strings.Contains(text, `downloads of this tab: 2 "clipe.mp4" (1 KB, ready) | 1 "clipe.mp4" (1 KB, ready). browser_download`) {
		t.Errorf("the page's text doesn't tell of them:\n%s", text)
	}
	click("Clicar no quadro")
	time.Sleep(time.Second)
	take(ana, 0, "files/v/")
	has("files/v/quadro.txt", "do quadro")
	if text, err = m.Act(ctx, ana, "videos", Action{Kind: "read"}); err != nil {
		t.Fatal(err)
	}
	click("Abrir para baixar") // and that tab closes by itself
	time.Sleep(2 * time.Second)
	take(ana, 0, "files/v/")
	has("files/v/aba.bin", "de outra aba")
	// Another agent's last one isn't ana's, but it may name one.
	if _, err := m.Act(ctx, bia, "videos", Action{Kind: "open", URL: "data:text/html,<p>bia", NewTab: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SaveDownload(ctx, bia, "videos", 0, "files/v/", store); !errors.As(err, &mistake) || !strings.Contains(err.Error(), `1 "clipe.mp4"`) {
		t.Errorf("bia's last download: %v", err)
	}
	take(bia, 1, "files/v/bia.mp4")
	if _, err := m.SaveDownload(ctx, ana, "videos", 1, "outra/pasta.mp4", store); err == nil {
		t.Error("it went out of the files' folders")
	}
	if text, err = m.Act(ctx, ana, "videos", Action{Kind: "read"}); err != nil {
		t.Fatal(err)
	}
	click("Baixar o enorme")
	time.Sleep(time.Second)
	if _, err := m.SaveDownload(ctx, ana, "videos", 0, "files/v/", store); !errors.As(err, &mistake) || !strings.Contains(err.Error(), "300 MB") {
		t.Errorf("a file over %d MB: %v", host.MaxDownload>>20, err)
	}
	// Nexus restarts, and its downloads are still there.
	m = New(pool, where, os.Getenv("NEXUS_TEST_BROWSER_TOKEN"))
	m.AllowLocal()
	m.reconnect(ctx)
	if m.Get("videos") == nil {
		t.Fatal("the browser didn't come back")
	}
	m.Get("videos").mu.Lock()
	for _, tab := range m.Get("videos").tabs { // ana goes on in her tab
		if strings.HasPrefix(tab.title, "Vídeos") {
			m.Get("videos").at[ana] = tab
		}
	}
	m.Get("videos").mu.Unlock()
	take(ana, 2, "files/v/depois.mp4")
	has("files/v/depois.mp4", "outro clipe")
	if d, body, err := m.Downloaded(ctx, ana, "videos", 1); err != nil || d.Tab != 0 || time.Since(d.At) < 3*time.Second {
		t.Errorf("the first download, after a restart: %+v, %v", d, err)
	} else {
		body.Close()
	}
	if state := m.Get("videos").State(); len(state.Downloads) != 5 || state.Downloads[4].N != 1 || state.Downloads[4].State != "ready" || state.Downloads[4].Tab == 0 {
		t.Errorf("state: %+v", state.Downloads)
	}
}
