package browser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"nexus/internal/browser/host"
	"nexus/internal/db"
	"nexus/internal/db/dbtest"
	"nexus/internal/video"
)

// An application form, its file field hidden behind a button of its own.
const applyPage = `<!doctype html><html lang=pt><meta charset=utf-8><title>Vaga</title><body>
<h1>Candidatura</h1>
<div><input type=file id=cv accept=.pdf style=display:none><button type=button onclick="cv.click()">Anexar currículo</button></div>
<p id=out>nada</p>
<div><input type=file name=a><input type=file name=b></div><button type=button>Outros documentos</button>
<section><input type=file name=foto accept=image/* hidden onchange="show('foto', this)"><button type=button onclick="cvs.click()">Enviar no chat</button></section>
<input type=file id=cvs accept=.pdf,.docx hidden onchange="show('cvs', this)">
<button type=button onclick="const i = document.createElement('input'); i.type = 'file'; i.onchange = () => show('novo', i); i.click()">Anexo solto</button>
<script>
const show = (what, field) => out.textContent = what + ' ' + field.files[0].name + ' ' + field.files[0].type
cv.onchange = () => out.textContent = cv.files[0].name + ' ' + cv.files[0].size</script>
</body></html>`

// TestUpload puts a file in a page's file field through the button that
// chooses it. It needs a browsers' host.
func TestUpload(t *testing.T) {
	where := os.Getenv("NEXUS_TEST_BROWSER_URL")
	if where == "" {
		t.Skip("NEXUS_TEST_BROWSER_URL is not set")
	}
	pool := dbtest.New(t)
	q := db.New(pool)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := q.CreateBrowser(ctx, db.CreateBrowserParams{Slug: "vagas", Name: "Vagas", IdleMinutes: 15}); err != nil {
		t.Fatal(err)
	}
	m := New(pool, where, os.Getenv("NEXUS_TEST_BROWSER_TOKEN"))
	m.AllowLocal()
	m.Forget(ctx, "vagas", User)
	defer m.Forget(context.Background(), "vagas", User)
	text, err := m.Act(ctx, User, "vagas", Action{Kind: "open", URL: "data:text/html," + url.PathEscape(applyPage)})
	if err != nil {
		t.Fatal(err)
	}
	ref := func(label string) int {
		t.Helper()
		found := regexp.MustCompile(`\[(\d+)\][^\n]*` + regexp.QuoteMeta(label)).FindStringSubmatch(text)
		if found == nil {
			t.Fatalf("no %q in the page:\n%s", label, text)
		}
		var n int
		json.Unmarshal([]byte(found[1]), &n)
		return n
	}
	cv := []byte("%PDF-1.4 curriculo da ana")
	text, err = m.Act(ctx, User, "vagas", Action{Kind: "upload", Ref: ref("Anexar currículo"), File: "files/cv/ana.pdf", Content: bytes.NewReader(cv), Size: int64(len(cv))})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "ana.pdf 25") {
		t.Fatalf("the page didn't get the file:\n%s", text)
	}
	var mistake Mistake
	if _, err := m.Act(ctx, User, "vagas", Action{Kind: "upload", Ref: ref("Outros documentos"), File: "files/cv/ana.pdf", Content: bytes.NewReader(cv), Size: int64(len(cv))}); !errors.As(err, &mistake) {
		t.Fatalf("with two file fields around, %v", err)
	}
	if _, err := m.Act(ctx, User, "vagas", Action{Kind: "upload", Ref: ref("Anexar currículo"), File: "files/cv/vazio.pdf"}); !errors.As(err, &mistake) {
		t.Fatalf("with nothing to put, %v", err)
	}
	// Without a number, it goes in the one file field of the page, hidden
	// behind a drop zone that has no number; with more, it asks which.
	if _, err := m.Act(ctx, User, "vagas", Action{Kind: "upload", File: "files/cv/ana.pdf", Content: bytes.NewReader(cv), Size: int64(len(cv))}); !errors.As(err, &mistake) || !strings.Contains(err.Error(), `4: takes image/*, named foto`) {
		t.Fatalf("with five file fields on the page, %v", err)
	}
	for _, c := range []struct {
		what       string
		ref, field int
		want       string
	}{
		// What the button opens is what counts, not what lies closest to it.
		{"a button beside another field", ref("Enviar no chat"), 0, "cvs ana.pdf application/pdf"},
		{"a field made by the click", ref("Anexo solto"), 0, "novo ana.pdf application/pdf"},
		{"a field by its place", 0, 4, "foto ana.pdf application/pdf"},
	} {
		text, err := m.Act(ctx, User, "vagas", Action{Kind: "upload", Ref: c.ref, Field: c.field, File: "files/cv/ana.pdf", Content: bytes.NewReader(cv), Size: int64(len(cv))})
		if err != nil || !strings.Contains(text, c.want) || !strings.Contains(text, "went in the file field that takes ") {
			t.Fatalf("%s: %v\n%s", c.what, err, text)
		}
	}
	if _, err := m.Act(ctx, User, "vagas", Action{Kind: "open", URL: "data:text/html," + url.PathEscape(dropPage)}); err != nil {
		t.Fatal(err)
	}
	text, err = m.Act(ctx, User, "vagas", Action{Kind: "upload", File: "files/cv/ana.pdf", Content: bytes.NewReader(cv), Size: int64(len(cv))})
	if err != nil || !strings.Contains(text, "got ana.pdf") {
		t.Fatalf("the drop zone didn't get the file: %v\n%s", err, text)
	}
	// A long video goes whole, and one over the limit doesn't go at all.
	const long = 230 << 20
	text, err = m.Act(ctx, User, "vagas", Action{Kind: "upload", File: "files/video.mp4", Content: io.LimitReader(zeros{}, long), Size: long})
	if err != nil || !strings.Contains(text, fmt.Sprintf("got video.mp4 %d", long)) {
		t.Fatalf("the page didn't get the long video: %v\n%s", err, text)
	}
	if _, err := m.Act(ctx, User, "vagas", Action{Kind: "upload", File: "files/video.mp4", Content: zeros{}, Size: host.MaxUpload + 1}); !errors.As(err, &mistake) {
		t.Fatalf("with a file over the limit, %v", err)
	}
}

