package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestChat(t *testing.T) {
	const message = `{"role":"assistant",  "reasoning_content":"a < b", "content":null,
		"tool_calls":[{"id":"c1","type":"function","function":{"name":"done","arguments":"{\"event_id\":7}"}}]}`
	var sent string
	var header http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %s", r.URL.Path)
		}
		b, _ := io.ReadAll(r.Body)
		sent, header = string(b), r.Header
		io.WriteString(w, `{"choices":[{"message":`+message+`}],"usage":{"prompt_tokens":120,"completion_tokens":7,"prompt_tokens_details":{"cached_tokens":100}}}`)
	}))
	defer srv.Close()

	c := &OpenAI{BaseURL: srv.URL + "/v1/", APIKey: "secret", Header: http.Header{"X-Opencode-Session": {"s1"}}}
	odd := json.RawMessage(`{ "role":"assistant",  "z":1, "content":"<b>" }`)
	got, err := c.Chat(context.Background(), Request{
		Model: "m1", Effort: "low", Tools: json.RawMessage(`[{"type":"function"}]`),
		Messages: []json.RawMessage{User("1 < 2 & 3"), odd},
	})
	if err != nil {
		t.Fatal(err)
	}

	want := `{"model":"m1","reasoning_effort":"low","tools":[{"type":"function"}],` +
		`"messages":[{"content":"1 < 2 & 3","role":"user"},` + string(odd) + `]}`
	if sent != want {
		t.Errorf("sent:\n%s\nwant:\n%s", sent, want)
	}
	if header.Get("Authorization") != "Bearer secret" || header.Get("User-Agent") != "nexus/0.1" || header.Get("x-opencode-session") != "s1" {
		t.Errorf("header = %v", header)
	}
	if string(got.Raw) != message {
		t.Errorf("raw message changed:\n%s", got.Raw)
	}
	if len(got.ToolCalls) != 1 || got.ToolCalls[0].ID != "c1" || got.ToolCalls[0].Function.Arguments != `{"event_id":7}` {
		t.Errorf("tool calls = %+v", got.ToolCalls)
	}
	if got.Usage != (Usage{In: 120, Out: 7, Cached: 100}) {
		t.Errorf("usage = %+v", got.Usage)
	}
}

func TestChatErrorHidesKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "bad key: secret-123", http.StatusUnauthorized)
	}))
	defer srv.Close()

	_, err := (&OpenAI{BaseURL: srv.URL, APIKey: "secret-123"}).Chat(context.Background(), Request{})
	if err == nil || !strings.Contains(err.Error(), "401") || strings.Contains(err.Error(), "secret-123") {
		t.Errorf("err = %v, want a 401 without the key", err)
	}
}

func TestEcho(t *testing.T) {
	messages := []json.RawMessage{System("x"), User("oi")}
	got, err := Echo{}.Chat(context.Background(), Request{Messages: messages})
	if err != nil || len(got.ToolCalls) != 1 || got.ToolCalls[0].Function.Name != "emit" ||
		got.ToolCalls[0].Function.Arguments != `{"context":"echo: oi","event_type":"echo"}` {
		t.Errorf("reply = %+v, %v", got, err)
	}
	got, err = Echo{}.Chat(context.Background(), Request{Messages: append(messages, got.Raw, ToolResult("call_0", "ok"))})
	if err != nil || len(got.ToolCalls) != 0 {
		t.Errorf("after the tool: %+v, %v", got, err)
	}
}

func TestNotEmpty(t *testing.T) {
	for raw, want := range map[string]string{
		`{ "role":"assistant",  "content":"hi" }`:                         `{ "role":"assistant",  "content":"hi" }`,
		`{"role":"assistant","content":" \n"}`:                            `{"content":"(end of turn)","role":"assistant"}`,
		`{"role":"assistant","content":""}`:                               `{"content":"(end of turn)","role":"assistant"}`,
		`{"role":"assistant","content":null,"reasoning_content":"a < b"}`: `{"content":"(end of turn)","reasoning_content":"a < b","role":"assistant"}`,
		`{"role":"assistant"}`:                                            `{"content":"(end of turn)","role":"assistant"}`,
	} {
		reply := Reply{Raw: json.RawMessage(raw)}
		if err := json.Unmarshal(reply.Raw, &reply); err != nil {
			t.Fatal(err)
		}
		if got, err := NotEmpty(reply); err != nil || string(got) != want {
			t.Errorf("NotEmpty(%s) = %s, %v; want %s", raw, got, err, want)
		}
	}
}
