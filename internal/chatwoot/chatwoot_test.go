package chatwoot

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"nexus/internal/db"
	"nexus/internal/db/dbtest"
	"nexus/internal/files"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

var ctx = context.Background()

const secret = "the-bots-secret"

// fake plays a Chatwoot whose conversations are in it: it keeps what it was
// asked to change.
type fake struct {
	*httptest.Server
	mu            sync.Mutex
	calls         []string // method, path and body
	conversations map[string]string
	fail          map[string]int // what a path answers instead
}

func newFake(t *testing.T) *fake {
	f := &fake{fail: map[string]int{}, conversations: map[string]string{
		"12": `{"id": 12, "inbox_id": 5, "status": "pending", "can_reply": true, "meta": {}}`,
		"13": `{"id": 13, "inbox_id": 5, "status": "open", "can_reply": true, "meta": {"assignee_type": "User"}}`,
		"14": `{"id": 14, "inbox_id": 6, "status": "pending", "can_reply": true, "meta": {}}`,
		"15": `{"id": 15, "inbox_id": 5, "status": "pending", "can_reply": false, "meta": {}}`,
	}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Api-Access-Token") != "bot-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		defer f.mu.Unlock()
		path := strings.TrimPrefix(r.URL.Path, "/api/v1/accounts/1")
		if r.Method != http.MethodGet {
			f.calls = append(f.calls, r.Method+" "+path+" "+string(body))
		}
		if status := f.fail[path]; status != 0 {
			w.WriteHeader(status)
			w.Write([]byte(`{"error": "no luck"}`))
			return
		}
		if c := f.conversations[strings.TrimPrefix(path, "/conversations/")]; c != "" {
			w.Write([]byte(c))
			return
		}
		w.Write([]byte(`{"id": 900}`))
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fake) taken() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.calls
	f.calls = nil
	return out
}

