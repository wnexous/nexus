package llm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// Anthropic is a Client for Anthropic's Messages API. Sessions keep messages
// in the OpenAI shape, so it translates them both ways. A reply also keeps
// Anthropic's own message, in the field "anthropic", and that is what goes
// back: thinking blocks must return unchanged, after the same history.
type Anthropic struct {
	BaseURL string // empty for Anthropic's
	APIKey  string
}

const (
	// maxTokens is the most a reply may have, thinking included, when the
	// model allows that many. Replies come as a stream, which is how the API
	// takes a limit this high: a long one would pass the time of a request.
	maxTokens = 64000
	// plainTokens is the most for a model whose own limit isn't known.
	plainTokens = 16000
)

// limits are the most tokens a reply may have, for each server and model
// asked before, and when that was asked.
var limits sync.Map

type limit struct {
	tokens int64
	at     time.Time
}

// limit is the most tokens a reply of a model may have: the model's own
// limit, up to maxTokens. A server that doesn't tell gets plainTokens, and
// is asked again after a while.
func (c *Anthropic) limit(ctx context.Context, client anthropic.Client, model string) int64 {
	key := c.BaseURL + "\x00" + model
	if l, ok := limits.Load(key); ok && (l.(limit).tokens != plainTokens || time.Since(l.(limit).at) < 10*time.Minute) {
		return l.(limit).tokens
	}
	tokens := int64(plainTokens)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if info, err := client.Models.Get(ctx, model, anthropic.ModelGetParams{}); err == nil && info.MaxTokens > 0 {
		tokens = min(info.MaxTokens, maxTokens)
	}
	limits.Store(key, limit{tokens, time.Now()})
	return tokens
}

// fallbacks are the models that may answer for another one, on the server,
// when it refuses for safety: Anthropic's own advice for these models.
var fallbacks = map[string]bool{
	"claude-fable-5-2": true, "claude-fable-5-1": true, "claude-opus-5-6": true, "claude-opus-5-5": true, "claude-opus-5": true,
	"claude-sonnet-5-6": true, "claude-sonnet-5-5": true,
}

func (c *Anthropic) client() anthropic.Client {
	opts := []option.RequestOption{option.WithAPIKey(c.APIKey)}
	if c.BaseURL != "" {
		opts = append(opts, option.WithBaseURL(c.BaseURL))
	}
	return anthropic.NewClient(opts...)
}

func (c *Anthropic) Chat(ctx context.Context, r Request) (Reply, error) {
	reply, err := c.chat(ctx, r)
	return reply, hideKey(err, c.APIKey)
}

func (c *Anthropic) chat(ctx context.Context, r Request) (Reply, error) {
	params, err := anthropicParams(r)
	if err != nil {
		return Reply{}, err
	}
	client := c.client()
	params.MaxTokens = c.limit(ctx, client, r.Model)
	stream := client.Beta.Messages.NewStreaming(ctx, params)
	defer stream.Close()
	var m anthropic.BetaMessage
	for stream.Next() {
		if err := m.Accumulate(stream.Current()); err != nil {
			return Reply{}, fmt.Errorf("model: %w", err)
		}
	}
	if err := stream.Err(); err != nil {
		return Reply{}, fmt.Errorf("model: %w", err)
	}
	switch m.StopReason {
	case "":
		return Reply{}, &netError{errors.New("the reply stopped before its end")}
	case anthropic.BetaStopReasonRefusal:
		return Reply{}, fmt.Errorf("model: refused (%s): %s", m.StopDetails.Category, m.StopDetails.Explanation)
	case anthropic.BetaStopReasonMaxTokens:
		return Reply{}, fmt.Errorf("model: the reply passed %d tokens and was cut", params.MaxTokens)
	}
	reply := Reply{}
	var texts []string
	for _, block := range m.Content {
		switch b := block.AsAny().(type) {
		case anthropic.BetaTextBlock:
			texts = append(texts, b.Text)
		case anthropic.BetaToolUseBlock:
			call := ToolCall{ID: b.ID, Type: "function"}
			call.Function.Name = b.Name
			call.Function.Arguments = b.JSON.Input.Raw()
			reply.ToolCalls = append(reply.ToolCalls, call)
		}
	}
	reply.Dropped = len(m.InputTransformations)
	// Anthropic counts apart what it read from the cache and what it wrote there.
	reply.Usage = Usage{
		In:     int(m.Usage.InputTokens + m.Usage.CacheReadInputTokens + m.Usage.CacheCreationInputTokens),
		Out:    int(m.Usage.OutputTokens),
		Cached: int(m.Usage.CacheReadInputTokens),
	}
	reply.Content = strings.Join(texts, "\n")
	reply.Raw = JSON(struct {
		Role      string          `json:"role"`
		Content   string          `json:"content"`
		ToolCalls []ToolCall      `json:"tool_calls,omitempty"`
		Anthropic json.RawMessage `json:"anthropic"`
	}{"assistant", reply.Content, reply.ToolCalls, json.RawMessage(m.RawJSON())})
	return reply, nil
}

