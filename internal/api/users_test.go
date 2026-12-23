package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTotp(t *testing.T) {
	// The secret and the times of RFC 6238, of which these are the last six digits.
	key := []byte("12345678901234567890")
	secret := totpText.EncodeToString(key)
	for at, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 20000000000: "353130"} {
		if got := totpAt(key, at/totpPeriod); got != want {
			t.Errorf("the code at %d = %s, want %s", at, got, want)
		}
		for delta, ok := range map[int64]bool{0: true, -30: true, 30: true, 60: false, -60: false} {
			if at+delta < 0 {
				continue
			}
			if _, got := totpCheck(secret, " "+want[:3]+" "+want[3:], time.Unix(at+delta, 0)); got != ok {
				t.Errorf("the code of %d, %d seconds later: %v, want %v", at, delta, got, ok)
			}
		}
	}
	for _, code := range []string{"", "28708", "2870821", "abcdef"} {
		if _, ok := totpCheck(secret, code, time.Unix(59, 0)); ok {
			t.Errorf("the code %q was taken", code)
		}
	}
	if _, ok := totpCheck("", "287082", time.Unix(59, 0)); ok {
		t.Error("a code was taken without a secret")
	}
	if a, b := newTotpSecret(), newTotpSecret(); a == b || len(a) != 32 {
		t.Errorf("secrets = %s, %s", a, b)
	}
	if got := totpURI("ABC", "a b@example.com"); got != "otpauth://totp/Nexus:a%20b@example.com?secret=ABC&issuer=Nexus" {
		t.Errorf("uri = %s", got)
	}
}

func TestTries(t *testing.T) {
	tr := newTries()
	now := time.Now()
	for i := range 3 {
		if !tr.take("a", 3, now.Add(time.Duration(i)*time.Second)) {
			t.Fatalf("attempt %d was refused", i)
		}
	}
	if tr.take("a", 3, now.Add(time.Minute)) {
		t.Error("a fourth attempt was taken")
	}
	if !tr.take("b", 3, now) {
		t.Error("another key was refused")
	}
	tr.forgive("a", now.Add(time.Second)) // the second one was right
	if !tr.take("a", 3, now.Add(time.Minute)) || tr.take("a", 3, now.Add(time.Minute)) {
		t.Error("a forgiven attempt didn't give its place back, or gave more than it")
	}
	// The first leaves the window, and its place comes back.
	if !tr.take("a", 3, now.Add(triesWindow)) || tr.take("a", 3, now.Add(triesWindow)) {
		t.Error("the window didn't move")
	}
	tr.forgive("b", now)
	if _, ok := tr.at["b"]; ok {
		t.Error("a key with no attempts is kept")
	}
}

