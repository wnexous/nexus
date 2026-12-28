package whatsapp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"nexus/internal/db"
	"nexus/internal/db/dbtest"
	"nexus/internal/files"
	"nexus/internal/provider"
	"nexus/internal/whatsapp/evotest"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

var ctx = context.Background()

func message(fromMe bool, msg any) map[string]any {
	return map[string]any{
		"Info": map[string]any{
			"Chat": "5511988887777@s.whatsapp.net", "Sender": "5511988887777@s.whatsapp.net", "PushName": "Bia",
			"ID": "MSG1", "IsFromMe": fromMe, "IsGroup": false, "Timestamp": "2026-12-04T15:00:00Z", "Type": "text",
		},
		"Message": msg,
	}
}

func TestEvent(t *testing.T) {
	for _, tt := range []struct {
		event      string
		data       any
		kind, text string
	}{
		{"Message", message(false, map[string]any{"conversation": "oi"}), "message", "oi"},
		{"Message", message(true, map[string]any{"extendedTextMessage": map[string]any{"text": "do celular"}}), "sent", "do celular"},
		{"Message", message(false, map[string]any{"imageMessage": map[string]any{"caption": "foto", "mimetype": "image/jpeg"}}), "message", "foto"},
		{"SendMessage", map[string]any{"Info": map[string]any{"ID": "X"}}, "sent", ""},
		{"Receipt", map[string]any{"Type": "read"}, "read", ""},
		{"CallOffer", map[string]any{"CallID": "c"}, "call", ""},
		{"Disconnected", nil, "connection", ""},
		{"QRCode", map[string]any{"qrcode": "data:"}, "", ""},
		{"Unknown", nil, "", ""},
	} {
		data, _ := json.Marshal(tt.data)
		kind, context := Event("zap", tt.event, data)
		if kind != tt.kind {
			t.Errorf("%s: kind %q, want %q", tt.event, kind, tt.kind)
		}
		if kind == "" {
			continue
		}
		var got struct {
			Event, Text, Chat, From, Name, ID string
			Message                           json.RawMessage
			Data                              json.RawMessage
		}
		if err := json.Unmarshal([]byte(context), &got); err != nil || got.Event != tt.event || got.Text != tt.text {
			t.Errorf("%s: context %s (%v)", tt.event, context, err)
		}
		if tt.event == "Message" && (got.Chat == "" || got.Name != "Bia" || got.ID != "MSG1" || len(got.Message) == 0) {
			t.Errorf("message context = %s", context)
		}
	}
	huge, _ := json.Marshal(message(false, map[string]any{"conversation": "oi", "pad": strings.Repeat("x ", MaxContext/2)}))
	if kind, context := Event("zap", "Message", huge); kind != "message" || !strings.Contains(context, `"chat":"5511988887777@s.whatsapp.net"`) ||
		!strings.Contains(context, `"reply":"To answer`) || !strings.Contains(context, "it left out message") || len(context) > 2000 {
		t.Errorf("a big message: %s", context)
	}
	big, _ := json.Marshal(map[string]any{"Data": strings.Repeat("x ", MaxContext/2)})
	if kind, context := Event("zap", "HistorySync", big); kind != "history" || !strings.Contains(context, `"cut":true`) || len(context) > 1000 {
		t.Errorf("big: %s, %.300s", kind, context)
	}
}