// anthropicParams translates a request. The same history always gives the
// same request, so the cache serves it and thinking blocks stay valid.
func anthropicParams(r Request) (anthropic.BetaMessageNewParams, error) {
	return anthropicParamsFor(r)
}

// bound are the models whose thinking is tied to the conversation that made
// it: its system prompt, its tools and every earlier message. When one of
// those changes (a tool is added, an agent gets a server), the API would
// refuse the whole session; asked to, it drops the old thinking instead.
var bound = map[string]bool{
	"claude-fable-5-2": true, "claude-fable-5-1": true, "claude-mythos-5-2": true, "claude-mythos-5-1": true,
	"claude-opus-5-6": true, "claude-sonnet-5-6": true, "claude-opus-5-5": true, "claude-sonnet-5-5": true, "claude-haiku-5-5": true,
}

func anthropicParamsFor(r Request) (anthropic.BetaMessageNewParams, error) {
	p := anthropic.BetaMessageNewParams{
		Model:        anthropic.Model(r.Model),
		MaxTokens:    plainTokens,                                   // chat sets it, by the model
		CacheControl: anthropic.NewBetaCacheControlEphemeralParam(), // up to the last message
	}
	if r.Effort != "" {
		p.OutputConfig.Effort = anthropic.BetaOutputConfigEffort(r.Effort)
	}
	if fallbacks[r.Model] {
		p.Fallbacks = anthropic.BetaFallbacksParamOfDefault()
		p.Betas = []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01}
	}
	if bound[r.Model] {
		// Adaptive is what these models do anyway; it is named to carry the setting.
		p.Thinking = anthropic.BetaThinkingConfigParamUnion{OfAdaptive: &anthropic.BetaThinkingConfigAdaptiveParam{
			BlockBinding: anthropic.BetaThinkingBlockBindingParam{
				PrefixMismatchBehavior: anthropic.BetaThinkingPrefixMismatchBehaviorDropBlock,
			},
		}}
		p.Betas = append(p.Betas, anthropic.AnthropicBetaThinkingBindingControls2026_08_01)
	}

	var tools []struct {
		Function struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			Parameters  struct {
				Properties map[string]any `json:"properties"`
				Required   []string       `json:"required"`
			} `json:"parameters"`
		} `json:"function"`
	}
	if len(r.Tools) > 0 {
		if err := json.Unmarshal(r.Tools, &tools); err != nil {
			return p, fmt.Errorf("model: reading the tools: %w", err)
		}
	}
	for _, t := range tools {
		tool := anthropic.BetaToolParam{
			Name:        t.Function.Name,
			Description: anthropic.String(t.Function.Description),
			InputSchema: anthropic.BetaToolInputSchemaParam{Properties: t.Function.Parameters.Properties, Required: t.Function.Parameters.Required},
		}
		p.Tools = append(p.Tools, anthropic.BetaToolUnionParam{OfTool: &tool})
	}

	var user []anthropic.BetaContentBlockParamUnion // to send as one message
	flush := func() {
		if len(user) > 0 {
			p.Messages = append(p.Messages, anthropic.NewBetaUserMessage(user...))
			user = nil
		}
	}
	for i, raw := range r.Messages {
		var m struct {
			Role       string          `json:"role"`
			Content    content         `json:"content"`
			ToolCalls  []ToolCall      `json:"tool_calls"`
			ToolCallID string          `json:"tool_call_id"`
			Anthropic  json.RawMessage `json:"anthropic"`
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			return p, fmt.Errorf("model: reading message %d: %w", i, err)
		}
		switch {
		case m.Role == "system" && i == 0:
			p.System = []anthropic.BetaTextBlockParam{{Text: m.Content.text}}
		case m.Role == "user" && m.Content.parts != nil:
			blocks, err := m.Content.blocks()
			if err != nil {
				return p, fmt.Errorf("model: reading message %d: %w", i, err)
			}
			user = append(user, blocks...)
		case m.Role == "user":
			user = append(user, anthropic.NewBetaTextBlock(m.Content.text))
		case m.Role == "tool":
			user = append(user, anthropic.NewBetaToolResultBlock(callID(m.ToolCallID), m.Content.text, false))
		case m.Role == "assistant":
			flush()
			assistant, err := assistantParam(m.Content.text, m.ToolCalls, m.Anthropic)
			if err != nil {
				return p, fmt.Errorf("model: reading message %d: %w", i, err)
			}
			p.Messages = append(p.Messages, assistant)
		default:
			return p, fmt.Errorf("model: message %d has role %q, which isn't handled", i, m.Role)
		}
	}
	flush()
	return p, nil
}