func TestFrom(t *testing.T) {
	for _, tt := range []struct {
		headers ClientAddress
		header  http.Header
		remote  string
		want    string
	}{
		{nil, http.Header{"X-Forwarded-For": {"9.9.9.9"}}, "10.0.0.1:5000", "10.0.0.1"},
		{ClientAddress{"CF-Connecting-IP", "X-Forwarded-For"}, http.Header{"X-Forwarded-For": {"9.9.9.9"}}, "10.0.0.1:5000", "9.9.9.9"},
		{ClientAddress{"CF-Connecting-IP", "X-Forwarded-For"}, http.Header{"Cf-Connecting-Ip": {"8.8.8.8"}, "X-Forwarded-For": {"9.9.9.9"}}, "10.0.0.1:5000", "8.8.8.8"},
		// Of a list, the last, which the nearest proxy wrote: the rest is what the caller says.
		{ClientAddress{"X-Forwarded-For"}, http.Header{"X-Forwarded-For": {"1.1.1.1, 2.2.2.2", "3.3.3.3"}}, "10.0.0.1:5000", "3.3.3.3"},
		{ClientAddress{"X-Forwarded-For"}, http.Header{"X-Forwarded-For": {"nonsense"}}, "10.0.0.1:5000", "10.0.0.1"},
		// An IPv6 network is one caller, whatever address of it calls.
		{nil, nil, "[2001:db8:1:2:3:4:5:6]:5000", "2001:db8:1:2::/64"},
		{nil, nil, "[::ffff:10.0.0.7]:5000", "10.0.0.7"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header, r.RemoteAddr = tt.header, tt.remote
		if got := (&Server{address: tt.headers}).from(r); got != tt.want {
			t.Errorf("from %v, %s with %v = %s, want %s", tt.header, tt.remote, tt.headers, got, tt.want)
		}
	}
}

// as is a client of the same server that isn't logged in.
func (c *client) as(header map[string]string) *client {
	return &client{t: c.t, url: c.url, header: header}
}

func TestUsers(t *testing.T) {
	c, _ := setup(t)
	c.login()
	const first = "a password to pass on"
	for _, bad := range []object{
		{"email": "wolf", "name": "Wolf", "password": first},
		{"email": "wolf@example.com", "name": " ", "password": first},
		{"email": "wolf@example.com", "name": "Wolf", "password": "short"},
		{"email": "wolf@example.com", "name": "Wolf", "password": strings.Repeat("x", 73)},
	} {
		c.do("POST", "/api/users", bad, 400, nil)
	}
	var made struct{ Handle string }
	c.do("POST", "/api/users", object{"email": " Wolf@Example.com ", "name": "Wolf", "password": first}, 200, &made)
	c.do("POST", "/api/users", object{"email": "wolf@example.com", "name": "Other", "password": first}, 409, nil)
	if made.Handle != "wolf" {
		t.Fatalf("handle = %q", made.Handle)
	}
	type user struct {
		Handle, Email, Name string
		Enabled             bool
		MustChange          bool       `json:"must_change"`
		TwoStep             bool       `json:"two_step"`
		LastLogin           *time.Time `json:"last_login"`
		Sessions            int
	}
	list := func() map[string]user {
		t.Helper()
		var users []user
		text := c.do("GET", "/api/users", nil, 200, &users)
		if strings.Contains(text, "password") || strings.Contains(text, "totp") {
			t.Errorf("the list tells too much: %s", text)
		}
		out := map[string]user{}
		for _, u := range users {
			out[u.Handle] = u
		}
		return out
	}
	if u := list(); len(u) != 2 || u["wolf"] != (user{"wolf", "wolf@example.com", "Wolf", true, true, false, nil, 0}) ||
		u["joao"].LastLogin == nil || u["joao"].Sessions != 1 || u["joao"].MustChange {
		t.Errorf("users = %+v", u)
	}

	// The new one chooses a password before anything else.
	w := c.as(nil)
	var me struct {
		Handle     string
		MustChange bool `json:"must_change"`
	}
	w.do("POST", "/api/login", object{"email": "wolf@example.com", "password": first}, 200, &me)
	if me.Handle != "wolf" || !me.MustChange {
		t.Errorf("login = %+v", me)
	}
	for _, route := range []string{"GET /api/agents", "GET /api/users", "POST /api/me/two-step", "GET /api/files", "GET /ws"} {
		method, path, _ := strings.Cut(route, " ")
		if got := w.do(method, path, object{}, 403, nil); !strings.Contains(got, passwordNeeded) {
			t.Errorf("%s = %s", route, got)
		}
	}
	w.do("GET", "/api/me", nil, 200, &me)
	const own = "what wolf chose alone"
	w.do("PUT", "/api/me/password", object{"current": "wrong", "password": own}, 403, nil)
	w.do("PUT", "/api/me/password", object{"current": first, "password": first}, 400, nil)
	w.do("PUT", "/api/me/password", object{"current": first, "password": "short"}, 400, nil)
	elsewhere := c.as(nil)
	elsewhere.do("POST", "/api/login", object{"email": "wolf@example.com", "password": first}, 200, nil)
	w.do("PUT", "/api/me/password", object{"current": first, "password": own}, 204, nil)
	w.do("GET", "/api/me", nil, 200, &me)
	if me.MustChange {
		t.Error("the password still is to change")
	}
	w.do("GET", "/api/agents", nil, 200, nil)
	elsewhere.do("GET", "/api/me", nil, 401, nil) // logged out everywhere else
	c.as(nil).do("POST", "/api/login", object{"email": "wolf@example.com", "password": first}, 401, nil)

	// They are the same: wolf changes Joao as Joao changes wolf. Nobody turns itself off.
	w.do("PUT", "/api/users/joao", object{"email": "joao@example.com", "name": "João", "enabled": true}, 204, nil)
	w.do("PUT", "/api/users/wolf", object{"email": "wolf@example.com", "name": "Wolf", "enabled": false}, 400, nil)
	w.do("PUT", "/api/users/nobody", object{"email": "n@example.com", "name": "N", "enabled": true}, 404, nil)
	w.do("PUT", "/api/users/joao", object{"email": "wolf@example.com", "name": "João", "enabled": true}, 409, nil)
	w.do("PUT", "/api/users/joao", object{"email": "nope", "name": "João", "enabled": true}, 400, nil)
	c.do("PUT", "/api/users/wolf", object{"email": "wolf@example.com", "name": "Wolf", "enabled": false}, 204, nil)
	w.do("GET", "/api/me", nil, 401, nil)
	if got := c.as(nil).do("POST", "/api/login", object{"email": "wolf@example.com", "password": own}, 403, nil); !strings.Contains(got, "turned off") {
		t.Errorf("a login of a user that is off = %s", got)
	}
	if u := list(); u["wolf"].Enabled || u["wolf"].Sessions != 0 || u["joao"].Name != "João" {
		t.Errorf("users = %+v", u)
	}
	c.do("PUT", "/api/users/wolf", object{"email": "wolf@example.com", "name": "Wolf", "enabled": true}, 204, nil)
	w.do("POST", "/api/login", object{"email": "wolf@example.com", "password": own}, 200, nil)

	// A password that someone else gives is to change again, and logs out.
	c.do("POST", "/api/users/joao/password", object{"password": "another one to pass"}, 400, nil) // one's own asks for the old one
	c.do("POST", "/api/users/wolf/password", object{"password": "short"}, 400, nil)
	c.do("POST", "/api/users/nobody/password", object{"password": "another one to pass"}, 404, nil)
	c.do("POST", "/api/users/wolf/password", object{"password": "another one to pass"}, 204, nil)
	w.do("GET", "/api/me", nil, 401, nil)
	w.do("POST", "/api/login", object{"email": "wolf@example.com", "password": "another one to pass"}, 200, &me)
	if !me.MustChange {
		t.Error("a password that was given isn't to change")
	}
	c.do("DELETE", "/api/users/wolf/sessions", nil, 204, nil)
	w.do("GET", "/api/me", nil, 401, nil)
	c.do("DELETE", "/api/users/nobody/sessions", nil, 404, nil)

	// What was tried is listed, the newest first, with no password.
	var logins []struct {
		Email, Handle, Why, Ip string
		Ok                     bool
	}
	text := c.do("GET", "/api/logins", nil, 200, &logins)
	if len(logins) < 6 || logins[0].Email != "wolf@example.com" || logins[0].Handle != "wolf" || !logins[0].Ok || logins[0].Ip != "127.0.0.1" ||
		strings.Contains(text, first) || strings.Contains(text, own) {
		t.Errorf("logins = %s", text)
	}
	var off, wrong int
	for _, l := range logins {
		if l.Why == "off" {
			off++
		}
		if l.Why == "password" && !l.Ok {
			wrong++
		}
	}
	if off != 1 || wrong != 1 {
		t.Errorf("logins = %s", text)
	}

	// An API token is nobody in particular: it lets nobody in.
	var token struct{ Token string }
	c.do("POST", "/api/tokens", object{"name": "script"}, 200, &token)
	withToken := c.as(map[string]string{"Authorization": "Bearer " + token.Token})
	withToken.do("GET", "/api/agents", nil, 200, nil)
	for _, route := range []string{"GET /api/users", "POST /api/users", "PUT /api/users/wolf", "POST /api/users/wolf/password",
		"DELETE /api/users/wolf/two-step", "DELETE /api/users/wolf/sessions", "GET /api/logins", "PUT /api/me/password", "POST /api/me/two-step"} {
		method, path, _ := strings.Cut(route, " ")
		if got := withToken.do(method, path, object{}, 403, nil); !strings.Contains(got, onlyInBrowser) {
			t.Errorf("%s with a token = %s", route, got)
		}
	}
}

func TestTwoStep(t *testing.T) {
	c, _ := setup(t)
	c.login()
	c.do("POST", "/api/users", object{"email": "wolf@example.com", "name": "Wolf", "password": password}, 200, nil)
	c.do("PUT", "/api/me/two-step", object{"code": "123456"}, 409, nil) // nothing is being set up
	c.do("POST", "/api/me/two-step", object{"password": "wrong"}, 403, nil)
	var setting struct{ Secret, URI string }
	c.do("POST", "/api/me/two-step", object{"password": password}, 200, &setting)
	if setting.URI != totpURI(setting.Secret, "joao@example.com") || len(setting.Secret) != 32 {
		t.Fatalf("setting up = %+v", setting)
	}
	key, err := totpText.DecodeString(setting.Secret)
	if err != nil {
		t.Fatal(err)
	}
	// The codes of now are made and used in the same period.
	if left := totpPeriod - time.Now().Unix()%totpPeriod; left < 8 {
		time.Sleep(time.Duration(left) * time.Second)
	}
	code := func(steps int64) string { return totpAt(key, time.Now().Unix()/totpPeriod+steps) }
	another := "000000"
	if another == code(0) || another == code(-1) || another == code(1) {
		another = "000001"
	}

	// Until a code of the app is given, the login is as it was.
	var me struct {
		TwoStep bool `json:"two_step"`
	}
	c.do("PUT", "/api/me/two-step", object{"code": another}, 400, nil)
	c.as(nil).do("POST", "/api/login", object{"email": "joao@example.com", "password": password}, 200, &me)
	if me.TwoStep {
		t.Error("the two-step login is on before a code")
	}
	c.do("PUT", "/api/me/two-step", object{"code": code(-1)}, 204, nil)
	c.do("GET", "/api/me", nil, 200, &me)
	if !me.TwoStep {
		t.Error("the two-step login isn't on")
	}
	c.do("POST", "/api/me/two-step", object{"password": password}, 409, nil)

	// A login now asks for the code, after the password, and a code works once.
	in := c.as(nil)
	login := func(password, code string, status int, want string) {
		t.Helper()
		got := in.do("POST", "/api/login", object{"email": "joao@example.com", "password": password, "code": code}, status, nil)
		if !strings.Contains(got, want) {
			t.Errorf("login = %s, want %s", got, want)
		}
	}
	login(password, "", 401, codeNeeded)
	login("wrong", code(0), 401, "wrong email or password")
	login(password, another, 401, "wrong code")
	login(password, code(-1), 401, "wrong code") // the one that set it up
	login(password, code(0), 200, `"two_step":true`)
	login(password, code(0), 401, "wrong code")
	login(password, code(-1), 401, "wrong code") // an older one than the last
	login(password, code(1), 200, "")
	if in.cookie == "" {
		t.Error("no cookie")
	}

	// Who lost the phone asks someone else, and logs in with the password alone.
	c.do("DELETE", "/api/users/joao/two-step", nil, 400, nil) // one's own asks for the password
	w := c.as(nil)
	w.do("POST", "/api/login", object{"email": "wolf@example.com", "password": password}, 200, nil)
	w.do("PUT", "/api/me/password", object{"current": password, "password": "what wolf chose alone"}, 204, nil)
	w.do("DELETE", "/api/users/nobody/two-step", nil, 404, nil)
	w.do("DELETE", "/api/users/joao/two-step", nil, 204, nil)
	login(password, "", 200, `"two_step":false`)

	// One turns its own off with its password.
	c.do("POST", "/api/me/two-step", object{"password": password}, 200, &setting)
	key, _ = totpText.DecodeString(setting.Secret)
	c.do("PUT", "/api/me/two-step", object{"code": code(0)}, 204, nil)
	login(password, "", 401, codeNeeded)
	c.do("POST", "/api/me/two-step/off", object{"password": "wrong"}, 403, nil)
	c.do("POST", "/api/me/two-step/off", object{"password": password}, 204, nil)
	login(password, "", 200, "")

	// The command on the server is the way back in for who lost everything.
	c.do("POST", "/api/me/two-step", object{"password": password}, 200, &setting)
	key, _ = totpText.DecodeString(setting.Secret)
	c.do("PUT", "/api/me/two-step", object{"code": code(0)}, 204, nil)
}

func TestLoginLimits(t *testing.T) {
	c, pool := setup(t, ClientAddress{"X-Real-IP"})
	from := func(address string) *client { return c.as(map[string]string{"X-Real-IP": address}) }
	right := object{"email": "joao@example.com", "password": password}
	wrong := object{"email": "joao@example.com", "password": "wrong"}

	// Joao logs in at home. Someone tries its password from two other places.
	home := from("10.0.0.1")
	home.do("POST", "/api/login", right, 200, nil)
	for _, address := range []string{"7.7.7.1", "7.7.7.2"} {
		there := from(address)
		for range triesPerAddress {
			there.do("POST", "/api/login", wrong, 401, nil)
		}
		// The address is out, even with the right password, and with another email.
		there.do("POST", "/api/login", right, 429, nil)
		there.do("POST", "/api/login", object{"email": "x@example.com", "password": "x"}, 429, nil)
	}
	// That was all the user has from places it never logged in from: a third
	// place is out for this user, and not for another.
	from("7.7.7.3").do("POST", "/api/login", right, 429, nil)
	from("7.7.7.3").do("POST", "/api/login", object{"email": "x@example.com", "password": "x"}, 401, nil)
	// At home, where Joao logged in before, it still gets in: nobody keeps it out from afar.
	from("10.0.0.1").do("POST", "/api/login", wrong, 401, nil)
	from("10.0.0.1").do("POST", "/api/login", right, 200, nil)

	// What was refused for being too many isn't kept.
	var kept int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM logins").Scan(&kept); err != nil || kept != 2*triesPerAddress+4 {
		t.Errorf("%d logins are kept: %v", kept, err)
	}

	// The command on the server turns a user on and its two-step login off.
	if _, err := pool.Exec(ctx, "UPDATE users SET enabled = false, totp_secret = 'ABC', must_change = true"); err != nil {
		t.Fatal(err)
	}
	home.do("GET", "/api/me", nil, 401, nil)
	if err := SaveUser(ctx, pool, "joao@example.com", "Joao", password); err != nil {
		t.Fatal(err)
	}
	var me struct {
		MustChange bool `json:"must_change"`
		TwoStep    bool `json:"two_step"`
	}
	home.do("POST", "/api/login", right, 200, &me)
	if me.MustChange || me.TwoStep {
		t.Errorf("after the command, me = %+v", me)
	}
}
