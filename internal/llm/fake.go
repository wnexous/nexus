package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// Echo is the model of the "fake" provider: it emits an echo event with what
// it was sent, to try the system without calling anyone. It sums up a session
// with a fixed text.
type Echo struct{}

func (Echo) Chat(_ context.Context, r Request) (Reply, error) {
	var last struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal(r.Messages[len(r.Messages)-1], &last); err != nil {
		return Reply{}, err
	}
	if last.Role == "tool" {
		return Text(""), nil
	}
	if strings.HasPrefix(last.Content, "Your session has grown too long") {
		return Text("Nothing to remember."), nil // a request for a summary, from package agent
	}
	return Calls(Call("emit", map[string]string{"event_type": "echo", "context": "echo: " + last.Content})), nil
}

// Fake is a scripted Client for tests. Each Chat gives the next of Replies
// (an empty one once they run out), or Err if set, after calling OnChat if set.
type Fake struct {
	Replies []Reply
	Err     error
	OnChat  func()

	mu       sync.Mutex
	requests []Request
}

func (f *Fake) Chat(_ context.Context, r Request) (Reply, error) {
	r.Messages = slices.Clone(r.Messages)
	f.mu.Lock()
	f.requests = append(f.requests, r)
	n := len(f.requests) - 1
	f.mu.Unlock()
	if f.OnChat != nil {
		f.OnChat()
	}
	if f.Err != nil {
		return Reply{}, f.Err
	}
	if n >= len(f.Replies) {
		return Text(""), nil
	}
	return f.Replies[n], nil
}

// Requests returns the requests received so far.
func (f *Fake) Requests() []Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.requests)
}

// Text is a final reply, with no tool calls.
func Text(content string) Reply {
	return Reply{Raw: JSON(map[string]string{"role": "assistant", "content": content}), Content: content}
}

// Calls is a reply that calls tools, with ids call_0, call_1...
func Calls(calls ...ToolCall) Reply {
	for i := range calls {
		calls[i].ID = fmt.Sprintf("call_%d", i)
	}
	return Reply{
		Raw:       JSON(map[string]any{"role": "assistant", "content": nil, "tool_calls": calls}),
		ToolCalls: calls,
	}
}

// Call is one tool call for Calls.
func Call(name string, args any) ToolCall {
	c := ToolCall{Type: "function"}
	c.Function.Name = name
	c.Function.Arguments = string(JSON(args))
	return c
}
