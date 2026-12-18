package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// anthropicServer answers each request with the next reply, and keeps what
// it was sent.
type anthropicServer struct {
	mu      sync.Mutex
	replies []string
	bodies  []map[string]json.RawMessage
	headers []http.Header
}

func (s *anthropicServer) start(t *testing.T) *Anthropic {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		key := r.Header.Get("X-Api-Key")
		if key == "" {
			key = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		}
		if id, ok := strings.CutPrefix(r.URL.Path, "/v1/models/"); ok {
			if id == "claude-haiku-4-5" {
				w.WriteHeader(http.StatusNotFound)
				io.WriteString(w, `{"type":"error","error":{"type":"not_found_error","message":"no such model"}}`)
				return
			}
			io.WriteString(w, `{"id":"`+id+`","type":"model","display_name":"A model","max_input_tokens":1000000,"max_tokens":128000}`)
			return
		}
		if r.URL.Path == "/v1/models" {
			io.WriteString(w, `{"data":[{"id":"claude-opus-5-5","display_name":"Claude Opus 5.5","lifecycle":"active"},
				{"id":"claude-old","display_name":"Old","lifecycle":"retired"}],"has_more":false}`)
			return
		}
		if key != "sk-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"type":"error","error":{"type":"authentication_error","message":"bad key `+key+`"}}`)
			return
		}
		var body map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		s.bodies = append(s.bodies, body)
		s.headers = append(s.headers, r.Header.Clone())
		reply := s.replies[0]
		s.replies = s.replies[1:]
		if string(body["stream"]) != "true" {
			t.Errorf("the request asks for no stream: %s", body["stream"])
		}
		if strings.Contains(reply, `"type":"error"`) {
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, reply)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(t, reply))
	}))
	t.Cleanup(srv.Close)
	return &Anthropic{BaseURL: srv.URL, APIKey: "sk-secret"}
}

// sse is a message as the API streams it: its start, each block in pieces,
// and its end, where the reason it stopped comes.
func sse(t *testing.T, message string) string {
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(message), &m); err != nil {
		t.Fatal(err)
	}
	var blocks []map[string]json.RawMessage
	json.Unmarshal(m["content"], &blocks)
	delta := map[string]json.RawMessage{"stop_reason": m["stop_reason"], "stop_sequence": json.RawMessage("null")}
	if m["stop_details"] != nil {
		delta["stop_details"] = m["stop_details"]
	}
	usage := m["usage"]
	m["content"], m["stop_reason"], m["usage"] = json.RawMessage("[]"), json.RawMessage("null"), json.RawMessage(`{"input_tokens":0,"output_tokens":0}`)
	delete(m, "stop_details")
	var b strings.Builder
	event := func(kind string, fields map[string]any) {
		fields["type"] = kind
		b.WriteString("event: " + kind + "\ndata: " + string(JSON(fields)) + "\n\n")
	}
	event("message_start", map[string]any{"message": m})
	for i, block := range blocks {
		var deltas []map[string]any
		piece := func(kind, field string, value string) {
			half := len(value) / 2
			for _, part := range []string{value[:half], value[half:]} {
				deltas = append(deltas, map[string]any{"type": kind, field: part})
			}
		}
		var text string
		switch string(block["type"]) {
		case `"text"`:
			json.Unmarshal(block["text"], &text)
			block["text"] = json.RawMessage(`""`)
			piece("text_delta", "text", text)
		case `"tool_use"`:
			piece("input_json_delta", "partial_json", string(block["input"]))
			block["input"] = json.RawMessage(`{}`)
		case `"thinking"`:
			json.Unmarshal(block["signature"], &text)
			block["signature"] = json.RawMessage(`""`)
			deltas = append(deltas, map[string]any{"type": "signature_delta", "signature": text})
		}
		event("content_block_start", map[string]any{"index": i, "content_block": block})
		for _, d := range deltas {
			event("content_block_delta", map[string]any{"index": i, "delta": d})
		}
		event("content_block_stop", map[string]any{"index": i})
	}
	event("message_delta", map[string]any{"delta": delta, "usage": usage})
	event("message_stop", map[string]any{})
	return b.String()
}

func message(content, stop string) string {
	return `{"id":"msg","type":"message","role":"assistant","model":"claude-opus-5-5","content":` + content +
		`,"stop_reason":"` + stop + `","stop_sequence":null,"usage":{"input_tokens":1,"output_tokens":1}}`
}

const anthropicTools = `[{"type":"function","function":{"name":"emit","description":"Create an event.","parameters":{"type":"object","properties":{"event_type":{"type":"string"},"context":{"type":"string"}},"required":["event_type","context"]}}},` +
	`{"type":"function","function":{"name":"ssh_list","description":"List servers.","parameters":{"type":"object","properties":{}}}}]`

