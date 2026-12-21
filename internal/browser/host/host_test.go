package host

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"nexus/internal/browser/cdp"
)

const token = "a-token-for-the-tests"

// TestMain lets the test program stand in for Chrome: it answers every call
// with its method, and says it attached when asked to attach.
func TestMain(m *testing.M) {
	if os.Getenv("NEXUS_FAKE_CHROME") == "" {
		os.Exit(m.Run())
	}
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println("Google Chrome 159.0.1.2")
		return
	}
	for _, a := range os.Args[1:] {
		if a == "--dump-dom" {
			os.Exit(1) // no sandbox here
		}
	}
	pipes := cdp.NewPipes(os.NewFile(3, "in"), os.NewFile(4, "out"), nil)
	for {
		raw, err := pipes.Read(context.Background())
		if err != nil {
			return
		}
		var m struct {
			ID     int64  `json:"id"`
			Method string `json:"method"`
			Params struct {
				TargetID  string `json:"targetId"`
				SessionID string `json:"sessionId"`
			} `json:"params"`
		}
		json.Unmarshal(raw, &m)
		switch m.Method {
		case "Target.attachToTarget":
			pipes.Write(context.Background(), []byte(`{"method":"Target.attachedToTarget","params":{"sessionId":"S-`+m.Params.TargetID+`"}}`))
		case "Target.detachFromTarget":
			pipes.Write(context.Background(), []byte(`{"method":"Target.detachedFromTarget","params":{"sessionId":"`+m.Params.SessionID+`"}}`))
		}
		pipes.Write(context.Background(), fmt.Appendf(nil, `{"id":%d,"result":{"did":%q}}`, m.ID, m.Method))
	}
}

// serve starts a host with the given Chrome and returns where it listens.
func serve(t *testing.T, chrome string) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, Config{Addr: addr, Token: token, Data: t.TempDir(), Chrome: chrome}) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("the host ended with %v", err)
		}
	})
	for range 600 {
		if c, err := net.Dial("tcp", addr); err == nil {
			c.Close()
			return "http://" + addr
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the host didn't start")
	return ""
}

func call(t *testing.T, method, url string, into any) int {
	t.Helper()
	req, _ := http.NewRequest(method, url, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if into != nil {
		if err := json.NewDecoder(resp.Body).Decode(into); err != nil {
			t.Fatalf("%s %s: %v", method, url, err)
		}
	}
	return resp.StatusCode
}

func dial(t *testing.T, base, slug string, on func(cdp.Event)) *cdp.Conn {
	t.Helper()
	ws, _, err := websocket.Dial(context.Background(), strings.Replace(base, "http", "ws", 1)+"/v1/browsers/"+slug+"/cdp",
		&websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + token}}})
	if err != nil {
		t.Fatal(err)
	}
	return cdp.New(cdp.NewSocket(ws), 1, on)
}

