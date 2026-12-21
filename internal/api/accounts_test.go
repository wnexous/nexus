package api

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"nexus/internal/account"
	"nexus/internal/db"
)

// toServer sends every request to one test server, whatever its address,
// keeping the host it was for in X-Host.
type toServer struct{ url *url.URL }

func (s toServer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("X-Host", r.URL.Host)
	r.URL.Scheme, r.URL.Host = s.url.Scheme, s.url.Host
	return http.DefaultTransport.RoundTrip(r)
}

func TestAccounts(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	body := base64.URLEncoding.EncodeToString([]byte("Seu código é 123456"))
	google := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		mu.Lock()
		calls = append(calls, r.Method+" "+r.Header.Get("X-Host")+r.URL.Path+" "+r.Header.Get("Authorization"))
		mu.Unlock()
		switch r.Header.Get("X-Host") + r.URL.Path {
		case "oauth2.googleapis.com/token":
			switch {
			case r.Form.Get("client_secret") != "the-secret":
				w.WriteHeader(401)
				w.Write([]byte(`{"error": "invalid_client", "error_description": "The provided client secret is invalid."}`))
			case r.Form.Get("code") == "good":
				w.Write([]byte(`{"access_token": "at1", "refresh_token": "rt1", "expires_in": 3599,
					"scope": "openid https://www.googleapis.com/auth/userinfo.email https://www.googleapis.com/auth/gmail.readonly"}`))
			case r.Form.Get("grant_type") == "refresh_token" && r.Form.Get("refresh_token") == "rt1":
				w.Write([]byte(`{"access_token": "at2", "expires_in": 3599}`))
			default:
				w.WriteHeader(400)
				w.Write([]byte(`{"error": "invalid_grant", "error_description": "Malformed auth code."}`))
			}
		case "openidconnect.googleapis.com/v1/userinfo":
			w.Write([]byte(`{"email": "Ana@Example.com", "name": "Ana"}`))
		case "gmail.googleapis.com/gmail/v1/users/me/profile":
			w.Write([]byte(`{"historyId": "100"}`))
		case "gmail.googleapis.com/gmail/v1/users/me/history":
			w.Write([]byte(`{"history": [{"messagesAdded": [{"message": {"id": "m1", "labelIds": ["INBOX", "UNREAD"]}},
				{"message": {"id": "m2", "labelIds": ["SENT"]}}]}], "historyId": "105"}`))
		case "gmail.googleapis.com/gmail/v1/users/me/messages/m1":
			w.Write([]byte(`{"id": "m1", "threadId": "t1", "payload": {"mimeType": "multipart/alternative",
				"headers": [{"name": "From", "value": "Banco <no-reply@banco.example>"}, {"name": "Subject", "value": "Código"},
				{"name": "To", "value": "ana@example.com"}, {"name": "Date", "value": "Mon, 21 Dec 2026 10:00:00 -0300"}],
				"parts": [{"mimeType": "text/html", "body": {"data": "PGI-eDwvYj4"}}, {"mimeType": "text/plain", "body": {"data": "` + body + `"}}]}}`))
		case "gmail.googleapis.com/gmail/v1/users/me/messages":
			w.Header().Set("Content-Type", "application/json; charset=UTF-8")
			w.Write([]byte(`{"messages": [{"id": "m1"}]}`))
		case "www.googleapis.com/drive/v3/files/f1":
			w.Header().Set("Content-Type", "application/pdf")
			w.Write([]byte("%PDF-1.4 x"))
		default:
			w.WriteHeader(404)
			w.Write([]byte(`{"error": {"code": 404}}`))
		}
	}))
	defer google.Close()
	to, _ := url.Parse(google.URL)
	keeper := &account.Keeper{Client: account.Client{HTTP: &http.Client{Transport: toServer{to}}}}
	c, pool := setup(t, PublicURL("https://nexus.example.com"), keeper)
	c.login()

	c.do("POST", "/api/integrations", object{"slug": "google", "kind": "google", "name": "Google", "app_id": "id1", "api_key": "wrong"}, 400, nil)
	var app struct{ URL, Callback string }
	answer := c.do("POST", "/api/integrations", object{"slug": "google", "kind": "google", "name": "Google", "app_id": "id1", "api_key": "the-secret"}, 200, &app)
	if app.URL != "https://accounts.google.com" || app.Callback != "https://nexus.example.com/api/accounts/callback" || strings.Contains(answer, "the-secret") {
		t.Errorf("the app: %s", answer)
	}

	c.do("POST", "/api/accounts/connect", object{"services": []string{"mail", "fax"}}, 400, nil)
	var started struct{ URL string }
	c.do("POST", "/api/accounts/connect", object{"services": []string{"mail", "files"}, "back": "http://nexus.lan/integrations/google"}, 200, &started)
	login, _ := url.Parse(started.URL)
	v := login.Query()
	if login.Host != "accounts.google.com" || v.Get("client_id") != "id1" || v.Get("access_type") != "offline" ||
		v.Get("redirect_uri") != "https://nexus.example.com/api/accounts/callback" ||
		!strings.Contains(v.Get("scope"), "gmail.readonly") || !strings.Contains(v.Get("scope"), "drive.readonly") || v.Get("state") == "" {
		t.Errorf("login url = %s", started.URL)
	}

	// The login comes back, to a browser that may not be logged in.
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	back := func(query string) string {
		t.Helper()
		res, err := noFollow.Get(c.url + "/api/accounts/callback?" + query)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.Header.Get("Location")
	}
	if res, _ := noFollow.Get(c.url + "/api/accounts/callback?state=nope&code=good"); res.StatusCode != 400 {
		t.Errorf("an unknown state = %d", res.StatusCode)
	}
	if where := back("state=" + v.Get("state") + "&code=good"); where != "http://nexus.lan/integrations/google?account=ana" {
		t.Errorf("came back to %q", where)
	}
	if where := back("state=" + v.Get("state") + "&code=good"); where != "" {
		t.Errorf("a state used twice went to %q", where)
	}

	var list struct {
		Accounts []struct {
			Slug, Name, Email, Kind string
			Services                []string
		}
	}
	answer = c.do("GET", "/api/accounts", nil, 200, &list)
	if len(list.Accounts) != 1 || list.Accounts[0].Email != "ana@example.com" || list.Accounts[0].Kind != "google" ||
		strings.Join(list.Accounts[0].Services, ",") != "mail" || strings.Contains(answer, "rt1") || strings.Contains(answer, "at1") {
		t.Errorf("accounts: %s", answer) // only what Google granted: not files
	}

	// Logging in again keeps the account, with new tokens.
	c.do("POST", "/api/accounts/connect", object{"services": []string{"mail"}, "slug": "ana"}, 200, &started)
	login, _ = url.Parse(started.URL)
	if where := back("state=" + login.Query().Get("state") + "&code=good"); !strings.Contains(where, "account=ana") {
		t.Errorf("logging in again came back to %q", where)
	}
	c.do("POST", "/api/accounts/connect", object{"services": []string{"mail"}}, 200, &started)
	login, _ = url.Parse(started.URL)
	if where := back("state=" + login.Query().Get("state") + "&error=access_denied"); !strings.Contains(where, "account_error=") {
		t.Errorf("a refused login came back to %q", where)
	}

	// Calls go only to Google, with the token.
	c.do("POST", "/api/accounts/ana/call", object{"url": "https://evil.example.com/x"}, 400, nil)
	c.do("POST", "/api/accounts/ana/call", object{"url": "http://gmail.googleapis.com/x"}, 400, nil)
	var called struct {
		Status int
		Body   json.RawMessage
		Base64 bool
	}
	c.do("POST", "/api/accounts/ana/call", object{"method": "GET", "url": "https://gmail.googleapis.com/gmail/v1/users/me/messages?q=is:unread"}, 200, &called)
	if called.Status != 200 || !strings.Contains(string(called.Body), `"m1"`) {
		t.Errorf("call = %+v", called)
	}
	c.do("POST", "/api/accounts/ana/call", object{"url": "https://www.googleapis.com/drive/v3/files/f1?alt=media"}, 200, &called)
	if !called.Base64 {
		t.Errorf("a PDF = %s", called.Body)
	}
	var saved struct{ Saved string }
	c.do("POST", "/api/accounts/ana/call", object{"url": "https://www.googleapis.com/drive/v3/files/f1?alt=media", "save": "files/x.pdf"}, 200, &saved)
	var file struct{ Content string }
	c.do("GET", "/api/files/files/x.pdf", nil, 200, &file)
	if saved.Saved != "files/x.pdf" {
		t.Errorf("saved = %+v", saved)
	}

	// New emails become events: the first look only says where they start.
	q := db.New(pool)
	runner := &account.Runner{Pool: pool, Keeper: keeper}
	runner.CheckAll(ctx, q)
	runner.CheckAll(ctx, q)
	runner.CheckAll(ctx, q)
	var events []struct {
		EventType string `json:"event_type"`
		Source    string
		Context   string
	}
	c.do("GET", "/api/events?type=account.*", nil, 200, &events)
	n := 0
	for _, e := range events {
		if strings.HasPrefix(e.EventType, "account.") {
			n++
			var m account.Mail
			json.Unmarshal([]byte(e.Context), &m)
			if e.EventType != "account.ana.email" || e.Source != "account:ana" || m.ID != "m1" || m.Text != "Seu código é 123456" ||
				m.From != "Banco <no-reply@banco.example>" || m.Subject != "Código" {
				t.Errorf("event = %+v", e)
			}
		}
	}
	if n != 1 {
		t.Errorf("%d email events, want 1", n)
	}
	a, err := q.GetAccount(ctx, "ana")
	if err != nil || a.MailCursor != "105" || a.LastError != "" {
		t.Errorf("account = %+v, %v", a, err)
	}

	c.do("PUT", "/api/accounts/ana", object{"name": "Ana", "enabled": false}, 200, nil)
	c.do("POST", "/api/accounts/ana/call", object{"url": "https://gmail.googleapis.com/gmail/v1/users/me/profile"}, 409, nil)
	c.do("DELETE", "/api/accounts/ana", nil, 204, nil)
	c.do("DELETE", "/api/accounts/ana", nil, 404, nil)
}

func TestAccountServices(t *testing.T) {
	if got := account.Granted("microsoft", "https://graph.microsoft.com/Mail.Read https://graph.microsoft.com/User.Read offline_access"); strings.Join(got, ",") != "mail" {
		t.Errorf("microsoft granted %v", got)
	}
	if s := account.Scope("microsoft", []string{"mail", "calendar_write"}); s != "offline_access openid email profile User.Read Mail.Read Calendars.ReadWrite" {
		t.Errorf("scope = %q", s)
	}
	for _, bad := range []string{"https://graph.microsoft.com.evil.example/x", "https://user@graph.microsoft.com/x", "https://graph.microsoft.com:8443/x"} {
		if account.Allowed("microsoft", bad) == nil {
			t.Errorf("%s allowed", bad)
		}
	}
	if account.Allowed("microsoft", "https://graph.microsoft.com/v1.0/me/messages") != nil || account.Allowed("google", "https://graph.microsoft.com/v1.0/me") == nil {
		t.Error("allowed")
	}
}
