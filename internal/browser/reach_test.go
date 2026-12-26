package browser

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"nexus/internal/db"
	"nexus/internal/db/dbtest"
)

// A page with a button, a field, and frames whose clicks it isn't told of:
// one of another origin, and one inside a closed shadow root.
const reachPage = `<!doctype html><title>0</title><body style="margin:0">
<button onclick="document.title = +document.title + 1">Contar</button><input aria-label=Nome>
<p id=identity></p><div id=closed style="position:absolute;top:300px"></div>
<iframe style="position:absolute;top:100px;left:0;width:200px;height:100px;border:0" src="data:text/html,<body>outra"></iframe>
<script>
identity.textContent = 'identity: ' + ('IdentityCredential' in window);
closed.attachShadow({mode: 'closed'}).innerHTML = '<iframe style="width:200px;height:100px;border:0" src="data:text/html,<body>fechada"></iframe>';
</script>`

// TestReach tells whoever acts when the page didn't get it, and only then.
// It needs a browsers' host.
func TestReach(t *testing.T) {
	where := os.Getenv("NEXUS_TEST_BROWSER_URL")
	if where == "" {
		t.Skip("NEXUS_TEST_BROWSER_URL is not set")
	}
	pool := dbtest.New(t)
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Second)
	defer cancel()
	if err := db.New(pool).CreateBrowser(ctx, db.CreateBrowserParams{Slug: "alcance", Name: "Alcance", IdleMinutes: 15}); err != nil {
		t.Fatal(err)
	}
	m := New(pool, where, os.Getenv("NEXUS_TEST_BROWSER_TOKEN"))
	m.AllowLocal()
	m.Forget(ctx, "alcance", User)
	defer m.Forget(context.Background(), "alcance", User)
	// Each act is in a tab of its own, which nobody has used yet.
	fresh := func() (*Browser, *Tab, string) {
		t.Helper()
		text, err := m.Act(ctx, User, "alcance", Action{Kind: "open", URL: "data:text/html," + url.PathEscape(reachPage), NewTab: true})
		if err != nil {
			t.Fatal(err)
		}
		b := m.Get("alcance")
		b.mu.Lock()
		defer b.mu.Unlock()
		return b, b.at[User], text
	}
	for name, a := range map[string]Action{
		"click":                      {Kind: "click", Ref: 1},
		"type":                       {Kind: "type", Ref: 2, Text: "Ana"},
		"key":                        {Kind: "key", Key: "Tab"},
		"escape":                     {Kind: "key", Key: "Escape"},
		"mouse on the page":          {Kind: "mouse", Strokes: [][]float64{{600, 500}}},
		"mouse in a frame":           {Kind: "mouse", Strokes: [][]float64{{100, 150}}},
		"mouse in a closed frame":    {Kind: "mouse", Strokes: [][]float64{{100, 350}}},
		"right button in a frame":    {Kind: "mouse", Strokes: [][]float64{{100, 150}}, Button: "right"},
		"right button in the closed": {Kind: "mouse", Strokes: [][]float64{{100, 350}}, Button: "right"},
	} {
		b, tab, text := fresh()
		if !strings.Contains(text, "identity: false") {
			t.Fatalf("Chrome's own window to sign in is on:\n%s", text)
		}
		if _, err := m.Act(ctx, User, "alcance", a); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		m.Act(ctx, User, "alcance", Action{Kind: "close", Tab: tab.n})
		if name == "escape" || strings.Contains(name, " in ") { // of the first nothing is told, and the others are one with the mouse on the page
			continue
		}
		b, tab, _ = fresh()
		if err := b.call(ctx, tab.session, "Input.setIgnoreInputEvents", map[string]bool{"ignore": true}, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := m.Act(ctx, User, "alcance", a); !errors.Is(err, lost) {
			t.Errorf("%s, ignored: %v", name, err)
		}
		if name == "click" {
			v := b.Watch(ctx, User, tab.n, false)
			in := Input{T: "mouse", Type: "mousePressed", X: 600, Y: 500, Button: "left", Buttons: 1, Clicks: 1}
			if err := b.Input(ctx, v, in); !errors.Is(err, lost) {
				t.Errorf("a person's click, ignored: %v", err)
			}
			b.Unwatch(v)
		}
		m.Act(ctx, User, "alcance", Action{Kind: "close", Tab: tab.n})
	}
}

