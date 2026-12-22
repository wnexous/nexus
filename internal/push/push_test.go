package push

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"nexus/internal/db"
	"nexus/internal/db/dbtest"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

func bin(t *testing.T, s string) []byte {
	t.Helper()
	b, err := b64.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The example of RFC 8291, appendix A.
func TestSealAsTheRFC(t *testing.T) {
	key, err := ecdh.P256().NewPrivateKey(bin(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := sealWith([]byte("When I grow up, I want to be a watermelon"),
		bin(t, "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"),
		bin(t, "BTBZMqHH6r4Tts7J_aSIgg"), key, bin(t, "DGv6ra1nlYgDCS1FRnbzlw"))
	want := "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if err != nil || b64.EncodeToString(got) != want {
		t.Errorf("sealed %s, %v", b64.EncodeToString(got), err)
	}
	if _, err := seal(make([]byte, recordSize), bin(t, "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"), make([]byte, 16)); err == nil {
		t.Error("a message longer than a record was sealed")
	}
}

func TestText(t *testing.T) {
	for in, want := range map[string]string{
		"  **oi** `x`\n- a ":                      "oi x\n- a",
		`{"text":"olá","files":[{"file":"a/b"}]}`: "olá",
		`{"files":[{"file":"files/a/foto.png"}]}`: "foto.png",
		`{"outra":1}`:                             `{"outra":1}`,
		strings.Repeat("é", most+5):               strings.Repeat("é", most) + "…",
	} {
		if got := Text(in); got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
	}
}

// device is a browser with notifications on, and its maker's server.
type device struct {
	key    *ecdh.PrivateKey
	auth   []byte
	server *httptest.Server

	mu     sync.Mutex
	got    []Message
	answer []int // the next ones; 201 after them
	calls  int
}

func newDevice(t *testing.T, signer func() []byte) *device {
	key, _ := ecdh.P256().GenerateKey(rand.Reader)
	d := &device{key: key, auth: []byte("0123456789abcdef")}
	d.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		d.mu.Lock()
		defer d.mu.Unlock()
		d.calls++
		if len(d.answer) > 0 {
			code := d.answer[0]
			d.answer = d.answer[1:]
			w.WriteHeader(code)
			return
		}
		checkSigned(t, r, d.server.URL, signer())
		var m Message
		if err := json.Unmarshal(d.open(t, body), &m); err != nil {
			t.Error(err)
		}
		d.got = append(d.got, m)
		w.WriteHeader(201)
	}))
	t.Cleanup(d.server.Close)
	return d
}

func (d *device) open(t *testing.T, body []byte) []byte {
	salt, theirs, sealed := body[:16], body[21:21+65], body[21+65:]
	public, err := ecdh.P256().NewPublicKey(theirs)
	if err != nil {
		t.Fatal(err)
	}
	shared, _ := d.key.ECDH(public)
	ikm, _ := hkdf.Key(sha256.New, shared, d.auth, "WebPush: info\x00"+string(d.key.PublicKey().Bytes())+string(theirs), 32)
	cek, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	text, err := gcm.Open(nil, nonce, sealed, nil)
	if err != nil {
		t.Fatal(err)
	}
	return text[:len(text)-1]
}

func checkSigned(t *testing.T, r *http.Request, origin string, public []byte) {
	token, k, _ := strings.Cut(strings.TrimPrefix(r.Header.Get("Authorization"), "vapid t="), ", k=")
	parts := strings.Split(token, ".")
	if len(parts) != 3 || k != b64.EncodeToString(public) {
		t.Fatalf("authorization: %q", r.Header.Get("Authorization"))
	}
	key, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), public)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	signature := bin(t, parts[2])
	if !ecdsa.Verify(key, sum[:], new(big.Int).SetBytes(signature[:32]), new(big.Int).SetBytes(signature[32:])) {
		t.Error("the signature is wrong")
	}
	var claims struct {
		Aud, Sub string
		Exp      int64
	}
	json.Unmarshal(bin(t, parts[1]), &claims)
	if claims.Aud != origin || claims.Sub != about || claims.Exp <= time.Now().Unix() || r.Header.Get("TTL") != "86400" || r.Header.Get("Content-Encoding") != "aes128gcm" {
		t.Errorf("claims %+v, headers %v", claims, r.Header)
	}
}

func (d *device) messages() ([]Message, int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]Message{}, d.got...), d.calls
}