// An event leaves out what only WhatsApp's apps use, which an agent would
// read for nothing: keys, hashes, thumbnails. What matters stays.
func TestLean(t *testing.T) {
	blob := strings.Repeat("QUJD", 300)
	video := message(false, map[string]any{
		"messageContextInfo": map[string]any{"messageSecret": "c2VjcmV0", "deviceListMetadata": map[string]any{"senderKeyHash": "aGFzaA=="}},
		"videoMessage": map[string]any{
			"URL": "https://mmg.whatsapp.net/v/x.enc", "directPath": "/v/x.enc", "mediaKey": "a2V5", "mediaKeyTimestamp": 1796437438,
			"fileSHA256": "c2hh", "fileEncSHA256": "ZW5j", "streamingSidecar": blob, "jpegThumbnail": blob, "unknownBlob": blob,
			"caption": "olha isso", "mimetype": "video/mp4", "seconds": 45, "height": 850, "width": 478, "fileLength": 11061267,
			"contextInfo": map[string]any{
				"stanzaID": "QUOTED1", "participant": "5511977776666@s.whatsapp.net",
				"quotedMessage": map[string]any{"imageMessage": map[string]any{"caption": "a foto de antes", "jpegThumbnail": blob, "mediaKey": "a2V5"}},
			},
		},
	})
	video["Info"].(map[string]any)["SenderAlt"] = "101953933730007@lid"
	video["Info"].(map[string]any)["MsgBotInfo"] = map[string]any{"EditType": ""}
	data, _ := json.Marshal(video)
	kind, context := Event("zap", "Message", data)
	for _, gone := range []string{"mediaKey", "SHA256", "Sidecar", "humbnail", "mmg.whatsapp.net", "messageSecret", "QUJDQUJD", `"info"`, "MsgBotInfo"} {
		if strings.Contains(context, gone) {
			t.Errorf("the event still has %s", gone)
		}
	}
	for _, kept := range []string{
		`"text":"olha isso"`, `"from_alt":"101953933730007@lid"`, `"seconds":45`, `"mimetype":"video/mp4"`, `"fileLength":11061267`,
		`"quoted":{"from":"5511977776666@s.whatsapp.net","id":"QUOTED1","text":"a foto de antes"}`,
		`"unknownBlob":"(1200 characters of data left out)"`, `"chat":"5511988887777@s.whatsapp.net"`,
	} {
		if !strings.Contains(context, kept) {
			t.Errorf("the event lacks %s", kept)
		}
	}
	if kind != "message" || len(context) > 1500 {
		t.Errorf("%s, %d bytes: %s", kind, len(context), context)
	}

	// The HD version of a video comes apart, inside a child message: the
	// event says what it is and of which message.
	child, _ := json.Marshal(message(false, map[string]any{
		"associatedChildMessage": map[string]any{"message": map[string]any{"videoMessage": map[string]any{"caption": "olha isso", "height": 1280, "mediaKey": "a2V5"}}},
		"messageContextInfo":     map[string]any{"messageAssociation": map[string]any{"associationType": 5, "parentMessageKey": map[string]any{"ID": "SD1"}}},
	}))
	if _, context := Event("zap", "Message", child); !strings.Contains(context, `"part_of":"SD1"`) || !strings.Contains(context, `"text":"olha isso"`) ||
		!strings.Contains(context, `"note":"This is the HD version of the video in message SD1`) || strings.Contains(context, "mediaKey") {
		t.Errorf("the HD version: %s", context)
	}

	// A message whose media wasn't kept stays whole, to fetch it again with.
	_, fields := Parse("zap", "Message", data)
	fields["file_error"] = "downloading the media: timeout"
	Lean(fields)
	if whole := Context("Message", len(data), fields); !strings.Contains(whole, `"mediaKey":"a2V5"`) || !strings.Contains(whole, "mmg.whatsapp.net") {
		t.Errorf("without its media, the message lost how to fetch it: %.300s", whole)
	}
	// Other events lose the noise too, and nothing else.
	if _, context := Event("zap", "Receipt", []byte(`{"Type":"read","MessageIDs":["A","B"],"jpegThumbnail":"eA=="}`)); context != `{"data":{"MessageIDs":["A","B"],"Type":"read"},"event":"Receipt"}` {
		t.Errorf("receipt: %s", context)
	}
}