func TestAnthropic(t *testing.T) {
	ctx := context.Background()
	thinking1 := `{"type":"thinking","thinking":"","signature":"sig1"}`
	thinking2 := `{"type":"thinking","thinking":"","signature":"sig2"}`
	s := &anthropicServer{replies: []string{
		message(`[`+thinking1+`,{"type":"tool_use","id":"tu_1","name":"emit","input":{"event_type":"chat","context":"oi"}}]`, "tool_use"),
		message(`[`+thinking2+`]`, "end_turn"),
		`{"id":"msg","type":"message","role":"assistant","model":"claude-opus-5-5","content":[],"stop_reason":"refusal",
			"stop_details":{"type":"refusal","category":"cyber","explanation":"Not this."},"stop_stop_sequence":null,"usage":{"input_tokens":1,"output_tokens":0}}`,
		message(`[{"type":"text","text":"hi"}]`, "end_turn"),
	}}
	c := s.start(t)

	messages := []json.RawMessage{System("You are ana."), User("hello")}
	req := Request{Model: "claude-opus-5-5", Effort: "low", Tools: json.RawMessage(anthropicTools), Messages: messages}
	reply, err := c.Chat(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(reply.ToolCalls) != 1 || reply.ToolCalls[0].ID != "tu_1" || reply.ToolCalls[0].Function.Name != "emit" ||
		reply.ToolCalls[0].Function.Arguments != `{"event_type":"chat","context":"oi"}` || reply.Content != "" {
		t.Errorf("reply = %+v", reply)
	}
	var stored struct{ Role string }
	if err := json.Unmarshal(reply.Raw, &stored); err != nil || stored.Role != "assistant" {
		t.Errorf("raw = %s", reply.Raw)
	}

	messages = append(messages, reply.Raw, ToolResult("tu_1", "ok, created event x"), User("more"))
	req.Messages = messages
	reply, err = c.Chat(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	last, err := NotEmpty(reply)
	if err != nil {
		t.Fatal(err)
	}
	messages = append(messages, last, User("again"))
	req.Messages = messages
	if _, err := c.Chat(ctx, req); err == nil || !strings.Contains(err.Error(), "refused (cyber): Not this.") {
		t.Errorf("refusal: %v", err)
	}

	first := s.bodies[0]
	for field, want := range map[string]string{
		"model":         `"claude-opus-5-5"`,
		"max_tokens":    `64000`,
		"system":        `[{"text":"You are ana.","type":"text"}]`,
		"output_config": `{"effort":"low"}`,
		"fallbacks":     `"default"`,
		"thinking":      `{"block_binding":{"prefix_mismatch_behavior":"drop_block"},"type":"adaptive"}`,
		"cache_control": `{"type":"ephemeral"}`,
		"messages":      `[{"content":[{"text":"hello","type":"text"}],"role":"user"}]`,
		"tools": `[{"input_schema":{"properties":{"context":{"type":"string"},"event_type":{"type":"string"}},"required":["event_type","context"],"type":"object"},"name":"emit","description":"Create an event."},` +
			`{"input_schema":{"properties":{},"type":"object"},"name":"ssh_list","description":"List servers."}]`,
	} {
		if got := compact(t, first[field]); got != compact(t, json.RawMessage(want)) {
			t.Errorf("%s = %s\nwant %s", field, got, want)
		}
	}
	if h := strings.Join(s.headers[0].Values("Anthropic-Beta"), ","); !strings.Contains(h, "server-side-fallback-2026-07-01") ||
		!strings.Contains(h, "thinking-binding-controls-2026-08-01") {
		t.Errorf("beta header %q", h)
	}

	// The model's message goes back as it came, thinking included, and the
	// tool results go with the next text, in one message.
	var second []json.RawMessage
	json.Unmarshal(s.bodies[1]["messages"], &second)
	if len(second) != 3 {
		t.Fatalf("second request: %s", s.bodies[1]["messages"])
	}
	wantAssistant := `{"content":[{"signature":"sig1","thinking":"","type":"thinking"},{"id":"tu_1","input":{"event_type":"chat","context":"oi"},"name":"emit","type":"tool_use"}],"role":"assistant"}`
	if got := compact(t, second[1]); got != compact(t, json.RawMessage(wantAssistant)) {
		t.Errorf("assistant = %s\nwant %s", got, wantAssistant)
	}
	wantUser := `{"content":[{"content":[{"text":"ok, created event x","type":"text"}],"is_error":false,"tool_use_id":"tu_1","type":"tool_result"},{"text":"more","type":"text"}],"role":"user"}`
	if got := compact(t, second[2]); got != compact(t, json.RawMessage(wantUser)) {
		t.Errorf("user = %s\nwant %s", got, wantUser)
	}
	var third []json.RawMessage
	json.Unmarshal(s.bodies[2]["messages"], &third)
	if len(third) != 5 || string(third[1]) != string(second[1]) || string(third[2]) != string(second[2]) {
		t.Fatalf("the history changed:\n%s\n%s", s.bodies[1]["messages"], s.bodies[2]["messages"])
	}
	wantEnd := `{"content":[{"signature":"sig2","thinking":"","type":"thinking"},{"text":"(end of turn)","type":"text"}],"role":"assistant"}`
	if got := compact(t, third[3]); got != compact(t, json.RawMessage(wantEnd)) {
		t.Errorf("end of turn = %s\nwant %s", got, wantEnd)
	}

	// Other models get no fallback, and older ones no setting for thinking.
	// One whose limit the server doesn't tell gets the plain one.
	reply, err = c.Chat(ctx, Request{Model: "claude-haiku-4-5", Messages: []json.RawMessage{User("hi")}})
	if err != nil || reply.Content != "hi" {
		t.Errorf("reply = %+v, %v", reply, err)
	}
	if b := s.bodies[3]; string(b["max_tokens"]) != "16000" || b["fallbacks"] != nil || b["output_config"] != nil || b["system"] != nil || b["thinking"] != nil || s.headers[3].Get("Anthropic-Beta") != "" {
		t.Errorf("haiku request: %v, beta %q", b, s.headers[3].Get("Anthropic-Beta"))
	}
}

func TestAnthropicModels(t *testing.T) {
	s := &anthropicServer{}
	c := s.start(t)
	models, err := c.Models(context.Background())
	if err != nil || len(models) != 1 || models[0] != (ModelInfo{"claude-opus-5-5", "Claude Opus 5.5"}) {
		t.Errorf("models = %+v, %v", models, err)
	}
}

func TestAnthropicHidesKey(t *testing.T) {
	s := &anthropicServer{}
	c := s.start(t)
	c.APIKey = "sk-wrong-key"
	_, err := c.Chat(context.Background(), Request{Model: "m", Messages: []json.RawMessage{User("hi")}})
	if err == nil || strings.Contains(err.Error(), "sk-wrong-key") || !strings.Contains(err.Error(), "[api key]") {
		t.Errorf("error = %v", err)
	}
}

// compact makes JSON comparable: no spaces, and keys in order.
func compact(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// Look's message, in the shape of chat completions, becomes Anthropic's
// image and document blocks.
func TestAnthropicLook(t *testing.T) {
	p, err := anthropicParams(Request{Model: "m", Messages: []json.RawMessage{
		Look("what is it?", "image/png", "a.png", []byte("png")),
		Look("and this?", "application/pdf", "b.pdf", []byte("pdf")),
	}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(p.Messages)
	got := string(b)
	for _, want := range []string{`"text":"what is it?"`, `"type":"image"`, `"media_type":"image/png"`, `"data":"cG5n"`, `"type":"document"`, `"data":"cGRm"`} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in %s", want, got)
		}
	}
}

// A session that came from another provider may have tool call ids that
// Anthropic refuses: they go as other ones, the same in the call and in its
// result, and those it takes stay.
func TestAnthropicCallIDs(t *testing.T) {
	p, err := anthropicParams(Request{Model: "m", Messages: []json.RawMessage{
		System("s"), User("hi"),
		json.RawMessage(`{"role":"assistant","content":"","tool_calls":[
			{"id":"functions.search:0","type":"function","function":{"name":"search","arguments":"{}"}},
			{"id":"call_1","type":"function","function":{"name":"search","arguments":"{}"}}]}`),
		ToolResult("functions.search:0", "a"), ToolResult("call_1", "b"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(p.Messages)
	if err != nil {
		t.Fatal(err)
	}
	var messages []struct {
		Content []struct {
			ID        string `json:"id"`
			ToolUseID string `json:"tool_use_id"`
		} `json:"content"`
	}
	if err := json.Unmarshal(b, &messages); err != nil || len(messages) != 3 {
		t.Fatalf("%v: %s", err, b)
	}
	calls, results := messages[1].Content, messages[2].Content
	if len(calls) != 2 || len(results) != 2 || calls[0].ID == "functions.search:0" || strings.ContainsAny(calls[0].ID, ".:") ||
		calls[0].ID != results[0].ToolUseID || calls[1].ID != "call_1" || results[1].ToolUseID != "call_1" {
		t.Errorf("ids: %s", b)
	}
}