func TestRelay(t *testing.T) {
	t.Setenv("NEXUS_FAKE_CHROME", "1")
	base := serve(t, os.Args[0])
	ctx := context.Background()

	// Without the token, nothing.
	if resp, err := http.Get(base + "/v1/health"); err != nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("health without a token: %v %v", resp, err)
	}
	var health Health
	if call(t, "GET", base+"/v1/health", &health); health.Chrome != "159.0.1.2" || health.Sandbox {
		t.Fatalf("health: %+v", health)
	}
	for _, bad := range []string{"..", "A", "a.b", "-a"} {
		if status := call(t, "POST", base+"/v1/browsers/"+bad+"/start", nil); status != http.StatusBadRequest && status != http.StatusNotFound {
			t.Errorf("start %q: %d", bad, status)
		}
	}
	if status := call(t, "POST", base+"/v1/browsers/compras/start", nil); status != http.StatusOK {
		t.Fatalf("start: %d", status)
	}
	var list []Browser
	if call(t, "GET", base+"/v1/browsers", &list); len(list) != 1 || list[0].Slug != "compras" || !list[0].Running {
		t.Fatalf("list: %+v", list)
	}

	events := make(chan cdp.Event, 10)
	conn := dial(t, base, "compras", func(e cdp.Event) { events <- e })
	var did struct{ Did string }
	if err := conn.Call(ctx, "", "Target.attachToTarget", map[string]string{"targetId": "T1"}, &did); err != nil || did.Did != "Target.attachToTarget" {
		t.Fatalf("call: %+v %v", did, err)
	}
	if e := <-events; e.Method != "Target.attachedToTarget" {
		t.Fatalf("event: %+v", e)
	}

	// A second conversation ends the first, and the host detaches from the
	// first one's tabs without the second hearing the answer.
	second := dial(t, base, "compras", func(e cdp.Event) { events <- e })
	select {
	case <-conn.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the first conversation went on")
	}
	if e := <-events; e.Method != "Target.detachedFromTarget" {
		t.Fatalf("event: %+v", e)
	}
	if err := second.Call(ctx, "", "Browser.getVersion", nil, &did); err != nil || did.Did != "Browser.getVersion" {
		t.Fatalf("call: %+v %v", did, err)
	}

	if status := call(t, "POST", base+"/v1/browsers/compras/copy?to=loja", nil); status != http.StatusConflict {
		t.Fatalf("copy while running: %d", status)
	}
	// A file for a page: kept where Chrome reads it, under a name that
	// can't leave its folder.
	put := func(name, body string) (int, string) {
		req, _ := http.NewRequest("PUT", base+"/v1/browsers/compras/upload?name="+url.QueryEscape(name), strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out struct{ Path string }
		json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out.Path
	}
	status, path := put("currículo.pdf", "%PDF-1.4 ana")
	if got, err := os.ReadFile(path); status != http.StatusOK || err != nil || string(got) != "%PDF-1.4 ana" || filepath.Base(path) != "currículo.pdf" {
		t.Fatalf("upload: %d %q %q %v", status, path, got, err)
	}
	for _, bad := range []string{"", "../x", "a/b", ".."} {
		if status, _ := put(bad, "x"); status != http.StatusBadRequest {
			t.Errorf("upload as %q: %d", bad, status)
		}
	}
	if status := call(t, "POST", base+"/v1/browsers/compras/stop", nil); status != http.StatusOK {
		t.Fatalf("stop: %d", status)
	}
	select {
	case <-second.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the conversation outlived Chrome")
	}
	if call(t, "GET", base+"/v1/browsers", &list); len(list) != 1 || list[0].Running {
		t.Fatalf("list after the stop: %+v", list)
	}
	// Stopped, what it saved makes another browser; not over one that has
	// something saved, nor to a slug that isn't one.
	if status := call(t, "POST", base+"/v1/browsers/compras/copy?to=loja", nil); status != http.StatusOK {
		t.Fatalf("copy: %d", status)
	}
	for _, bad := range []string{"..", "A", "compras"} {
		if status := call(t, "POST", base+"/v1/browsers/compras/copy?to="+bad, nil); status != http.StatusBadRequest {
			t.Errorf("copy to %q: %d", bad, status)
		}
	}
	if status := call(t, "POST", base+"/v1/browsers/compras/copy?to=loja", nil); status != http.StatusConflict {
		t.Fatalf("copy over a saved one: %d", status)
	}
	if call(t, "GET", base+"/v1/browsers", &list); len(list) != 2 || list[0].Slug != "compras" || list[1].Slug != "loja" {
		t.Fatalf("list after the copy: %+v", list)
	}
	if status := call(t, "POST", base+"/v1/browsers/nada/copy?to=outra", nil); status != http.StatusOK {
		t.Fatalf("copy of nothing saved: %d", status)
	}
	call(t, "DELETE", base+"/v1/browsers/loja", nil)
	if status := call(t, "DELETE", base+"/v1/browsers/compras", nil); status != http.StatusOK {
		t.Fatalf("delete: %d", status)
	}
	if call(t, "GET", base+"/v1/browsers", &list); len(list) != 0 {
		t.Fatalf("list after the delete: %+v", list)
	}
}