func TestNotifies(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)
	q := db.New(pool)
	dbtest.Engine(t, q, "echo", "")
	if _, err := q.CreateAgent(ctx, db.CreateAgentParams{Slug: "ana", Name: "Ana", Prompt: "x", EngineSlug: "fake-echo"}); err != nil {
		t.Fatal(err)
	}
	p := New(pool)
	p.waits = []time.Duration{time.Millisecond, time.Millisecond}
	key, err := p.signer(ctx)
	if err != nil {
		t.Fatal(err)
	}
	signer := func() []byte { b, _ := publicKey(key); return b }
	devices := map[string]*device{}
	for i, name := range []string{"joao", "maria"} {
		id, err := q.SaveUser(ctx, db.SaveUserParams{Email: name + "@example.com", Name: name, PasswordHash: "x"})
		if err != nil {
			t.Fatal(err)
		}
		d := newDevice(t, signer)
		devices[name] = d
		session := []byte{byte(i)}
		if err := q.CreateUserSession(ctx, db.CreateUserSessionParams{TokenHash: session, UserID: id, ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
		if err := q.SavePushDevice(ctx, db.SavePushDeviceParams{Endpoint: d.server.URL + "/x", Session: session, P256dh: d.key.PublicKey().Bytes(), Auth: d.auth}); err != nil {
			t.Fatal(err)
		}
	}
	p.client = devices["joao"].server.Client() // takes the servers of the tests, which share a certificate

	event := func(e db.CreateEventParams) string {
		t.Helper()
		id, err := q.CreateEvent(ctx, e)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	look := func() {
		t.Helper()
		var sending sync.WaitGroup
		if err := p.look(ctx, &sending); err != nil {
			t.Fatal(err)
		}
		sending.Wait()
	}
	said := func(name string, want ...string) {
		t.Helper()
		got, _ := devices[name].messages()
		var texts []string
		for _, m := range got {
			texts = append(texts, m.Title+"|"+m.Body+"|"+m.Path)
		}
		if fmt.Sprint(texts) != fmt.Sprint(want) {
			t.Errorf("%s was told %q, want %q", name, texts, want)
		}
	}

	asked := event(db.CreateEventParams{EventType: "chat", Context: "oi", Source: "user", Person: "joao", Agents: []string{"ana"}})
	event(db.CreateEventParams{EventType: "chat", Context: "**olá**", Source: "agent:ana", ParentIds: []string{asked}})
	event(db.CreateEventParams{EventType: "chat", Context: "bom dia", Source: "agent:ana"})
	event(db.CreateEventParams{EventType: "other", Context: "a machine's", Source: "agent:ana", ParentIds: []string{asked}})
	event(db.CreateEventParams{EventType: "chat", Context: "for an agent", Source: "agent:x", Agents: []string{"ana"}})
	event(db.CreateEventParams{EventType: "nexus.agent.ana.waiting", Context: "waits", Source: "nexus"})
	event(db.CreateEventParams{EventType: "nexus.agent.ana.approval", Context: "ana pede", Source: "nexus"})
	event(db.CreateEventParams{EventType: "nexus.agent.ana.failed", Context: "ana falhou", Source: "nexus"})
	// What is said in a question is for the person in it, whoever listens.
	question := func(to, kind, by, text string, agents ...string) {
		source, person := "agent:"+by, ""
		if by != "ana" {
			source, person = "user", by
		}
		context := `{"question":"Q-7","title":"Publico?","by":"` + by + `","text":"` + text + `"}`
		event(db.CreateEventParams{EventType: "question." + to + "." + kind, Context: context, Source: source, Person: person, Agents: agents})
	}
	question("maria", "new", "ana", "", "ana")
	question("maria", "said", "joao", "**eu** acho que sim")
	question("maria", "cancelled", "ana", "")
	question("ana", "said", "maria", "pode", "ana")
	look()
	look() // nothing twice
	all := []string{"Ana|bom dia|/agents/ana", "Nexus|ana pede|/questions", "Nexus|ana falhou|/agents/ana"}
	sorted := func(name string) {
		d := devices[name]
		d.mu.Lock()
		defer d.mu.Unlock()
		order := map[string]int{"": -2, "eu acho que sim": -1, "olá": 0, "bom dia": 1, "ana pede": 2, "ana falhou": 3}
		for i := range d.got { // they go side by side
			for j := i + 1; j < len(d.got); j++ {
				if order[d.got[j].Body] < order[d.got[i].Body] {
					d.got[i], d.got[j] = d.got[j], d.got[i]
				}
			}
		}
	}
	sorted("joao")
	sorted("maria")
	said("joao", append([]string{"Ana|olá|/agents/ana"}, all...)...)
	all = append([]string{"Ana: Publico?||/questions?id=7", "joao: Publico?|eu acho que sim|/questions?id=7"}, all...)
	said("maria", all...)

	// One that was being created while a later one was told isn't lost, and
	// what is told stays told once its time passes.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := q.WithTx(tx).CreateEvent(ctx, db.CreateEventParams{EventType: "chat", Context: "atrasado", Source: "agent:ana"}); err != nil {
		t.Fatal(err)
	}
	event(db.CreateEventParams{EventType: "chat", Context: "depois", Source: "agent:ana"})
	look()
	said("maria", append(all, "Ana|depois|/agents/ana")...)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	look()
	if _, err := pool.Exec(ctx, "UPDATE events SET created_at = created_at - interval '1 minute'"); err != nil {
		t.Fatal(err)
	}
	look()
	look()
	said("maria", append(all, "Ana|depois|/agents/ana", "Ana|atrasado|/agents/ana")...)
	if len(p.told) != 0 {
		t.Errorf("still remembers %v", p.told)
	}

	// One that is busy is tried again; one that refuses isn't; one that is
	// gone is forgotten.
	before := map[string]int{}
	for name, d := range devices {
		_, before[name] = d.messages()
	}
	devices["joao"].answer, devices["maria"].answer = []int{503, 429}, []int{400}
	event(db.CreateEventParams{EventType: "chat", Context: "de novo", Source: "agent:ana"})
	look()
	if got, calls := devices["joao"].messages(); calls-before["joao"] != 3 || got[len(got)-1].Body != "de novo" {
		t.Errorf("a busy one: %d calls, %+v", calls-before["joao"], got)
	}
	if _, calls := devices["maria"].messages(); calls-before["maria"] != 1 {
		t.Errorf("one that refuses had %d calls", calls-before["maria"])
	}
	devices["maria"].answer = []int{410}
	event(db.CreateEventParams{EventType: "chat", Context: "fim", Source: "agent:ana"})
	look()
	if left, err := q.PushDevices(ctx, nil); err != nil || len(left) != 1 || left[0].Handle != "joao" {
		t.Errorf("devices left: %+v, %v", left, err)
	}
	if err := New(pool).Send(ctx, devices["joao"].server.URL+"/x", devices["joao"].key.PublicKey().Bytes(), devices["joao"].auth, Message{}); err == nil || strings.Contains(err.Error(), "/x") {
		t.Errorf("the local network: %v", err)
	}
}