// Two servers at once, each an integration with its numbers: each number
// hears and sends on its own server, also when the instances there have the
// same id.
func TestTwoServers(t *testing.T) {
	pool := dbtest.New(t)
	q := db.New(pool)
	one, two := evotest.New(t), evotest.New(t)
	a, b := one.Add("zap", "MESSAGE", ""), two.Add("zap", "MESSAGE", "")
	for _, s := range []struct {
		integration, number string
		evo                 *evotest.Server
		in                  evotest.Instance
	}{{"one", "loja", one, a}, {"two", "suporte", two, b}} {
		if _, err := q.CreateIntegration(ctx, db.CreateIntegrationParams{Slug: s.integration, Kind: "evolution", Name: s.integration, Url: s.evo.URL, ApiKey: evotest.Key}); err != nil {
			t.Fatal(err)
		}
		if _, err := q.CreateWhatsapp(ctx, db.CreateWhatsappParams{Slug: s.number, Name: s.number, Integration: s.integration, InstanceID: s.in.ID, Token: s.in.Token, Kinds: []string{"message"}}); err != nil {
			t.Fatal(err)
		}
	}
	run, stop := context.WithCancel(ctx)
	done := make(chan error)
	go func() { done <- (&Runner{Pool: pool}).Run(run) }()
	defer func() {
		stop()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	wait, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	one.WaitSocket(t, wait)
	two.WaitSocket(t, wait)
	one.Send(t, a, "Message", message(false, map[string]any{"conversation": "na loja"}))
	two.Send(t, b, "Message", message(false, map[string]any{"conversation": "no suporte"}))
	var events []db.EventFeed
	for wait.Err() == nil {
		var err error
		if events, err = q.ListEvents(ctx, db.ListEventsParams{EventTypes: []string{"whatsapp.*"}, MaxEvents: 10}); err != nil {
			t.Fatal(err)
		}
		if len(events) >= 2 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	got := map[string]string{}
	for _, e := range events {
		got[e.EventType] = e.Context
	}
	if len(events) != 2 || !strings.Contains(got["whatsapp.loja.message"], "na loja") || !strings.Contains(got["whatsapp.suporte.message"], "no suporte") {
		t.Fatalf("events = %+v", events)
	}

	// An answer of the second number goes out by the second server.
	id, err := q.CreateEvent(ctx, db.CreateEventParams{EventType: "whatsapp.suporte.send", Source: "agent:wolf", Context: `{"to": "5511977776666", "text": "oi"}`})
	if err != nil {
		t.Fatal(err)
	}
	sent := func(s *evotest.Server) bool {
		return slices.ContainsFunc(s.Calls(), func(c evotest.Call) bool { return c.Path == "/send/text" })
	}
	for wait.Err() == nil && !sent(two) {
		time.Sleep(50 * time.Millisecond)
	}
	if !sent(two) || sent(one) {
		e, _ := q.GetEvent(ctx, id)
		t.Fatalf("sent by the second %v, by the first %v: %s", sent(two), sent(one), e.Deliveries)
	}
}

// The runner listens to the enabled numbers on the server's broadcast
// WebSocket, makes their instances send what they want without losing what
// they had, and turns the events of the kinds each chose into Nexus events.
func TestRunner(t *testing.T) {
	pool := dbtest.New(t)
	q := db.New(pool)
	evo := evotest.New(t)
	oraculo := evo.Add("oraculo", "MESSAGE", "https://other.example/hook")
	other := evo.Add("lollerie", "MESSAGE", "")
	if _, err := q.CreateIntegration(ctx, db.CreateIntegrationParams{Slug: "evo", Kind: "evolution", Name: "Evo", Url: evo.URL, ApiKey: evotest.Key}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateWhatsapp(ctx, db.CreateWhatsappParams{Slug: "zap", Name: "Zap", Integration: "evo", InstanceID: oraculo.ID, Token: oraculo.Token, Kinds: []string{"message", "connection"}}); err != nil {
		t.Fatal(err)
	}

	run, stop := context.WithCancel(ctx)
	done := make(chan error)
	go func() { done <- (&Runner{Pool: pool}).Run(run) }()
	defer func() {
		stop()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	wait, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	evo.WaitSocket(t, wait)
	for wait.Err() == nil && evo.Get("oraculo").WebSocketEnable == "" {
		time.Sleep(20 * time.Millisecond)
	}
	if i := evo.Get("oraculo"); i.Events != "MESSAGE,CONNECTION" || i.Webhook != "https://other.example/hook" || i.WebSocketEnable != "enabled" {
		t.Errorf("oraculo = %+v", i)
	}
	if i := evo.Get("lollerie"); i.WebSocketEnable != "" {
		t.Errorf("another instance changed: %+v", i)
	}

	evo.Send(t, other, "Message", message(false, map[string]any{"conversation": "not ours"}))
	evo.Send(t, oraculo, "Receipt", map[string]any{"Type": "read"}) // not a kind it chose
	evo.Send(t, oraculo, "Message", message(false, map[string]any{"conversation": "oi, Nexus"}))
	evo.Send(t, oraculo, "Disconnected", map[string]any{})

	var events []db.EventFeed
	var err error
	for wait.Err() == nil {
		events, err = q.ListEvents(ctx, db.ListEventsParams{EventTypes: []string{"whatsapp.*"}, MaxEvents: 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(events) >= 2 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(events) != 2 || events[1].EventType != "whatsapp.zap.message" || events[0].EventType != "whatsapp.zap.connection" ||
		events[1].Source != "whatsapp:zap" || !strings.Contains(events[1].Context, `"text":"oi, Nexus"`) ||
		strings.Contains(events[1].Context+events[0].Context, "token-") {
		t.Fatalf("events = %+v", events)
	}
	for wait.Err() == nil {
		w, err := q.GetWhatsapp(ctx, "zap")
		if err != nil {
			t.Fatal(err)
		}
		if w.Listening && !w.Connected && w.Phone == "5541999990000" && w.LastEventAt != nil && w.LastError == "" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if wait.Err() != nil {
		w, _ := q.GetWhatsapp(ctx, "zap")
		t.Fatalf("number = %+v", w)
	}

	// An answer, whatsapp.zap.send, goes to the chat of the message.
	if !strings.Contains(events[1].Context, `"reply":"To answer in this chat, emit whatsapp.zap.send`) {
		t.Errorf("message without reply: %s", events[1].Context)
	}
	answer := func(context string, parents ...string) string {
		t.Helper()
		id, err := q.CreateEvent(ctx, db.CreateEventParams{EventType: "whatsapp.zap.send", Source: "agent:wolf", Context: context, ParentIds: parents})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	// The agent that answers: it is told of what doesn't go.
	if _, err := q.CreateAgent(ctx, db.CreateAgentParams{Slug: "wolf", Name: "Wolf", Prompt: "x", EngineSlug: dbtest.Engine(t, q, "m", "low")}); err != nil {
		t.Fatal(err)
	}
	reply := answer("Oi, Bia!", events[1].ID)
	direct := answer(`{"to": "5511977776666", "text": "aviso"}`)
	lost := answer("para quem?")
	// An answer that comes later, after the result of a command that the
	// message started, still goes to the chat of the message.
	result, err := q.CreateEvent(ctx, db.CreateEventParams{
		EventType: "ssh.hermes.result", Source: "ssh:hermes", Context: "{}", ParentIds: []string{events[1].ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	later := answer("Ficou pronto!", result)
	deliveryOf := func(id string) (status, reason string) {
		e, err := q.GetEvent(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		var d map[string]struct{ Status, Reason string }
		json.Unmarshal(e.Deliveries, &d)
		return d["whatsapp:zap"].Status, d["whatsapp:zap"].Reason
	}
	for wait.Err() == nil {
		a, _ := deliveryOf(reply)
		b, _ := deliveryOf(direct)
		_, c := deliveryOf(lost)
		d, _ := deliveryOf(later)
		if a == "done" && b == "done" && c != "" && d == "done" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	var sends []string
	for _, c := range evo.Calls() {
		if c.Path == "/send/text" {
			if c.Key != oraculo.Token {
				t.Errorf("sent with key %q", c.Key)
			}
			sends = append(sends, c.Body)
		}
	}
	_, reason := deliveryOf(reply)
	status, why := deliveryOf(lost)
	all := strings.Join(sends, "\n")
	if len(sends) != 3 || !strings.Contains(all, `"number":"5511988887777@s.whatsapp.net","text":"Oi, Bia!"`) ||
		!strings.Contains(all, `"number":"5511977776666","text":"aviso"`) ||
		!strings.Contains(all, `"number":"5511988887777@s.whatsapp.net","text":"Ficou pronto!"`) ||
		reason != "sent to 5511988887777@s.whatsapp.net, as SENT1" {
		t.Errorf("sends = %v, reason = %q", sends, reason)
	}
	// What can never go isn't tried again: it waits for a person, and the
	// agent that asked for it is told, since it took the event for a message sent.
	if status != "pending" || !strings.Contains(why, "answers no message") {
		t.Errorf("lost = %s %q", status, why)
	}
	told, err := q.ListEvents(ctx, db.ListEventsParams{MaxEvents: 50})
	if err != nil {
		t.Fatal(err)
	}
	var notice *db.EventFeed
	for i, e := range told {
		if e.EventType == "whatsapp.zap.send_failed" {
			notice = &told[i]
		}
	}
	if notice == nil || notice.Source != "nexus" || !slices.Equal(notice.ParentIds, []string{lost}) ||
		!strings.Contains(notice.Context, "was NOT sent") || !strings.Contains(notice.Context, "answers no message") ||
		!strings.Contains(notice.Context, "para quem?") || !strings.Contains(string(notice.Deliveries), `"wolf"`) {
		t.Errorf("notice = %+v", notice)
	}

	// Turned off, Nexus stops listening, and leaves the instance as it is.
	if _, err := q.UpdateWhatsapp(ctx, db.UpdateWhatsappParams{Slug: "zap", Name: "Zap", Kinds: []string{"message"}, Enabled: new(false)}); err != nil {
		t.Fatal(err)
	}
	for wait.Err() == nil {
		if w, _ := q.GetWhatsapp(ctx, "zap"); !w.Listening {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if wait.Err() != nil {
		t.Error("still listening after it was turned off")
	}
	if i := evo.Get("oraculo"); i.WebSocketEnable != "enabled" || i.Webhook == "" {
		t.Errorf("oraculo = %+v", i)
	}
}

func TestEnsure(t *testing.T) {
	evo := evotest.New(t)
	e := Evolution{URL: evo.URL, Key: evotest.Key}
	all := evo.Add("all", "ALL", "")
	if changed, err := e.Ensure(ctx, Instance(all), Categories([]string{"call"})); err != nil || !changed {
		t.Errorf("ALL without the WebSocket: %v, %v", changed, err) // the WebSocket is off
	}
	all = evo.Get("all")
	if changed, err := e.Ensure(ctx, Instance(all), Categories([]string{"call", "presence"})); err != nil || changed || all.Events != "ALL" {
		t.Errorf("ALL: %v, %v, %+v", changed, err, all)
	}
	if got := Categories([]string{"sent", "message", "profile"}); strings.Join(got, ",") != "SEND_MESSAGE,MESSAGE,PICTURE,USER_ABOUT" {
		t.Errorf("categories = %v", got)
	}
}

// Media that arrives is kept in the files, and audio is transcribed by a
// provider that transcribes.
func TestMedia(t *testing.T) {
	pool := dbtest.New(t)
	q := db.New(pool)
	evo := evotest.New(t)
	zap := evo.Add("zap", "MESSAGE", "")
	transcriber := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f, h, err := r.FormFile("file")
		if err != nil || r.URL.Path != "/audio/transcriptions" || r.FormValue("model") != "whisper-large-v3-turbo" || r.Header.Get("Authorization") != "Bearer gk" {
			http.Error(w, "bad request", 400)
			return
		}
		b, _ := io.ReadAll(f)
		fmt.Fprintf(w, `{"text":" olá, %s, %d bytes "}`, h.Filename, len(b))
	}))
	defer transcriber.Close()
	provider.Kinds["testgroq"] = provider.Kind{Name: "Test", BaseURL: transcriber.URL, Transcribes: true}
	defer delete(provider.Kinds, "testgroq")

	store := &files.Memory{}
	r := &Runner{Pool: pool, Files: store}
	e := Evolution{URL: evo.URL, Key: evotest.Key}
	w := db.Whatsapp{Slug: "zap", InstanceID: zap.ID, Token: zap.Token}
	media := func(part string, content map[string]any) map[string]any {
		fields := map[string]any{"id": "M-1/x"}
		msg, _ := json.Marshal(map[string]any{part: content})
		fields["message"] = json.RawMessage(msg)
		r.media(ctx, q, e, w, fields, "")
		return fields
	}

	audio := media("audioMessage", map[string]any{"mimetype": "audio/ogg; codecs=opus"})
	if audio["transcript_error"] != "no provider transcribes audio: add one of the kind Groq" || audio["file_type"] != "audio/ogg" {
		t.Errorf("audio without a transcriber = %v", audio)
	}
	key := "gk"
	if err := q.CreateProvider(ctx, db.CreateProviderParams{Slug: "groq", Kind: "testgroq", Name: "Groq", ApiKey: &key}); err != nil {
		t.Fatal(err)
	}
	audio = media("audioMessage", map[string]any{"mimetype": "audio/ogg; codecs=opus"})
	path, _ := audio["file"].(string)
	if !strings.HasPrefix(path, "files/whatsapp/zap/") || !strings.HasSuffix(path, "/M-1x.ogg") || audio["transcript"] != "olá, M-1x.ogg, 12 bytes" {
		t.Errorf("audio = %v", audio)
	}
	if f, err := store.Get(ctx, path); err != nil || string(f.Content) != "OggS a voice" || f.Type != "audio/ogg" || f.Author != "whatsapp:zap" {
		t.Errorf("kept = %+v, %v", f, err)
	}

	image := media("imageMessage", map[string]any{"caption": "foto"})
	doc := media("documentMessage", map[string]any{"fileName": "Nota Fiscal.PDF"})
	if image["file_type"] != "image/jpeg" || !strings.HasSuffix(image["file"].(string), ".jpg") || image["file_note"] != "See it with fs_see, or ask about it with fs_look." ||
		!strings.Contains(doc["file_error"].(string), "invalid media type") {
		t.Errorf("image = %v, doc = %v", image, doc)
	}
	if text := media("conversation", map[string]any{}); len(text) != 2 {
		t.Errorf("a text has no media: %v", text)
	}
	// The HD version of a video and the photos of an album come inside
	// another message: their media is fetched from there.
	hd := media("associatedChildMessage", map[string]any{"message": map[string]any{"imageMessage": map[string]any{"caption": "em HD"}}})
	calls := evo.Calls()
	if hd["file_type"] != "image/jpeg" || !strings.HasPrefix(calls[len(calls)-1].Body, `{"message":{"imageMessage":`) {
		t.Errorf("a child message = %v, asked with %.80s", hd, calls[len(calls)-1].Body)
	}
	// Evolution Go may put the media in the message: it is taken from there,
	// and kept out of the event.
	data := message(false, map[string]any{
		"imageMessage": map[string]any{"mimetype": "image/png", "caption": "olha"},
		"base64":       base64.StdEncoding.EncodeToString([]byte("\x89PNG inline")),
	})
	raw, _ := json.Marshal(data)
	kind, fields := Parse("zap", "Message", raw)
	before := len(evo.Calls())
	var m struct{ Message json.RawMessage }
	json.Unmarshal(raw, &m)
	_, inlined := inline(m.Message)
	r.media(ctx, q, e, w, fields, inlined)
	context := Context("Message", len(raw), fields)
	f, err := store.Get(ctx, fields["file"].(string))
	if kind != "message" || strings.Contains(context, "base64") || err != nil || string(f.Content) != "\x89PNG inline" ||
		f.Type != "image/png" || len(evo.Calls()) != before || fields["text"] != "olha" {
		t.Errorf("inline: %s, %s, %+v, %v, %d calls", kind, context, f, err, len(evo.Calls())-before)
	}

	if got := extension("application/pdf", "Nota Fiscal.PDF"); got != "pdf" {
		t.Errorf("extension = %q", got)
	}
}

// An event whatsapp.<slug>.send may send a file of the files, or one at a
// URL, as a photo, video, audio or document.
func TestSendMedia(t *testing.T) {
	pool := dbtest.New(t)
	q := db.New(pool)
	evo := evotest.New(t)
	zap := evo.Add("zap", "MESSAGE", "")
	if _, err := q.CreateIntegration(ctx, db.CreateIntegrationParams{Slug: "evo", Kind: "evolution", Name: "Evo", Url: evo.URL, ApiKey: evotest.Key}); err != nil {
		t.Fatal(err)
	}
	store := &files.Memory{}
	video := strings.Repeat("v", files.MaxMedia+5) // more than is read whole: it goes as it comes
	store.Put(ctx, "files/corte.mp4", files.File{Content: []byte(video), Type: "video/mp4"})
	store.Put(ctx, "files/nota.pdf", files.File{Content: []byte("%PDF-1.4 nota")})
	r := &Runner{Pool: pool, Files: store}
	send := func(context string) (string, error) {
		return r.send(ctx, q, db.DueWhatsappSendsRow{EventID: "e1", Context: context, Slug: "zap", Token: zap.Token, Url: evo.URL, ApiKey: evotest.Key})
	}

	reason, err := send(`{"to": "5511977776666", "file": "files/corte.mp4", "caption": "cortado"}`)
	calls := evo.Calls()
	c := calls[len(calls)-1]
	if err != nil || reason != "sent to 5511977776666, as SENT2" || c.Path != "/send/media" || c.Key != zap.Token ||
		!strings.Contains(c.Body, "name=\"type\"\r\n\r\nvideo\r\n") || !strings.Contains(c.Body, "name=\"caption\"\r\n\r\ncortado\r\n") ||
		!strings.Contains(c.Body, video) {
		t.Errorf("video: %q, %v, %s %.300q", reason, err, c.Path, c.Body)
	}
	if c.Length != int64(len(c.Body)) { // a proxy like Cloudflare may hold a body sent in chunks
		t.Errorf("video went with length %d, not %d", c.Length, len(c.Body))
	}
	if _, err := send(`{"to": "5511977776666", "file": "files/nota.pdf", "text": "sua nota"}`); err != nil {
		t.Fatal(err)
	}
	c = evo.Calls()[len(evo.Calls())-1]
	if !strings.Contains(c.Body, "name=\"type\"\r\n\r\ndocument\r\n") || !strings.Contains(c.Body, "name=\"caption\"\r\n\r\nsua nota\r\n") ||
		!strings.Contains(c.Body, "filename=\"nota.pdf\"") {
		t.Errorf("document: %.500q", c.Body)
	}
	if _, err := send(`{"to": "5511977776666", "url": "https://example.com/a/foto.JPG?x=1", "caption": "olha"}`); err != nil {
		t.Fatal(err)
	}
	c = evo.Calls()[len(evo.Calls())-1]
	if c.Body != `{"caption":"olha","filename":"foto.JPG","number":"5511977776666","type":"image","url":"https://example.com/a/foto.JPG?x=1"}` {
		t.Errorf("url: %s", c.Body)
	}
	for context, want := range map[string]string{
		`{"to": "1", "file": "files/none.png"}`:                  "there is no such file",
		`{"to": "1", "file": "files/nota.pdf", "type": "gif"}`:   "type is one of image, video, audio, document",
		`{"to": "1", "url": "ftp://x/y.png"}`:                    "url starts with",
		`{"to": "1", "file": "a.png", "url": "https://x/y.png"}`: "not both",
	} {
		if _, err := send(context); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", context, err)
		}
	}
}

// When Evolution Go takes a message and doesn't answer in time, Nexus can't
// tell whether it went: it doesn't try it again, so it doesn't go twice,
// and says so to the agent.
func TestSendUnsure(t *testing.T) {
	pool := dbtest.New(t)
	q := db.New(pool)
	calls := 0
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(524)
		io.WriteString(w, "error code: 524")
	}))
	defer slow.Close()
	r := &Runner{Pool: pool, Files: &files.Memory{}}
	d := db.DueWhatsappSendsRow{EventID: "e1", Context: `{"to": "5511977776666", "text": "oi"}`, Slug: "zap", Url: slow.URL, Source: "agent:wolf"}
	_, err := r.send(ctx, q, d)
	var u Unsure
	if !errors.As(err, &u) || !strings.Contains(err.Error(), "may still send it") || calls != 1 {
		t.Errorf("524: %v after %d calls", err, calls)
	}
	if text := gaveUpText(d, err, d.Context); !strings.Contains(text, "may or may not have been sent") || strings.Contains(text, "whatsapp.zap.sent") {
		t.Errorf("told, by a number that doesn't tell what it sent: %s", text)
	}
	tells := d
	tells.Kinds = []string{"message", "sent"}
	if text := gaveUpText(tells, err, d.Context); !strings.Contains(text, "an event whatsapp.zap.sent with it comes") {
		t.Errorf("told: %s", text)
	}
	if text := gaveUpText(d, Mistake("no"), d.Context); !strings.Contains(text, "was NOT sent") {
		t.Errorf("told: %s", text)
	}
	// Nexus stopping to wait is as unsure; a server that refuses isn't.
	timedOut := &url.Error{Op: "Post", URL: slow.URL, Err: context.DeadlineExceeded}
	if !errors.As(sendFailed(timedOut), &u) || errors.As(sendFailed(errors.New("connection refused")), &u) {
		t.Error("unsure about the wrong failures")
	}
	if unsure(502, nil) || !unsure(504, nil) {
		t.Error("502 is a server down, 504 a server late")
	}
}

// The media of a message that arrived and wasn't kept is fetched again by
// its event: the HD version of a video that an older Nexus left out.
func TestRefetch(t *testing.T) {
	pool := dbtest.New(t)
	q := db.New(pool)
	evo := evotest.New(t)
	zap := evo.Add("zap", "MESSAGE", "")
	if _, err := q.CreateIntegration(ctx, db.CreateIntegrationParams{Slug: "evo", Kind: "evolution", Name: "Evo", Url: evo.URL, ApiKey: evotest.Key}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateWhatsapp(ctx, db.CreateWhatsappParams{Slug: "zap", Name: "Zap", Integration: "evo", InstanceID: zap.ID, Token: zap.Token, Kinds: []string{"message"}}); err != nil {
		t.Fatal(err)
	}
	store := &files.Memory{}
	r := &Runner{Pool: pool, Files: store}
	event := func(source string, message map[string]any) string {
		context, _ := json.Marshal(map[string]any{"event": "Message", "id": "HD-1", "chat": "5511@s.whatsapp.net", "info": map[string]any{"ID": "HD-1"}, "message": message})
		id, err := q.CreateEvent(ctx, db.CreateEventParams{EventType: "whatsapp.zap.message", Source: source, Context: string(context)})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	child := func(part string) map[string]any {
		return map[string]any{
			"associatedChildMessage": map[string]any{"message": map[string]any{part: map[string]any{"mimetype": "image/jpeg", "mediaKey": "a-key", "caption": "em HD"}}},
			"messageContextInfo":     map[string]any{"messageAssociation": map[string]any{"associationType": 5, "parentMessageKey": map[string]any{"ID": "P-1"}}},
		}
	}

	id := event("whatsapp:zap", child("imageMessage"))
	about, err := r.Refetch(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	path, _ := about["file"].(string)
	if !strings.HasPrefix(path, "files/whatsapp/zap/") || !strings.HasSuffix(path, "/HD-1.jpg") || about["file_type"] != "image/jpeg" ||
		about["part_of"] != "P-1" || !strings.Contains(fmt.Sprint(about["note"]), "HD version") {
		t.Errorf("about = %v", about)
	}
	if f, err := store.Get(ctx, path); err != nil || f.Type != "image/jpeg" || f.Author != "whatsapp:zap" {
		t.Errorf("kept = %+v, %v", f, err)
	}
	got, err := q.GetEvent(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"file":"` + path + `"`, `"part_of":"P-1"`, `"caption":"em HD"`, `"chat":"5511@s.whatsapp.net"`, `"id":"HD-1"`} {
		if !strings.Contains(got.Context, want) {
			t.Errorf("the event has no %s: %s", want, got.Context)
		}
	}
	if strings.Contains(got.Context, "a-key") {
		t.Errorf("the event kept the noise of the message: %s", got.Context)
	}

	// An event that has its file is left as it is, and nothing is fetched.
	calls := len(evo.Calls())
	again, err := r.Refetch(ctx, id)
	if b, _ := json.Marshal(again); err != nil || !strings.Contains(string(b), `"file":"`+path+`"`) || len(evo.Calls()) != calls {
		t.Errorf("again = %s, %v, with %d calls more", b, err, len(evo.Calls())-calls)
	}

	// What can't be fetched says why, and its event stays whole to try again.
	id = event("whatsapp:zap", child("documentMessage"))
	if _, err := r.Refetch(ctx, id); !errors.Is(err, ErrMedia) || !strings.Contains(err.Error(), "invalid media type") {
		t.Errorf("a media that fails: %v", err)
	}
	if got, _ := q.GetEvent(ctx, id); !strings.Contains(got.Context, "a-key") || strings.Contains(got.Context, "file") {
		t.Errorf("the event changed: %s", got.Context)
	}
	var mistake Mistake
	for name, id := range map[string]string{
		"of another source": event("user", child("imageMessage")),
		"with no media":     event("whatsapp:zap", map[string]any{"conversation": "oi"}),
	} {
		if _, err := r.Refetch(ctx, id); !errors.As(err, &mistake) {
			t.Errorf("an event %s: %v", name, err)
		}
	}
	if _, err := r.Refetch(ctx, "none"); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("no event: %v", err)
	}
}