// callID is a tool call's id as Anthropic takes it: letters, digits, _ and -.
// A session that came from another provider may have others, like
// "functions.search:0"; the same id always gives the same one.
func callID(id string) string {
	ok := func(r rune) bool {
		return r == '_' || r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
	}
	if id != "" && len(id) <= 64 && !strings.ContainsFunc(id, func(r rune) bool { return !ok(r) }) {
		return id
	}
	sum := sha256.Sum256([]byte(id))
	return "call_" + hex.EncodeToString(sum[:12])
}

// assistantParam is Anthropic's own message, if there is one. It ends with
// text or tool calls: an empty one would be refused when it goes back.
func assistantParam(content string, calls []ToolCall, own json.RawMessage) (anthropic.BetaMessageParam, error) {
	var blocks []anthropic.BetaContentBlockParamUnion
	said := false
	if len(own) > 0 {
		var m anthropic.BetaMessage
		if err := json.Unmarshal(own, &m); err != nil {
			return anthropic.BetaMessageParam{}, err
		}
		blocks = m.ToParam().OfAssistant.Content
		for _, b := range m.Content {
			said = said || b.Type == "text" || b.Type == "tool_use"
		}
	} else {
		if strings.TrimSpace(content) != "" {
			blocks = append(blocks, anthropic.NewBetaTextBlock(content))
			said = true
		}
		for _, c := range calls {
			input := json.RawMessage(c.Function.Arguments)
			if !json.Valid(input) {
				input = json.RawMessage("{}")
			}
			blocks = append(blocks, anthropic.NewBetaToolUseBlock(callID(c.ID), input, c.Function.Name))
			said = true
		}
	}
	if !said {
		blocks = append(blocks, anthropic.NewBetaTextBlock("(end of turn)"))
	}
	return anthropic.BetaMessageParam{OfAssistant: &anthropic.BetaAssistantMessageParam{Content: blocks}}, nil
}

// ModelInfo is a model a provider offers.
type ModelInfo struct {
	ID, Name string
}

// Models lists Anthropic's models, without the retired ones.
func (c *Anthropic) Models(ctx context.Context) ([]ModelInfo, error) {
	client := c.client()
	var out []ModelInfo
	pages := client.Models.ListAutoPaging(ctx, anthropic.ModelListParams{})
	for pages.Next() {
		m := pages.Current()
		if m.Lifecycle != anthropic.ModelInfoLifecycleRetired {
			out = append(out, ModelInfo{ID: m.ID, Name: m.DisplayName})
		}
	}
	return out, hideKey(pages.Err(), c.APIKey)
}

// hideKey keeps a key out of an error, which is shown: an API may echo it.
func hideKey(err error, key string) error {
	if err == nil || key == "" || !strings.Contains(err.Error(), key) {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), key, "[api key]"))
}

// content is a message's content: a text, or parts like those of Look.
type content struct {
	text  string
	parts []struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		ImageURL struct {
			URL string `json:"url"`
		} `json:"image_url"`
		File struct {
			FileData string `json:"file_data"`
		} `json:"file"`
	}
}

func (c *content) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '[' {
		return json.Unmarshal(b, &c.parts)
	}
	if string(b) == "null" {
		return nil
	}
	return json.Unmarshal(b, &c.text)
}

// blocks are the parts as Anthropic's: texts, images and PDFs, in data URLs.
func (c content) blocks() ([]anthropic.BetaContentBlockParamUnion, error) {
	var out []anthropic.BetaContentBlockParamUnion
	for _, p := range c.parts {
		switch p.Type {
		case "text":
			out = append(out, anthropic.NewBetaTextBlock(p.Text))
		case "image_url", "file":
			mediaType, data, ok := dataURL(p.ImageURL.URL + p.File.FileData)
			switch {
			case !ok:
				return nil, fmt.Errorf("a %s part without its data", p.Type)
			case mediaType == "application/pdf":
				out = append(out, anthropic.NewBetaDocumentBlock(anthropic.BetaBase64PDFSourceParam{Data: data}))
			default:
				out = append(out, anthropic.NewBetaImageBlock(anthropic.BetaBase64ImageSourceParam{
					Data: data, MediaType: anthropic.BetaBase64ImageSourceMediaType(mediaType),
				}))
			}
		default:
			return nil, fmt.Errorf("a part of type %q, which isn't handled", p.Type)
		}
	}
	return out, nil
}

// dataURL splits data:<type>;base64,<data>.
func dataURL(url string) (mediaType, data string, ok bool) {
	head, data, ok := strings.Cut(strings.TrimPrefix(url, "data:"), ",")
	mediaType, _, _ = strings.Cut(head, ";")
	return mediaType, data, ok && strings.HasPrefix(url, "data:")
}