// TestChrome runs a real Chrome, where there is one.
func TestChrome(t *testing.T) {
	chrome := os.Getenv("NEXUS_CHROME")
	if chrome == "" {
		t.Skip("NEXUS_CHROME is not set")
	}
	if _, err := exec.LookPath(chrome); err != nil {
		t.Skip(err)
	}
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("<title>local</title>secret")) }))
	defer local.Close()
	base := serve(t, chrome)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var health Health
	call(t, "GET", base+"/v1/health", &health)
	t.Logf("health: %+v", health)

	open := func(conn *cdp.Conn, url string) (session string) {
		var target struct{ TargetID string }
		if err := conn.Call(ctx, "", "Target.createTarget", map[string]string{"url": url}, &target); err != nil {
			t.Fatal(err)
		}
		var attached struct{ SessionID string }
		if err := conn.Call(ctx, "", "Target.attachToTarget", map[string]any{"targetId": target.TargetID, "flatten": true}, &attached); err != nil {
			t.Fatal(err)
		}
		return attached.SessionID
	}
	eval := func(conn *cdp.Conn, session, js string) string {
		var out struct{ Result struct{ Value any } }
		for range 50 {
			if err := conn.Call(ctx, session, "Runtime.evaluate", map[string]any{"expression": js, "returnByValue": true}, &out); err != nil {
				t.Fatal(err)
			}
			if s := fmt.Sprint(out.Result.Value); s != "" && s != "<nil>" {
				return s
			}
			time.Sleep(100 * time.Millisecond)
		}
		return ""
	}

	call(t, "POST", base+"/v1/browsers/teste/start", nil)
	conn := dial(t, base, "teste", nil)
	page := open(conn, "data:text/html,<title>oi</title><p>ol%C3%A1</p>")
	if title := eval(conn, page, "document.title"); title != "oi" {
		t.Errorf("title: %q", title)
	}
	if ua := eval(conn, page, "navigator.userAgent"); strings.Contains(ua, "Headless") || !strings.Contains(ua, "Chrome/") {
		t.Errorf("user agent: %q", ua)
	}
	if lang := eval(conn, page, "navigator.language"); lang != "pt-BR" {
		t.Errorf("language: %q", lang)
	}
	// The local network is out of reach: the page that comes is Chrome's error.
	away := open(conn, local.URL)
	time.Sleep(2 * time.Second)
	if text := eval(conn, away, "document.title + ' ' + document.body.innerText"); strings.Contains(text, "secret") {
		t.Errorf("a page of the local network opened: %q", text)
	} else {
		t.Logf("the local network: %q", text)
	}
	// A cookie with no date is still there after the browser closes.
	if err := conn.Call(ctx, "", "Storage.setCookies", map[string]any{"cookies": []map[string]any{
		{"name": "sessao", "value": "abc", "domain": "example.com", "path": "/", "secure": true}}}, nil); err != nil {
		t.Fatal(err)
	}
	var list []Browser
	call(t, "GET", base+"/v1/browsers", &list)
	t.Logf("running: %+v", list)
	if len(list) != 1 || list[0].Memory < 50<<20 {
		t.Errorf("list: %+v", list)
	}
	call(t, "POST", base+"/v1/browsers/teste/stop", nil)
	<-conn.Done()
	call(t, "POST", base+"/v1/browsers/teste/start", nil)
	conn = dial(t, base, "teste", nil)
	var cookies struct{ Cookies []struct{ Name string } }
	if err := conn.Call(ctx, "", "Storage.getCookies", nil, &cookies); err != nil {
		t.Fatal(err)
	}
	if len(cookies.Cookies) != 1 || cookies.Cookies[0].Name != "sessao" {
		t.Errorf("cookies after a restart (the image's policy keeps the ones with no date, and opens no page of Google's): %+v", cookies.Cookies)
	}
	var targets struct{ TargetInfos []struct{ Type, URL string } }
	if err := conn.Call(ctx, "", "Target.getTargets", nil, &targets); err != nil {
		t.Fatal(err)
	}
	t.Logf("tabs after a restart: %+v", targets.TargetInfos)
}

func TestAllowNotifications(t *testing.T) {
	profile := t.TempDir()
	// A new profile: the file is made with only the setting.
	if err := allowNotifications(profile, false); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(profile, "Default", "Preferences")
	if raw, _ := os.ReadFile(file); string(raw) != `{"profile":{"default_content_setting_values":{"notifications":2}}}` {
		t.Errorf("new profile: %s", raw)
	}
	// One Chrome wrote: the rest stays as it was, its numbers too.
	os.WriteFile(file, []byte(`{"browser":{"window_placement":{"left":12}},"profile":{"exit_type":"Normal","last_engagement_time":"13379999999999999","default_content_setting_values":{"geolocation":2,"notifications":2}},"big":9007199254740993}`), 0o600)
	if err := allowNotifications(profile, true); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(file)
	for _, want := range []string{`"notifications":1`, `"geolocation":2`, `"exit_type":"Normal"`, `"left":12`, `"big":9007199254740993`, `"13379999999999999"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("no %s in %s", want, raw)
		}
	}
}

func TestIdleFiles(t *testing.T) {
	if n := idleFiles("anon 5\ninactive_anon 6\ninactive_file 1234\nactive_file 7\n"); n != 1234 {
		t.Errorf("inactive_file: %d", n)
	}
	if n := idleFiles(""); n != 0 {
		t.Errorf("without a memory.stat: %d", n)
	}
}
