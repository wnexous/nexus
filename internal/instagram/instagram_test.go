package instagram

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"nexus/internal/db"
	"nexus/internal/db/dbtest"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

var ctx = context.Background()

const secret = "the-app-secret"

// fakeGraph plays Meta's Graph API: it keeps what it was asked.
type fakeGraph struct {
	*httptest.Server
	mu    sync.Mutex
	calls []string // method, path and body, as one line each
	fail  string   // a path that answers 400
}

func newGraph(t *testing.T) *fakeGraph {
	g := &fakeGraph{}
	g.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		auth := r.Header.Get("Authorization")
		g.mu.Lock()
		path := r.URL.Path
		if fields := r.URL.Query().Get("subscribed_fields"); fields != "" {
			path += "?subscribed_fields=" + fields
		}
		g.calls = append(g.calls, r.Method+" "+path+" "+strings.TrimPrefix(auth, "Bearer ")+" "+string(body))
		fail := g.fail
		g.mu.Unlock()
		switch {
		case fail != "" && r.URL.Path == fail:
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error": {"message": "(#10) This message is sent outside of allowed window.", "code": 10}}`))
		case r.URL.Path == "/"+Version+"/me":
			w.Write([]byte(`{"user_id": "17841400000000001", "username": "lumen.store", "id": "9876"}`))
		case r.URL.Path == "/"+Version+"/me/assigned_instagram_accounts":
			switch strings.TrimPrefix(auth, "Bearer ") {
			case "system-one":
				w.Write([]byte(`{"data": [{"id": "17841400000000001", "username": "lumen.store"}]}`))
			case "system-two":
				w.Write([]byte(`{"data": [{"id": "17841400000000001", "username": "lumen.store"}, {"id": "17841400000000002", "username": "lumen.outlet"}]}`))
			default:
				w.Write([]byte(`{"data": []}`))
			}
		case strings.HasSuffix(r.URL.Path, "/subscribed_apps") && strings.Contains(r.URL.Query().Get("subscribed_fields"), "story_insights"):
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`{"error": {"message": "(#200) Requires instagram_manage_insights permission", "code": 200}}`))
		case strings.HasSuffix(r.URL.Path, "/subscribed_apps") && strings.Contains(r.URL.Query().Get("subscribed_fields"), "follow"):
			w.Write([]byte(`{"success": false}`))
		case strings.HasSuffix(r.URL.Path, "/subscribed_apps"):
			w.Write([]byte(`{"success": true}`))
		case strings.HasSuffix(r.URL.Path, "/messages"):
			w.Write([]byte(`{"recipient_id": "x", "message_id": "mid.out"}`))
		case strings.HasSuffix(r.URL.Path, "/replies"):
			w.Write([]byte(`{"id": "17890000000000999"}`))
		case r.URL.Path == "/refresh_access_token":
			if r.URL.Query().Get("access_token") != "tok-1" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.Write([]byte(`{"access_token": "tok-2", "token_type": "bearer", "expires_in": 5183944}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(g.Close)
	return g
}

func (g *fakeGraph) taken() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := g.calls
	g.calls = nil
	return out
}

// setup makes a Meta app on the fake Graph API, of Unified Login unless a
// login is given, and an account of it.
func setup(t *testing.T, g *fakeGraph, login ...string) (*pgxpool.Pool, *db.Queries) {
	pool := dbtest.New(t)
	q := db.New(pool)
	if _, err := q.CreateIntegration(ctx, db.CreateIntegrationParams{
		Slug: "meta", Kind: "instagram", Name: "Meta", Url: g.URL, ApiKey: secret, AppID: "1234", VerifyToken: "verify-me",
		Login: append(login, Unified)[0],
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateInstagram(ctx, db.CreateInstagramParams{
		Slug: "loja", Integration: "meta", Name: "Loja", AccountID: "17841400000000001", Username: "lumen.store", Token: "tok-1", Kinds: Kinds,
	}); err != nil {
		t.Fatal(err)
	}
	return pool, q
}

func sign(body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func hook(t *testing.T, pool *pgxpool.Pool) *httptest.Server {
	mux := http.NewServeMux()
	mux.Handle("/hooks/instagram/{slug}", Webhook{Pool: pool})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func post(t *testing.T, url string, body []byte, signature string) int {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(string(body)))
	req.Header.Set("X-Hub-Signature-256", signature)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func events(t *testing.T, pool *pgxpool.Pool, like string) (out []db.Event) {
	t.Helper()
	rows, err := pool.Query(ctx, "SELECT id, event_type, context, source FROM events WHERE event_type LIKE $1 ORDER BY seq", like)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var e db.Event
		if err := rows.Scan(&e.ID, &e.EventType, &e.Context, &e.Source); err != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	return out
}

// Meta checks the address with the verify token, and gets its challenge.
func TestVerify(t *testing.T) {
	g := newGraph(t)
	pool, _ := setup(t, g)
	srv := hook(t, pool)
	get := func(path string) (int, string) {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	if code, body := get("/hooks/instagram/meta?hub.mode=subscribe&hub.verify_token=verify-me&hub.challenge=1158201444"); code != 200 || body != "1158201444" {
		t.Errorf("the right token: %d %q", code, body)
	}
	if code, _ := get("/hooks/instagram/meta?hub.mode=subscribe&hub.verify_token=wrong&hub.challenge=1"); code != http.StatusForbidden {
		t.Errorf("a wrong token: %d", code)
	}
	if code, _ := get("/hooks/instagram/nope?hub.mode=subscribe&hub.verify_token=verify-me&hub.challenge=1"); code != http.StatusNotFound {
		t.Errorf("an integration that isn't there: %d", code)
	}
}

// What Meta sends, signed with the app's secret, becomes events of the
// account, once even when sent twice; what the account sent itself, or a
// wrong signature, makes none.
func TestReceive(t *testing.T) {
	g := newGraph(t)
	pool, q := setup(t, g)
	srv := hook(t, pool)
	url := srv.URL + "/hooks/instagram/meta"
	dm := []byte(`{"object": "instagram", "entry": [{"id": "17841400000000001", "time": 1, "messaging": [
		{"sender": {"id": "IGSID-ana"}, "recipient": {"id": "17841400000000001"}, "timestamp": 1,
		 "message": {"mid": "mid.1", "text": "Do you ship to Portugal?"}},
		{"sender": {"id": "17841400000000001"}, "recipient": {"id": "IGSID-ana"}, "timestamp": 2,
		 "message": {"mid": "mid.2", "text": "an echo of ours", "is_echo": true}}]}]}`)
	if code := post(t, url, dm, "sha256=00"); code != http.StatusUnauthorized {
		t.Errorf("a wrong signature: %d", code)
	}
	if got := events(t, pool, "instagram.%"); len(got) != 0 {
		t.Fatalf("a wrong signature made events: %+v", got)
	}
	for range 2 { // Meta sends it again
		if code := post(t, url, dm, sign(dm)); code != 200 {
			t.Fatalf("a signed message: %d", code)
		}
	}
	// A comment, in changes and in the entry itself, and the account's own reply.
	comments := []byte(`{"object": "instagram", "entry": [
		{"id": "17841400000000001", "time": 3, "changes": [{"field": "comments", "value": {
			"id": "c1", "text": "Love the Arc!", "from": {"id": "IGSID-bia", "username": "bia"},
			"media": {"id": "m1", "media_product_type": "FEED"}}}]},
		{"id": "17841400000000001", "time": 4, "field": "comments", "value": {
			"id": "c2", "text": "price?", "from": {"id": "IGSID-caio", "username": "caio"}, "media": {"id": "m1"}, "parent_id": "c1"}},
		{"id": "17841400000000001", "time": 5, "changes": [{"field": "comments", "value": {
			"id": "c3", "text": "thanks!", "from": {"id": "17841400000000001", "username": "lumen.store"}}}]},
		{"id": "someone-else", "time": 6, "changes": [{"field": "comments", "value": {"id": "c4", "text": "not ours", "from": {"id": "x"}}}]},
		{"id": "17841400000000001", "time": 7, "changes": [{"field": "comments", "value": {
			"comment_id": "c5", "text": "as Unified Login names it", "from": {"id": "IGSID-dani", "username": "dani"}}}]}]}`)
	if code := post(t, url, comments, sign(comments)); code != 200 {
		t.Fatalf("signed comments: %d", code)
	}
	got := events(t, pool, "instagram.%")
	if len(got) != 4 {
		t.Fatalf("events: %+v", got)
	}
	var m Message
	json.Unmarshal([]byte(got[0].Context), &m)
	if got[0].EventType != "instagram.loja.messages" || got[0].Source != "instagram:loja" || m.From != "IGSID-ana" || m.Text != "Do you ship to Portugal?" || m.ID != "mid.1" {
		t.Errorf("the message: %+v %+v", got[0], m)
	}
	var c Comment
	json.Unmarshal([]byte(got[2].Context), &c)
	if got[1].EventType != "instagram.loja.comments" || c.ID != "c2" || c.Parent != "c1" || c.Username != "caio" || c.Media != "m1" {
		t.Errorf("the comments: %+v %+v", got[1:], c)
	}
	if json.Unmarshal([]byte(got[3].Context), &c); c.ID != "c5" || c.From != "IGSID-dani" {
		t.Errorf("a comment with comment_id: %+v", c)
	}
	if a, _ := q.GetInstagram(ctx, "loja"); a.LastEventAt == nil {
		t.Error("the account wasn't heard")
	}

	// Every other field: what comes in messaging or standby becomes {from,
	// <its key>}, what comes in changes its value; once, even when sent again.
	// The account's own reaction and a field Meta doesn't have make none.
	others := []byte(`{"object": "instagram", "entry": [{"id": "17841400000000001", "time": 8, "messaging": [
		{"sender": {"id": "IGSID-ana"}, "recipient": {"id": "17841400000000001"}, "timestamp": 8,
		 "reaction": {"mid": "mid.out", "action": "react", "reaction": "love", "emoji": "\u2764"}},
		{"sender": {"id": "17841400000000001"}, "recipient": {"id": "IGSID-ana"}, "timestamp": 9,
		 "reaction": {"mid": "mid.1", "action": "react", "reaction": "love"}},
		{"sender": {"id": "IGSID-ana"}, "recipient": {"id": "17841400000000001"}, "timestamp": 10, "read": {"mid": "mid.out"}},
		{"sender": {"id": "IGSID-bia"}, "recipient": {"id": "17841400000000001"}, "timestamp": 11,
		 "postback": {"mid": "mid.3", "title": "See prices", "payload": "PRICES"}},
		{"sender": {"id": "IGSID-bia"}, "recipient": {"id": "17841400000000001"}, "timestamp": 12,
		 "referral": {"ref": "ad-7", "source": "IGME", "type": "OPEN_THREAD"}},
		{"sender": {"id": "IGSID-ana"}, "recipient": {"id": "17841400000000001"}, "timestamp": 13,
		 "message_edit": {"mid": "mid.1", "text": "Do you ship to Lisbon?", "num_edit": 1}},
		{"sender": {"id": "IGSID-caio"}, "recipient": {"id": "17841400000000001"}, "timestamp": 14,
		 "pass_thread_control": {"previous_owner_app_id": "1", "new_owner_app_id": "1234", "metadata": "to the bot"}},
		{"sender": {"id": "IGSID-ema"}, "recipient": {"id": "17841400000000001"}, "timestamp": 16,
		 "optin": {"type": "notification_messages", "payload": "launch", "notification_messages_token": "nt-1"}},
		{"sender": {"id": "IGSID-ema"}, "recipient": {"id": "17841400000000001"}, "timestamp": 17, "made_up_key": {"x": 1}}],
		"standby": [{"sender": {"id": "IGSID-dani"}, "recipient": {"id": "17841400000000001"}, "timestamp": 15,
		 "message": {"mid": "mid.4", "text": "anyone there?"}}],
		"changes": [
		 {"field": "live_comments", "value": {"id": "lc1", "text": "hi from the live", "from": {"id": "IGSID-ema", "username": "ema"}, "media": {"id": "live1"}}},
		 {"field": "mentions", "value": {"comment_id": "c7", "media_id": "m9"}},
		 {"field": "story_insights", "value": {"media_id": "s1", "impressions": 44, "reach": 40, "taps_forward": 3, "taps_back": -1, "exits": 2, "replies": 0}},
		 {"field": "follow", "value": {"from": {"id": "IGSID-fabi", "username": "fabi"}}},
		 {"field": "made_up", "value": {"id": "x"}}]}]}`)
	for range 2 {
		if code := post(t, url, others, sign(others)); code != 200 {
			t.Fatalf("the other fields: %d", code)
		}
	}
	got = events(t, pool, "instagram.%")[4:]
	wanted := []struct{ kind, context string }{
		{"message_reactions", `{"from": "IGSID-ana", "reaction": {"mid": "mid.out", "action": "react", "reaction": "love", "emoji": "\u2764"}}`},
		{"messaging_seen", `{"from": "IGSID-ana", "read": {"mid": "mid.out"}}`},
		{"messaging_postbacks", `{"from": "IGSID-bia", "postback": {"mid": "mid.3", "title": "See prices", "payload": "PRICES"}}`},
		{"messaging_referral", `{"from": "IGSID-bia", "referral": {"ref": "ad-7", "source": "IGME", "type": "OPEN_THREAD"}}`},
		{"message_edit", `{"from": "IGSID-ana", "message_edit": {"mid": "mid.1", "text": "Do you ship to Lisbon?", "num_edit": 1}}`},
		{"messaging_handover", `{"from": "IGSID-caio", "pass_thread_control": {"previous_owner_app_id": "1", "new_owner_app_id": "1234", "metadata": "to the bot"}}`},
		{"messaging_optins", `{"from": "IGSID-ema", "optin": {"type": "notification_messages", "payload": "launch", "notification_messages_token": "nt-1"}}`},
		{"standby", `{"from": "IGSID-dani", "message": {"mid": "mid.4", "text": "anyone there?"}}`},
		{"live_comments", `{"comment_id": "lc1", "from": "IGSID-ema", "username": "ema", "text": "hi from the live", "media_id": "live1"}`},
		{"mentions", `{"comment_id": "c7", "media_id": "m9"}`},
		{"story_insights", `{"media_id": "s1", "impressions": 44, "reach": 40, "taps_forward": 3, "taps_back": -1, "exits": 2, "replies": 0}`},
		{"follow", `{"from": {"id": "IGSID-fabi", "username": "fabi"}}`},
	}
	if len(got) != len(wanted) {
		t.Fatalf("the other fields made %d events: %+v", len(got), got)
	}
	for i, w := range wanted {
		var have, want any
		json.Unmarshal([]byte(got[i].Context), &have)
		json.Unmarshal([]byte(w.context), &want)
		if got[i].EventType != "instagram.loja."+w.kind || !reflect.DeepEqual(have, want) {
			t.Errorf("%s: %s %s", w.kind, got[i].EventType, got[i].Context)
		}
	}

	// An account that takes only messages lets the rest go.
	q.UpdateInstagram(ctx, db.UpdateInstagramParams{Slug: "loja", Name: "Loja", Kinds: []string{"messages"}, Enabled: true})
	again := []byte(strings.ReplaceAll(string(comments), `"c1"`, `"c9"`))
	post(t, url, again, sign(again))
	again = []byte(strings.ReplaceAll(string(others), `"timestamp": 1`, `"timestamp": 2`))
	post(t, url, again, sign(again))
	if got := events(t, pool, "instagram.%"); len(got) != 16 {
		t.Errorf("with only messages: %d events", len(got))
	}
}

// An event instagram.<slug>.enviar goes as it asks: a direct message, a
// public reply under a comment, or a private one; a text alone answers what
// it follows from. What Meta refuses for good tells the agent.
func TestSend(t *testing.T) {
	for _, login := range Logins {
		t.Run(login, func(t *testing.T) { testSend(t, login) })
	}
}

func testSend(t *testing.T, login string) {
	g := newGraph(t)
	pool, q := setup(t, g, login)
	if _, err := q.CreateAgent(ctx, db.CreateAgentParams{Slug: "mira", Name: "Mira", Prompt: "p", EngineSlug: ""}); err != nil {
		t.Fatal(err)
	}
	ev := func(typ, context, source string, parents ...string) string {
		id, err := q.CreateEvent(ctx, db.CreateEventParams{EventType: typ, Context: context, Source: source, ParentIds: parents})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	dm := ev("instagram.loja.messages", `{"from": "IGSID-ana", "text": "hi", "id": "mid.1"}`, "instagram:loja")
	comment := ev("instagram.loja.comments", `{"comment_id": "c1", "from": "IGSID-bia", "text": "price?"}`, "instagram:loja")
	tapped := ev("instagram.loja.messaging_postbacks", `{"from": "IGSID-dani", "postback": {"mid": "mid.3", "payload": "PRICES"}}`, "instagram:loja")
	mention := ev("instagram.loja.mentions", `{"comment_id": "c7", "media_id": "m9"}`, "instagram:loja")
	ev("instagram.loja.enviar", "Yes, we ship to Portugal.", "agent:mira", dm)
	ev("instagram.loja.enviar", "It's R$ 289.", "agent:mira", comment)
	ev("instagram.loja.enviar", `{"comment": "c1", "private": true, "text": "Sent you the details!"}`, "agent:mira")
	ev("instagram.loja.enviar", `{"to": "IGSID-caio", "text": "Hello"}`, "agent:mira")
	ev("instagram.loja.enviar", "From R$ 189.", "agent:mira", tapped)
	lost := ev("instagram.loja.enviar", "to nobody", "agent:mira")
	// A mention is under a post of someone else's: it isn't answered under it.
	unanswerable := ev("instagram.loja.enviar", "thanks!", "agent:mira", mention)

	r := &Runner{Pool: pool}
	r.SendAll(ctx, q)
	calls := g.taken()
	want := []string{
		`POST /` + Version + `/17841400000000001/messages tok-1 {"message":{"text":"Yes, we ship to Portugal."},"recipient":{"id":"IGSID-ana"}}`,
		`POST /` + Version + `/c1/replies tok-1 {"message":"It's R$ 289."}`,
		`POST /` + Version + `/17841400000000001/messages tok-1 {"message":{"text":"Sent you the details!"},"recipient":{"comment_id":"c1"}}`,
		`POST /` + Version + `/17841400000000001/messages tok-1 {"message":{"text":"Hello"},"recipient":{"id":"IGSID-caio"}}`,
		`POST /` + Version + `/17841400000000001/messages tok-1 {"message":{"text":"From R$ 189."},"recipient":{"id":"IGSID-dani"}}`,
	}
	if strings.Join(calls, "\n") != strings.Join(want, "\n") {
		t.Errorf("the calls:\n%s\nwant:\n%s", strings.Join(calls, "\n"), strings.Join(want, "\n"))
	}
	sent := events(t, pool, "instagram.loja.enviar")
	for _, e := range sent[:5] {
		if got, _ := q.GetEvent(ctx, e.ID); got.Status != "done" {
			t.Errorf("event %s is %s", e.ID, got.Status)
		}
	}
	// One that answers nothing is a mistake: pending at once, and Mira is told.
	for _, id := range []string{lost, unanswerable} {
		if got, _ := q.GetEvent(ctx, id); got.Status != "pending" {
			t.Errorf("the lost one is %s", got.Status)
		}
	}
	unsent := events(t, pool, "instagram.loja.nao-enviada")
	if len(unsent) != 2 || !strings.Contains(unsent[0].Context, "answers no message nor comment") {
		t.Errorf("unsent: %+v", unsent)
	}

	// Meta refusing for good (outside the 24-hour window) is pending at once too.
	g.mu.Lock()
	g.fail = "/" + Version + "/17841400000000001/messages"
	g.mu.Unlock()
	late := ev("instagram.loja.enviar", `{"to": "IGSID-ana", "text": "late"}`, "agent:mira")
	r.SendAll(ctx, q)
	if got, _ := q.GetEvent(ctx, late); got.Status != "pending" {
		t.Errorf("a refused one is %s", got.Status)
	}
	if got := events(t, pool, "instagram.loja.nao-enviada"); len(got) != 3 || !strings.Contains(got[2].Context, "outside of allowed window") {
		t.Errorf("unsent after a refusal: %+v", got)
	}
	// A direct message over 1000 bytes isn't sent at all.
	long := ev("instagram.loja.enviar", `{"to": "IGSID-ana", "text": "`+strings.Repeat("a", 1001)+`"}`, "agent:mira")
	r.SendAll(ctx, q)
	if got, _ := q.GetEvent(ctx, long); got.Status != "pending" {
		t.Errorf("a long one is %s", got.Status)
	}
}

// A token a week old is refreshed, and the new one kept.
func TestRefresh(t *testing.T) {
	g := newGraph(t)
	pool, q := setup(t, g, Instagram)
	r := &Runner{Pool: pool}
	r.RefreshAll(ctx, q)
	if calls := g.taken(); len(calls) != 0 {
		t.Errorf("a new token was refreshed: %v", calls)
	}
	if _, err := pool.Exec(ctx, "UPDATE instagrams SET token_at = now() - interval '8 days'"); err != nil {
		t.Fatal(err)
	}
	r.RefreshAll(ctx, q)
	a, _ := q.GetInstagram(ctx, "loja")
	if a.Token != "tok-2" || a.TokenExpiresAt == nil || a.LastError != "" {
		t.Errorf("after the refresh: token %q, expires %v, error %q", a.Token, a.TokenExpiresAt, a.LastError)
	}
	// A token Meta won't refresh says so on the account.
	if _, err := pool.Exec(ctx, "UPDATE instagrams SET token_at = now() - interval '8 days'"); err != nil {
		t.Fatal(err)
	}
	r.RefreshAll(ctx, q)
	if a, _ := q.GetInstagram(ctx, "loja"); !strings.Contains(a.LastError, "couldn't be refreshed") || a.Token != "tok-2" {
		t.Errorf("a refused refresh: %q, token %q", a.LastError, a.Token)
	}
	// A system user's token, of Unified Login, doesn't expire: it isn't refreshed.
	g.taken()
	if _, err := pool.Exec(ctx, "UPDATE integrations SET login = 'unified'; UPDATE instagrams SET token_at = now() - interval '80 days'"); err != nil {
		t.Fatal(err)
	}
	r.RefreshAll(ctx, q)
	if calls := g.taken(); len(calls) != 0 {
		t.Errorf("a system user's token was refreshed: %v", calls)
	}
}

// The account a token is of: with Instagram Login, /me; with Unified Login,
// one of the system user's, by its id or username, or its only one. Each
// subscribes by its own path.
func TestAccount(t *testing.T) {
	g := newGraph(t)
	unified := Graph{URL: g.URL, Login: Unified}
	for _, c := range []struct{ token, want, id, mistake string }{
		{"system-one", "", "17841400000000001", ""},
		{"system-two", "", "", "several accounts, @lumen.store (17841400000000001), @lumen.outlet (17841400000000002)"},
		{"system-two", "@lumen.outlet", "17841400000000002", ""},
		{"system-two", "LUMEN.OUTLET", "17841400000000002", ""},
		{"system-two", "17841400000000001", "17841400000000001", ""},
		{"system-two", "lumen.other", "", "isn't of the account lumen.other"},
		{"system-none", "", "", "of no Instagram account"},
	} {
		a, err := unified.Account(ctx, c.token, c.want)
		var mistake Mistake
		if c.mistake != "" && (!errors.As(err, &mistake) || !strings.Contains(err.Error(), c.mistake)) || c.mistake == "" && (err != nil || a.ID != c.id) {
			t.Errorf("%s %q: %+v, %v", c.token, c.want, a, err)
		}
	}
	if a, err := (Graph{URL: g.URL, Login: Instagram}).Account(ctx, "tok-1", ""); err != nil || a.ID != "17841400000000001" || a.Username != "lumen.store" {
		t.Errorf("of Instagram Login: %+v, %v", a, err)
	}
	g.taken()
	unified.Subscribe(ctx, "system-one", "17841400000000001", []string{"comments", "messages"})
	Graph{URL: g.URL, Login: Instagram}.Subscribe(ctx, "tok-1", "17841400000000001", []string{"comments", "messages"})
	want := []string{
		"POST /" + Version + "/17841400000000001/subscribed_apps?subscribed_fields=comments,messages system-one ",
		"POST /" + Version + "/me/subscribed_apps?subscribed_fields=comments,messages tok-1 ",
	}
	if calls := g.taken(); !slices.Equal(calls, want) {
		t.Errorf("the subscriptions: %q", calls)
	}
}

// A field Meta refuses (no permission for it) doesn't take the others with
// it: they are asked for one by one, and then the rest together. A field
// only the app's dashboard takes isn't asked for.
func TestSubscribeEach(t *testing.T) {
	g := newGraph(t)
	unified := Graph{URL: g.URL, Login: Unified}
	if got := Subscribable(Kinds); slices.Contains(got, "messaging_handover") || len(got) != len(Kinds)-1 || !slices.Contains(Kinds, "messaging_handover") {
		t.Errorf("subscribable: %v", got)
	}
	refused, err := unified.SubscribeEach(ctx, "system-one", "17841400000000001", []string{"comments", "messages", "story_insights"})
	if err != nil || len(refused) != 1 || !strings.Contains(refused["story_insights"], "instagram_manage_insights") {
		t.Errorf("refused %v, %v", refused, err)
	}
	path := "POST /" + Version + "/17841400000000001/subscribed_apps?subscribed_fields="
	want := []string{path + "comments,messages,story_insights system-one ", path + "comments system-one ", path + "messages system-one ",
		path + "story_insights system-one ", path + "comments,messages system-one "}
	if calls := g.taken(); !slices.Equal(calls, want) {
		t.Errorf("the calls: %q", calls)
	}
	// All taken: one call. All refused: the error.
	if refused, err := unified.SubscribeEach(ctx, "system-one", "17841400000000001", []string{"comments"}); err != nil || refused != nil || len(g.taken()) != 1 {
		t.Errorf("one field: %v, %v", refused, err)
	}
	if _, err := unified.SubscribeEach(ctx, "system-one", "17841400000000001", []string{"story_insights"}); err == nil || len(g.taken()) != 1 {
		t.Errorf("a refused field: %v", err)
	}
	// Meta may say yes without subscribing: what it answered is said, and
	// the fields are asked for one by one too.
	refused, err = unified.SubscribeEach(ctx, "system-one", "17841400000000001", []string{"comments", "follow"})
	if err != nil || len(refused) != 1 || refused["follow"] != `Instagram didn't subscribe the app to the account: it answered {"success": false}` {
		t.Errorf("a field Meta says yes to, without subscribing: %v, %v", refused, err)
	}
	if calls := g.taken(); len(calls) != 4 || calls[3] != path+"comments system-one " {
		t.Errorf("the calls: %q", calls)
	}
}

func TestSigned(t *testing.T) {
	body := []byte(`{"a":1}`)
	if !Signed(body, sign(body), secret) || Signed(body, sign(body), "other") || Signed(body, "", secret) || Signed(body, "sha1=00", secret) || Signed(body, sign(body), "") {
		t.Error("Signed is wrong")
	}
}