func setup(t *testing.T, f *fake) (*pgxpool.Pool, *db.Queries) {
	pool := dbtest.New(t)
	q := db.New(pool)
	if _, err := q.CreateIntegration(ctx, db.CreateIntegrationParams{
		Slug: "suporte", Kind: "chatwoot", Name: "Suporte", Url: f.URL, ApiKey: "admin-token", AppID: "1",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateChatwoot(ctx, db.CreateChatwootParams{
		Slug: "site", Integration: "suporte", Name: "Site", InboxID: 5, InboxName: "Site", Channel: "WebWidget",
		BotID: 3, BotName: "Lia", BotToken: "bot-token", BotSecret: secret,
	}); err != nil {
		t.Fatal(err)
	}
	return pool, q
}

type event struct{ Type, Context, Source string }

func events(t *testing.T, pool *pgxpool.Pool, like string) (out []event) {
	t.Helper()
	rows, err := pool.Query(ctx, "SELECT event_type, context, source FROM events WHERE event_type LIKE $1 ORDER BY seq", like)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var e event
		if err := rows.Scan(&e.Type, &e.Context, &e.Source); err != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	return out
}

func sign(at, body, key string) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(at + "." + body))
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestSigned(t *testing.T) {
	now := time.Now()
	at := fmt.Sprint(now.Unix())
	old := fmt.Sprint(now.Add(-2 * time.Hour).Unix())
	for _, c := range []struct {
		name, at, header, key string
		want                  bool
	}{
		{"right", at, sign(at, "{}", secret), secret, true},
		{"another key", at, sign(at, "{}", "x"), secret, false},
		{"another body", at, sign(at, "{ }", secret), secret, false},
		{"another time", old, sign(at, "{}", secret), secret, false},
		{"too old", old, sign(old, "{}", secret), secret, false},
		{"no time", "", sign("", "{}", secret), secret, false},
		{"none", at, "", secret, false},
		{"no key", at, sign(at, "{}", ""), "", false},
	} {
		if got := Signed([]byte("{}"), c.at, c.header, c.key, now); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

const wrote = `{"event": "message_created", "id": 77, "message_type": "incoming", "content": "Oi, não consigo entrar", "private": false,
	"sender": {"id": 40, "name": "Bia", "email": "bia@example.com", "phone_number": "+5511999990000", "type": "contact"},
	"conversation": {"id": 12, "inbox_id": 5, "status": "pending", "channel": "Channel::WebWidget", "labels": ["login"], "meta": {"sender": {"id": 40}, "assignee_type": null}},
	"attachments": [{"file_type": "image", "data_url": "https://chat.example.com/tela.png"}]}`

func TestReceive(t *testing.T) {
	f := newFake(t)
	pool, q := setup(t, f)
	mux := http.NewServeMux()
	mux.Handle("POST /hooks/chatwoot/{slug}", Webhook{Pool: pool})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	post := func(path, body, key string) int {
		t.Helper()
		at := fmt.Sprint(time.Now().Unix())
		req, _ := http.NewRequest(http.MethodPost, srv.URL+path, strings.NewReader(body))
		req.Header.Set("X-Chatwoot-Timestamp", at)
		req.Header.Set("X-Chatwoot-Signature", sign(at, body, key))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if s := post("/hooks/chatwoot/other", wrote, secret); s != 404 {
		t.Errorf("an inbox that isn't there: %d", s)
	}
	if s := post("/hooks/chatwoot/site", wrote, "guess"); s != 401 {
		t.Errorf("a wrong signature: %d", s)
	}
	if got := events(t, pool, "chatwoot.%"); len(got) != 0 {
		t.Fatalf("events of nothing: %v", got)
	}
	for range 2 { // twice is once
		if s := post("/hooks/chatwoot/site", wrote, secret); s != 200 {
			t.Fatalf("a message: %d", s)
		}
	}
	// What isn't the robot's to answer.
	for _, change := range [][2]string{
		{`"status": "pending"`, `"status": "open"`},
		{`"assignee_type": null`, `"assignee_type": "User"`},
		{`"inbox_id": 5`, `"inbox_id": 6`},
		{`"private": false`, `"private": true`},
		{`"incoming"`, `"outgoing"`}, // the robot's own
		{`"incoming"`, `"activity"`},
		{`"message_created"`, `"message_updated"`},
	} {
		body := strings.Replace(strings.Replace(wrote, change[0], change[1], 1), `"id": 77`, `"id": 78`, 1)
		if s := post("/hooks/chatwoot/site", body, secret); s != 200 {
			t.Errorf("%s: %d", change[1], s)
		}
	}
	// A person gives a conversation back; one the customer reopened is told by
	// what they wrote.
	const changed = `{"event": "conversation_updated", "updated_at": 1798002738.6920123, "id": 13, "inbox_id": 5, "status": "pending", "channel": "Channel::WebWidget", "labels": [],
		"meta": {"sender": {"id": 41, "name": "Caio"}}, "changed_attributes": [{"status": {"previous_value": "open", "current_value": "pending"}}]}`
	post("/hooks/chatwoot/site", changed, secret)
	post("/hooks/chatwoot/site", changed, secret) // twice is once
	// As Chatwoot tells it, without what the status was.
	post("/hooks/chatwoot/site", `{"event": "conversation_status_changed", "id": 13, "inbox_id": 5, "status": "pending", "meta": {}, "changed_attributes": null}`, secret)
	again := strings.Replace(changed, "738.", "739.", 1)
	post("/hooks/chatwoot/site", strings.Replace(again, `"open"`, `"resolved"`, 1), secret)
	post("/hooks/chatwoot/site", strings.Replace(again, `"status": "pending"`, `"status": "open"`, 1), secret)
	want := []event{
		{"chatwoot.site.message", `{"conversation":12,"from":{"contact":40,"name":"Bia","email":"bia@example.com","phone":"+5511999990000"},` +
			`"text":"Oi, não consigo entrar","attachments":[{"type":"image","url":"https://chat.example.com/tela.png"}],"id":77,"channel":"WebWidget","labels":["login"]}`, "chatwoot:site"},
		{"chatwoot.site.returned", `{"conversation":13,"from":{"contact":41,"name":"Caio"},"channel":"WebWidget"}`, "chatwoot:site"},
	}
	if got := events(t, pool, "chatwoot.%"); !reflect.DeepEqual(got, want) {
		t.Errorf("events:\n%v\nwant:\n%v", got, want)
	}
	if calls := f.taken(); len(calls) != 0 {
		t.Errorf("Chatwoot was asked %v", calls)
	}
	// Someone of the team answers in a conversation of the robot: it is theirs.
	mine := strings.NewReplacer(`"incoming"`, `"outgoing"`, `"type": "contact"`, `"type": "user"`, `"id": 77`, `"id": 79`).Replace(wrote)
	post("/hooks/chatwoot/site", mine, secret)
	var calls []string
	for range 100 {
		if calls = f.taken(); len(calls) > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !reflect.DeepEqual(calls, []string{`POST /conversations/12/toggle_status {"status":"open"}`}) {
		t.Errorf("a person who answered: %v", calls)
	}
	// Off, it makes nothing.
	if _, err := q.UpdateChatwoot(ctx, db.UpdateChatwootParams{Slug: "site", Name: "Site", BotName: "Lia", Enabled: new(false)}); err != nil {
		t.Fatal(err)
	}
	post("/hooks/chatwoot/site", strings.Replace(wrote, `"id": 77`, `"id": 80`, 1), secret)
	if got := events(t, pool, "chatwoot.%"); len(got) != 2 {
		t.Errorf("an inbox that is off made events: %v", got)
	}
}

func TestSend(t *testing.T) {
	f := newFake(t)
	pool, q := setup(t, f)
	store := &files.Memory{}
	if _, err := store.Put(ctx, "files/manual.pdf", files.File{Type: "application/pdf", Content: []byte("%PDF")}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateAgent(ctx, db.CreateAgentParams{Slug: "lia", Name: "Lia", Prompt: "x", EngineSlug: dbtest.Engine(t, q, "m", "low")}); err != nil {
		t.Fatal(err)
	}
	r := &Runner{Pool: pool, Files: store}
	arrived := func(conversation int) string {
		id, err := q.CreateEvent(ctx, db.CreateEventParams{EventType: "chatwoot.site.message", Source: "chatwoot:site", Context: fmt.Sprintf(`{"conversation": %d, "text": "Oi"}`, conversation)})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	first, second := arrived(12), arrived(13)
	say := func(text string, parents ...string) string {
		t.Helper()
		id, err := q.CreateEvent(ctx, db.CreateEventParams{EventType: "chatwoot.site.send", Source: "agent:lia", Context: text, ParentIds: parents})
		if err != nil {
			t.Fatal(err)
		}
		r.SendAll(ctx, q)
		return id
	}
	state := func(id string) (status, reason string) {
		t.Helper()
		if err := pool.QueryRow(ctx, "SELECT status, coalesce(reason, '') FROM chatwoot_deliveries WHERE event_id = $1", id).Scan(&status, &reason); err != nil {
			t.Fatal(err)
		}
		return
	}
	is := func(id, status, reason string, calls ...string) {
		t.Helper()
		if s, why := state(id); s != status || !strings.Contains(why, reason) {
			t.Errorf("%s: %s, %q", id, s, why)
		}
		if got := f.taken(); len(got)+len(calls) > 0 && !reflect.DeepEqual(got, calls) {
			t.Errorf("Chatwoot was asked %q, not %q", got, calls)
		}
	}
	is(say("Oi, Bia!", first), "done", "told the customer: conversation 12", `POST /conversations/12/messages {"content":"Oi, Bia!","message_type":"outgoing","private":false}`)
	is(say(`{"conversation": 12, "text": "Vou chamar alguém.", "note": "Não achei a conta dela", "status": "open"}`), "done", "told the customer, left a note, made it open: conversation 12",
		`POST /conversations/12/messages {"content":"Vou chamar alguém.","message_type":"outgoing","private":false}`,
		`POST /conversations/12/messages {"content":"Não achei a conta dela","message_type":"outgoing","private":true}`,
		`POST /conversations/12/toggle_status {"status":"open"}`)
	is(say(`{"note": "Só pra vocês"}`, second), "done", "left a note", `POST /conversations/13/messages {"content":"Só pra vocês","message_type":"outgoing","private":true}`)
	// What can't be, at once.
	is(say("Oi", second), "pending", "is with a person of the team now")
	is(say(`{"conversation": 14, "text": "Oi"}`), "pending", "is of another inbox")
	is(say(`{"conversation": 15, "text": "Oi"}`), "pending", "doesn't let conversation 15 be answered now")
	is(say("Oi", first, second), "pending", "it follows from several conversations")
	is(say("Oi"), "pending", "it answers no conversation of this inbox")
	is(say(`{"conversation": 12, "txt": "Oi"}`), "pending", "isn't the JSON")
	is(say(`{"conversation": 12, "status": "pending"}`), "pending", "status is open")
	is(say(`{"conversation": 12, "file": "files/none.pdf"}`), "pending", "there is no file")
	if got := events(t, pool, "chatwoot.site.send_failed"); len(got) != 8 || got[0].Source != "nexus" || !strings.Contains(got[0].Context, "NOT done") {
		t.Errorf("what the agent was told: %v", got)
	}
	// A file goes as one.
	id := say(`{"conversation": 12, "file": "files/manual.pdf", "text": "O manual"}`)
	if s, _ := state(id); s != "done" {
		t.Errorf("a file: %s", s)
	}
	if got := f.taken(); len(got) != 1 || !strings.Contains(got[0], `name="attachments[]"; filename="manual.pdf"`) || !strings.Contains(got[0], "%PDF") || !strings.Contains(got[0], "O manual") {
		t.Errorf("a file went as %q", got)
	}
	// Another try goes on from where it was: the customer isn't told twice.
	f.mu.Lock()
	f.fail["/conversations/12/toggle_status"] = 500
	f.mu.Unlock()
	id = say(`{"conversation": 12, "text": "Resolvido!", "status": "resolved"}`)
	if s, why := state(id); s != "new" || !strings.Contains(why, "no luck") {
		t.Errorf("a failure: %s, %s", s, why)
	}
	f.taken()
	f.mu.Lock()
	delete(f.fail, "/conversations/12/toggle_status")
	f.mu.Unlock()
	if _, err := pool.Exec(ctx, "UPDATE chatwoot_deliveries SET retry_at = now() WHERE event_id = $1", id); err != nil {
		t.Fatal(err)
	}
	r.SendAll(ctx, q)
	is(id, "done", "made it resolved", `POST /conversations/12/toggle_status {"status":"resolved"}`)
	var status string
	if err := pool.QueryRow(ctx, "SELECT status FROM events WHERE id = $1", id).Scan(&status); err != nil || status != "done" {
		t.Errorf("the event is %s, %v", status, err)
	}
	// One that Chatwoot refuses isn't tried again.
	f.mu.Lock()
	f.fail["/conversations/12/messages"] = 422
	f.mu.Unlock()
	is(say("Oi", first), "pending", "Chatwoot answered 422: no luck", `POST /conversations/12/messages {"content":"Oi","message_type":"outgoing","private":false}`)
}

func TestAddress(t *testing.T) {
	f := newFake(t)
	_, q := setup(t, f)
	b, _ := json.Marshal(Outgoing{Conversation: 9, Status: Resolved})
	out, err := Address(ctx, q, "site", string(b), nil)
	if err != nil || out.Conversation != 9 || out.Status != Resolved {
		t.Errorf("%+v, %v", out, err)
	}
	if _, err := Address(ctx, q, "site", "  ", nil); err == nil {
		t.Error("nothing to send went")
	}
}