// zeros has zeros without end.
type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

// A drop zone: a box of text, its file field hidden inside a shadow root.
const dropPage = `<!doctype html><html lang=en><meta charset=utf-8><title>Apply</title><body>
<div id=zone>Drag and drop your PDF resume here or click to browse for a file.</div>
<p id=out>nothing</p>
<script>
const root = zone.attachShadow({mode: 'open'})
root.innerHTML = '<slot></slot><input type=file accept=.pdf hidden>'
root.querySelector('input').addEventListener('change', (e) => out.textContent = 'got ' + e.target.files[0].name + ' ' + e.target.files[0].size)
</script>
</body></html>`

// TestWebGL looks for what a photo editor draws with, on a host with no
// graphics card. It needs a browsers' host.
func TestWebGL(t *testing.T) {
	where := os.Getenv("NEXUS_TEST_BROWSER_URL")
	if where == "" {
		t.Skip("NEXUS_TEST_BROWSER_URL is not set")
	}
	pool := dbtest.New(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := db.New(pool).CreateBrowser(ctx, db.CreateBrowserParams{Slug: "fotos", Name: "Fotos", IdleMinutes: 15}); err != nil {
		t.Fatal(err)
	}
	m := New(pool, where, os.Getenv("NEXUS_TEST_BROWSER_TOKEN"))
	m.AllowLocal()
	m.Forget(ctx, "fotos", User)
	defer m.Forget(context.Background(), "fotos", User)
	page := `<!doctype html><p id=out></p><script>
for (const kind of ['webgl', 'webgl2']) {
	const gl = document.createElement('canvas').getContext(kind), dot = new Uint8Array(4)
	if (gl) { gl.clearColor(0, 1, 0, 1); gl.clear(gl.COLOR_BUFFER_BIT); gl.readPixels(0, 0, 1, 1, gl.RGBA, gl.UNSIGNED_BYTE, dot) }
	out.textContent += kind + ' drew ' + dot + '; '
}</script>`
	text, err := m.Act(ctx, User, "fotos", Action{Kind: "open", URL: "data:text/html," + url.PathEscape(page)})
	if err != nil || !strings.Contains(text, "webgl drew 0,255,0,255; webgl2 drew 0,255,0,255;") {
		t.Fatalf("no WebGL: %v\n%s", err, text)
	}
}

// TestDrawingDies ends the process that draws the pages, again and again, as a
// page that draws too much does: the browser goes on, with its tabs. It needs
// the name of the container of the browsers' host, besides its address.
func TestDrawingDies(t *testing.T) {
	where, box := os.Getenv("NEXUS_TEST_BROWSER_URL"), os.Getenv("NEXUS_TEST_BROWSER_CONTAINER")
	if where == "" || box == "" {
		t.Skip("NEXUS_TEST_BROWSER_URL or NEXUS_TEST_BROWSER_CONTAINER is not set")
	}
	pool := dbtest.New(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := db.New(pool).CreateBrowser(ctx, db.CreateBrowserParams{Slug: "teimoso", Name: "Teimoso", IdleMinutes: 15}); err != nil {
		t.Fatal(err)
	}
	m := New(pool, where, os.Getenv("NEXUS_TEST_BROWSER_TOKEN"))
	m.AllowLocal()
	m.Forget(ctx, "teimoso", User)
	defer m.Forget(context.Background(), "teimoso", User)
	page := `<!doctype html><p>continuo aqui</p><canvas id=c></canvas><script>c.getContext('webgl')</script>`
	if _, err := m.Act(ctx, User, "teimoso", Action{Kind: "open", URL: "data:text/html," + url.PathEscape(page)}); err != nil {
		t.Fatal(err)
	}
	const end = `for p in /proc/[0-9]*; do [ $p = /proc/$$ ] || { tr '\0' ' ' < $p/cmdline | grep -- --type=gpu-process | grep -q teimoso && kill -9 ${p#/proc/} && echo ended; }; done 2>/dev/null; true`
	for i := range 8 {
		out, err := exec.CommandContext(ctx, "docker", "exec", box, "sh", "-c", end).CombinedOutput()
		if err != nil || !strings.Contains(string(out), "ended") {
			t.Fatalf("time %d: nothing was ended: %v %s", i+1, err, out)
		}
		time.Sleep(1500 * time.Millisecond)
	}
	if text, err := m.Act(ctx, User, "teimoso", Action{Kind: "read"}); err != nil || !strings.Contains(text, "continuo aqui") {
		t.Fatalf("the browser didn't go on: %v\n%s", err, text)
	}
}

// TestVideo watches a page that moves, as video. It needs a browsers' host
// and nexus-film.
func TestVideo(t *testing.T) {
	where := os.Getenv("NEXUS_TEST_BROWSER_URL")
	if where == "" || !video.Installed() {
		t.Skip("NEXUS_TEST_BROWSER_URL is not set, or nexus-film isn't installed")
	}
	pool := dbtest.New(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := db.New(pool).CreateBrowser(ctx, db.CreateBrowserParams{Slug: "cinema", Name: "Cinema", IdleMinutes: 15}); err != nil {
		t.Fatal(err)
	}
	m := New(pool, where, os.Getenv("NEXUS_TEST_BROWSER_TOKEN"))
	m.AllowLocal()
	m.Forget(ctx, "cinema", User)
	defer m.Forget(context.Background(), "cinema", User)
	still := "data:text/html," + url.PathEscape(`<!doctype html><title>parada</title><h1>Parada</h1>`)
	moves := "data:text/html," + url.PathEscape(`<!doctype html><title>anda</title><div id=d style="width:200px;height:200px;background:teal;position:absolute"></div>
<script>let n=0;const f=()=>{d.style.left=(n++%900)+'px';requestAnimationFrame(f)};f()</script>`)
	if _, err := m.Act(ctx, User, "cinema", Action{Kind: "open", URL: moves}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Act(ctx, "agent:ana", "cinema", Action{Kind: "open", URL: still, NewTab: true}); err != nil {
		t.Fatal(err)
	}
	b := m.Get("cinema")
	// take is what a viewer gets for a while: how many frames, of what kinds.
	take := func(v *Viewer, d time.Duration) (whole, changes, pictures, size int) {
		for end := time.After(d); ; {
			select {
			case <-v.Wake:
				frames, _, _ := v.Next()
				for _, f := range frames {
					size += len(f)
					switch f[0] {
					case 1:
						whole++
					case 0:
						changes++
					default:
						pictures++
					}
				}
			case <-end:
				return
			}
		}
	}
	films := func() int { b.mu.Lock(); defer b.mu.Unlock(); return len(b.films) }
	v := b.Watch(ctx, User, 1, true)
	whole, changes, pictures, size := take(v, 2*time.Second)
	if whole == 0 || changes < 40 || pictures != 0 {
		t.Fatalf("a page that moves: %d whole frames, %d changes, %d pictures", whole, changes, pictures)
	}
	// Another watches it in pictures, at the same time.
	old := b.Watch(ctx, User, 1, false)
	if w, c, p, s := take(old, 2*time.Second); w+c != 0 || p < 40 || s < 3*size {
		t.Fatalf("in pictures: %d frames, %d pictures of %d bytes, and the video had %d", w+c, p, s, size)
	} else {
		t.Logf("in 2 s: %d frames of video in %d KB, %d pictures in %d KB", whole+changes, size/1000, p, s/1000)
	}
	b.Unwatch(old)
	// They go to a tab that is still: it comes whole, once, and then finer.
	b.Input(ctx, v, Input{T: "tab", N: 2})
	v.Next()
	b.Input(ctx, v, Input{T: "tab", N: 1})
	b.Input(ctx, v, Input{T: "tab", N: 2})
	if w, c, p, _ := take(v, 2*time.Second); w == 0 || w+c > 12 || p != 0 {
		t.Fatalf("a page that is still: %d whole frames, %d changes, %d pictures", w, c, p)
	}
	if n := films(); n != 1 {
		t.Fatalf("%d videos are made for one who watches", n)
	}
	// What makes the video dies: pictures come in its place.
	b.Input(ctx, v, Input{T: "tab", N: 1})
	time.Sleep(200 * time.Millisecond)
	exec.Command("pkill", "-x", "nexus-film", "-P", strconv.Itoa(os.Getpid())).Run()
	time.Sleep(200 * time.Millisecond)
	v.Next()
	if w, c, p, _ := take(v, time.Second); w+c != 0 || p < 20 {
		t.Fatalf("with no video: %d frames, %d pictures", w+c, p)
	}
	b.Unwatch(v)
	if n := films(); n != 0 {
		t.Fatalf("%d videos are made for nobody", n)
	}
}
