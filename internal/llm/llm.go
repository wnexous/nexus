// Package llm talks to models through OpenAI-compatible chat completions, or
// Anthropic's Messages API.
// Messages are kept as the exact JSON sent and received: unknown fields (like
// a model's reasoning) survive, and resending a conversation repeats the same
// bytes, which is what prompt caches need.
package llm

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client answers a conversation.
type Client interface {
	Chat(ctx context.Context, req Request) (Reply, error)
}

type Request struct {
	Model    string
	Effort   string          // reasoning effort; empty: the model's default
	Tools    json.RawMessage // JSON array of tools
	Messages []json.RawMessage
}

// Reply is the model's message: Raw is its exact JSON, the rest is read from it.
type Reply struct {
	Raw       json.RawMessage `json:"-"`
	Content   string          `json:"content"`
	ToolCalls []ToolCall      `json:"tool_calls"`
	Usage     Usage           `json:"-"`
	// Dropped is how many pieces of the model's earlier reasoning the provider
	// left out, because the conversation before them changed.
	Dropped int `json:"-"`
}

// Usage is what a call cost, as the provider counts it: zero if it doesn't say.
type Usage struct {
	In     int // tokens sent, those read from the cache included
	Out    int // tokens answered
	Cached int // of In, those the provider read from its cache
}

type ToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"` // JSON object
	} `json:"function"`
}

func System(text string) json.RawMessage {
	return JSON(map[string]string{"role": "system", "content": text})
}

func User(text string) json.RawMessage {
	return JSON(map[string]string{"role": "user", "content": text})
}

// Look is a user message with a question about an image or a PDF, in the
// shape of chat completions: the Anthropic client turns it into its own.
func Look(question, mediaType, name string, data []byte) json.RawMessage {
	url := "data:" + mediaType + ";base64," + base64.StdEncoding.EncodeToString(data)
	var media any = map[string]any{"type": "image_url", "image_url": map[string]string{"url": url}}
	if mediaType == "application/pdf" {
		media = map[string]any{"type": "file", "file": map[string]string{"filename": name, "file_data": url}}
	}
	return JSON(map[string]any{"role": "user", "content": []any{map[string]string{"type": "text", "text": question}, media}})
}

// ToolResult answers the tool call with that id.
func ToolResult(id, text string) json.RawMessage {
	return JSON(map[string]string{"role": "tool", "tool_call_id": id, "content": text})
}

// NotEmpty returns the raw message of a reply without tool calls, with some
// content if it has none: APIs may refuse an empty message when it is sent
// back, and with it the whole session. Its other fields stay.
func NotEmpty(r Reply) (json.RawMessage, error) {
	if strings.TrimSpace(r.Content) != "" {
		return r.Raw, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(r.Raw, &fields); err != nil {
		return nil, err
	}
	fields["content"] = JSON("(end of turn)")
	return JSON(fields), nil
}

// JSON encodes v without escaping <, > and &. v must be encodable.
func JSON(v any) json.RawMessage {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		panic(err)
	}
	return bytes.TrimSpace(buf.Bytes())
}

// OpenAI is a Client for an OpenAI-compatible API.
type OpenAI struct {
	BaseURL string // e.g. https://api.openai.com/v1
	APIKey  string
	Header  http.Header // sent besides the usual ones
}

var httpClient = &http.Client{Timeout: 5 * time.Minute}

func (c *OpenAI) Chat(ctx context.Context, r Request) (Reply, error) {
	reply, err := c.chat(ctx, r)
	return reply, hideKey(err, c.APIKey)
}

func (c *OpenAI) chat(ctx context.Context, r Request) (Reply, error) {
	url := strings.TrimRight(c.BaseURL, "/") + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body(r)))
	if err != nil {
		return Reply{}, err
	}
	for name, values := range c.Header {
		req.Header[name] = values
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "nexus/0.1")
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	resp, err := httpClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return Reply{}, err
		}
		return Reply{}, &netError{err}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<10))
		return Reply{}, &StatusError{Status: resp.Status, Code: resp.StatusCode, Body: string(bytes.TrimSpace(msg))}
	}
	var out struct {
		Choices []struct {
			Message json.RawMessage `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
			Details          struct {
				CachedTokens int `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
			CacheHit int `json:"prompt_cache_hit_tokens"` // as DeepSeek says it
		} `json:"usage"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return Reply{}, fmt.Errorf("model: decode response: %w", err)
	}
	if len(out.Choices) == 0 {
		return Reply{}, errors.New("model: response without choices")
	}
	reply := Reply{Raw: out.Choices[0].Message}
	if err := json.Unmarshal(reply.Raw, &reply); err != nil {
		return Reply{}, fmt.Errorf("model: decode message: %w", err)
	}
	u := out.Usage
	reply.Usage = Usage{In: u.PromptTokens, Out: u.CompletionTokens, Cached: max(u.Details.CachedTokens, u.CacheHit)}
	return reply, nil
}

// body builds the request by hand, because json.Marshal rewrites raw JSON.
// What doesn't change during a session comes first.
func body(r Request) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, `{"model":%s`, JSON(r.Model))
	if r.Effort != "" {
		fmt.Fprintf(&b, `,"reasoning_effort":%s`, JSON(r.Effort))
	}
	if len(r.Tools) > 0 {
		fmt.Fprintf(&b, `,"tools":%s`, r.Tools)
	}
	b.WriteString(`,"messages":[`)
	for i, m := range r.Messages {
		if i > 0 {
			b.WriteByte(',')
		}
		b.Write(m)
	}
	b.WriteString("]}")
	return b.Bytes()
}