// TestOwnWindows does what makes Chrome open a window of its own over the
// page, and clicks: the page must get it. It needs a browsers' host that
// reaches the internet: most of them need a secure origin.
func TestOwnWindows(t *testing.T) {
	where := os.Getenv("NEXUS_TEST_BROWSER_URL")
	if where == "" {
		t.Skip("NEXUS_TEST_BROWSER_URL is not set")
	}
	pool := dbtest.New(t)
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Second)
	defer cancel()
	m := New(pool, where, os.Getenv("NEXUS_TEST_BROWSER_TOKEN"))
	var all sync.WaitGroup
	for slug, js := range map[string]string{
		"app":            `location.href = 'umappqualquer://x'`,
		"app-link":       `(() => { const a = document.createElement('a'); a.href = 'umappqualquer://x'; document.body.append(a); a.click() })()`,
		"app-frame":      `(() => { const f = document.createElement('iframe'); f.src = 'tiktok://x'; document.body.append(f) })()`,
		"screen":         `navigator.mediaDevices.getDisplayMedia()`,
		"payment":        `new PaymentRequest([{supportedMethods: 'https://google.com/pay', data: {}}], {total: {label: 'a', amount: {currency: 'BRL', value: '1'}}}).show()`,
		"wallet":         `navigator.credentials.get({mediation: 'required', digital: {requests: [{protocol: 'openid4vp-v1-unsigned', data: {response_type: 'vp_token', nonce: 'n', dcql_query: {credentials: [{id: 'c', format: 'mso_mdoc', meta: {doctype_value: 'org.iso.18013.5.1.mDL'}}]}}}]}})`,
		"wallet-keeping": `navigator.credentials.create({digital: {requests: [{protocol: 'openid4vci-v1', data: {credential_issuer: 'https://example.com', credential_configuration_ids: ['a']}}]}})`,
	} {
		if err := db.New(pool).CreateBrowser(ctx, db.CreateBrowserParams{Slug: slug, Name: slug, IdleMinutes: 15}); err != nil {
			t.Fatal(err)
		}
		all.Go(func() {
			m.Forget(ctx, slug, User)
			defer m.Forget(context.Background(), slug, User)
			if _, err := m.Act(ctx, User, slug, Action{Kind: "open", URL: "https://example.com/"}); err != nil {
				t.Errorf("%s: %v", slug, err)
				return
			}
			b := m.Get(slug)
			do := func(expression string) any {
				var out struct {
					Result struct {
						Value any `json:"value"`
					} `json:"result"`
				}
				b.call(ctx, b.tab(0).session, "Runtime.evaluate", map[string]any{"expression": expression, "returnByValue": true, "userGesture": true}, &out)
				return out.Result.Value
			}
			do(`window.got = 0; addEventListener('mousedown', () => got++, true); (async () => (` + js + `))().catch(() => {}); 1`)
			time.Sleep(2 * time.Second)
			// Not by its own check, which takes the page as used just before.
			if _, err := m.Act(ctx, User, slug, Action{Kind: "mouse", Strokes: [][]float64{{600, 700}}}); err != nil {
				t.Errorf("%s: %v", slug, err)
			}
			if got := do(`got`); got != 1.0 {
				t.Errorf("%s: the page got %v clicks of 1: a window of Chrome's own is over it", slug, got)
			}
		})
	}
	all.Wait()
}

// TestTapped tells whether a person's click left the page waiting for text,
// which is when a phone opens its keyboard. It needs a browsers' host.
func TestTapped(t *testing.T) {
	where := os.Getenv("NEXUS_TEST_BROWSER_URL")
	if where == "" {
		t.Skip("NEXUS_TEST_BROWSER_URL is not set")
	}
	pool := dbtest.New(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := db.New(pool).CreateBrowser(ctx, db.CreateBrowserParams{Slug: "toque", Name: "Toque", IdleMinutes: 15}); err != nil {
		t.Fatal(err)
	}
	m := New(pool, where, os.Getenv("NEXUS_TEST_BROWSER_TOKEN"))
	m.AllowLocal()
	m.Forget(ctx, "toque", User)
	defer m.Forget(context.Background(), "toque", User)
	at := func(y int, html string) string {
		return strings.Replace(html, " ", ` style="position:absolute;left:0;width:200px;height:30px;border:0;top:`+strconv.Itoa(y)+`px" `, 1)
	}
	kinds := []struct {
		html   string
		writes bool
	}{
		{`<input type=text>`, true}, {`<div >nada</div>`, false}, {`<input type=password>`, true}, {`<button type=button>Ok</button>`, false},
		{`<textarea rows=1></textarea>`, true}, {`<input type=checkbox>`, false}, {`<div contenteditable>oi</div>`, true},
		{`<input readonly>`, false}, {`<iframe id=frame></iframe>`, true},
		{`<select ><option>a</select>`, false}, {`<div id=shadow></div>`, true},
	}
	body := ""
	for i, k := range kinds {
		body += at(i*40, k.html)
	}
	body += `<script>for (const inner of [shadow.attachShadow({mode: 'open'}), frame.contentDocument.body]) inner.innerHTML = '<input style="position:absolute;top:0;left:0;width:200px;height:30px">'</script>`
	if _, err := m.Act(ctx, User, "toque", Action{Kind: "open", URL: "data:text/html," + url.PathEscape(`<!doctype html><title>Toque</title><body style="margin:0">`+body)}); err != nil {
		t.Fatal(err)
	}
	b := m.Get("toque")
	v := b.Watch(ctx, User, 0, false)
	defer b.Unwatch(v)
	for i, k := range kinds {
		for _, in := range []Input{{T: "mouse", Type: "mouseMoved"}, {T: "mouse", Type: "mousePressed", Button: "left", Buttons: 1, Clicks: 1}, {T: "mouse", Type: "mouseReleased", Button: "left", Clicks: 1}} {
			in.X, in.Y = 100, float64(i*40+15)
			if err := b.Input(ctx, v, in); err != nil {
				t.Fatal(k.html, err)
			}
		}
		if s := b.State().Tabs[0]; s.Taps != i+1 || s.Field != k.writes {
			t.Errorf("%s: after %d clicks, %d told, and it waits for text: %v", k.html, i+1, s.Taps, s.Field)
		}
	}
}
