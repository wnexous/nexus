// Package provider is about the accounts that models run on. Each kind is an
// API known here, OpenAI-compatible or Anthropic's, and there can be several
// providers of a kind, each with its own key.
package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"slices"
	"strings"
	"time"

	"nexus/internal/db"
	"nexus/internal/llm"
)

// Kind is a kind of provider.
type Kind struct {
	Name    string
	BaseURL string // of its API; empty for the fake
	// Anthropic is set for Anthropic's Messages API, instead of an
	// OpenAI-compatible one.
	Anthropic bool
	// Header, if set, gives the headers of one session's requests.
	Header func(sessionID int64) http.Header
	// Transcribes is set for an OpenAI-compatible /audio/transcriptions.
	Transcribes bool
	// Subscription is set for a person's plan instead of a key of an API:
	// what is kept as its key is the token of that sign-in. Only the engine
	// made for it may use one, never Nexus's own calls to an API: that is
	// what its owner's terms allow.
	Subscription bool
	// OpenAI is set for what OpenAI's own agent, Codex, runs on: its API by
	// a key. Only the Codex engine uses one: OpenAI's newest models take no
	// tools by chat completions, which is what package llm speaks to it.
	OpenAI bool
	// Google is set for what Google's own agent, Antigravity, runs on. Only
	// the Antigravity engine uses one.
	Google bool
	// SignIn is set for a plan that a person signs in to, at its owner's
	// own page, by a code that the engine made for it shows: nothing is
	// typed in Nexus, and what proves the sign-in stays with that engine,
	// in the motor. Nexus keeps only whether there is one.
	SignIn bool
	// Account is set for a plan whose engine runs on a token, which can't
	// see the account: a person may sign in to that too, the same way, only
	// for Nexus to show how much of the plan is used.
	Account bool
}

// NeedKey tells whether a provider of the kind needs a key, or a token,
// typed in Nexus.
func (k Kind) NeedKey() bool { return k.BaseURL != "" || (k.Subscription && !k.SignIn) }

// Keeper is the kind of engine that keeps the sign-in of a plan of this
// kind, in the motor, and the name of whose account is signed in to; "" for
// a kind with a key alone.
func (k Kind) Keeper() (engine, account string) {
	switch {
	case k.Account:
		return "claude", "Claude"
	case !k.SignIn:
		return "", ""
	case k.Google:
		return "antigravity", "Google"
	}
	return "codex", "ChatGPT"
}

// TellsLimits tells whether a plan of this kind says how much of it is used,
// to the engine that is signed in to it. Google shows it only in its own app.
func (k Kind) TellsLimits() bool { return k.Subscription && !k.Google }

// SignedIn is what Nexus keeps in the place of the key of a provider that is
// signed in to.
const SignedIn = "signed in"

// Kinds are the kinds of provider, by slug. Before adding one, check in its
// docs that chat completions with tools work as package llm uses them.
// OpenCode Go and DeepSeek were checked on 2026-12-01, SubQ on 2026-12-04, Abliteration on 2026-12-20. Google (thought
// signatures) and OpenAI (its newest models have no tools in chat
// completions) were left out. Anthropic has its own client, since its
// OpenAI compatibility isn't for production.
var Kinds = map[string]Kind{
	"anthropic": {Name: "Anthropic", BaseURL: "https://api.anthropic.com", Anthropic: true},
	"opencode": {
		Name:    "OpenCode Go",
		BaseURL: "https://opencode.ai/inference/go/openai/v1",
		Header: func(sessionID int64) http.Header {
			return http.Header{"X-Opencode-Session": {fmt.Sprintf("nexus-%d", sessionID)}}
		},
	},
	"deepseek": {Name: "DeepSeek", BaseURL: "https://api.deepseek.com"},
	// SubQ's Savant takes chat completions with tools (docs read on
	// 2026-12-04). It always reasons: its effort is low, high or max, and
	// it refuses a temperature other than 1, which Nexus never sends.
	"subq": {Name: "SubQ", BaseURL: "https://api.subq.ai/v1"},
	// Abliteration serves open models with their refusals taken out, by chat
	// completions with tools and reasoning_effort, and lists them at /models;
	// its prompt cache needs nothing (docs read on 2026-12-20).
	"abliteration": {Name: "Abliteration", BaseURL: "https://api.abliteration.ai/v1"},
	// Groq transcribes audio with Whisper, and also serves chat models.
	"groq": {Name: "Groq", BaseURL: "https://api.groq.com/openai/v1", Transcribes: true},
	// A Claude plan (Pro, Max, Team...), by the token that "claude
	// setup-token" gives. Only the Claude Agent SDK runs on it, since it is
	// Claude Code itself that then uses the token (docs read on 2026-12-14).
	"claude": {Name: "Assinatura Claude", Subscription: true, Account: true},
	// OpenAI's API, by a key, for Codex (docs read on 2026-12-15): Codex
	// calls it itself, by the Responses API.
	"openai": {Name: "OpenAI", BaseURL: "https://api.openai.com/v1", OpenAI: true},
	// A ChatGPT plan (Plus, Pro, Business...), signed in to by Codex itself,
	// in the motor, as its docs say a machine without a browser does: "codex
	// login --device-auth" (docs read on 2026-12-15). Only Codex runs on it.
	"chatgpt": {Name: "Assinatura ChatGPT", Subscription: true, OpenAI: true, SignIn: true},
	// A Google AI plan (Pro, Ultra), signed in to by Antigravity's agy itself,
	// in the motor, by a code pasted back from Google's page ("agy acp
	// --login"). Its terms allow calling the unchanged agy from another
	// harness, for its owner alone (docs read on 2026-12-20). Only
	// Antigravity runs on it.
	"gemini": {Name: "Assinatura Gemini", Subscription: true, Google: true, SignIn: true},
	"fake":   {Name: "Fake (testing)"}, // answers with what it was sent
}

func kind(p db.Provider) (Kind, error) {
	k, ok := Kinds[p.Kind]
	switch {
	case !ok:
		return Kind{}, fmt.Errorf("provider %s is of a kind that isn't available: %s", p.Slug, p.Kind)
	case k.NeedKey() && p.ApiKey == nil:
		return Kind{}, fmt.Errorf("provider %s has no key", p.Slug)
	}
	return k, nil
}

// Dial returns the client of a provider for one session.
func Dial(p db.Provider, sessionID int64) (llm.Client, error) {
	k, err := kind(p)
	if err != nil {
		return nil, err
	}
	if k.Subscription {
		return nil, fmt.Errorf("provider %s is a subscription, which only the engine made for it uses", p.Slug)
	}
	if k.OpenAI {
		return nil, fmt.Errorf("provider %s is OpenAI's, which only the Codex engine uses", p.Slug)
	}
	if k.Google {
		return nil, fmt.Errorf("provider %s is Google's, which only the Antigravity engine uses", p.Slug)
	}
	if k.BaseURL == "" {
		return llm.Echo{}, nil
	}
	if k.Anthropic {
		return &llm.Anthropic{BaseURL: k.BaseURL, APIKey: *p.ApiKey}, nil
	}
	c := &llm.OpenAI{BaseURL: k.BaseURL, APIKey: *p.ApiKey}
	if k.Header != nil {
		c.Header = k.Header(sessionID)
	}
	return c, nil
}

// Model is a model a provider offers.
type Model struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

var httpClient = &http.Client{Timeout: 15 * time.Second}

// Models asks a provider which models it offers.
func Models(ctx context.Context, p db.Provider) ([]Model, error) {
	k, err := kind(p)
	if err != nil {
		return nil, err
	}
	if k.OpenAI || k.Google {
		return nil, fmt.Errorf("provider %s is for an engine in the motor, which lists its own models", p.Slug)
	}
	if k.Subscription {
		// Nexus never calls an API with a plan's token, not even to list:
		// these are the names Claude Code itself takes for its newest models,
		// said as the web app says things, since people choose from them.
		return []Model{{ID: "opus", Name: "o Opus mais novo"}, {ID: "sonnet", Name: "o Sonnet mais novo"}, {ID: "haiku", Name: "o Haiku mais novo"}}, nil
	}
	if k.BaseURL == "" {
		return []Model{{ID: "echo", Name: "Echo"}}, nil
	}
	if k.Anthropic {
		list, err := (&llm.Anthropic{BaseURL: k.BaseURL, APIKey: *p.ApiKey}).Models(ctx)
		models := []Model{}
		for _, m := range list {
			models = append(models, Model{ID: m.ID, Name: m.Name})
		}
		slices.SortFunc(models, func(a, b Model) int { return strings.Compare(a.ID, b.ID) })
		return models, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(k.BaseURL, "/")+"/models", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+*p.ApiKey)
	req.Header.Set("User-Agent", "nexus/0.1")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, hide(err, *p.ApiKey)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<10))
		return nil, hide(fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(msg))), *p.ApiKey)
	}
	var out struct {
		Data []Model `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("decode the models: %w", err)
	}
	out.Data = slices.DeleteFunc(out.Data, func(m Model) bool { return m.ID == "" })
	slices.SortFunc(out.Data, func(a, b Model) int { return strings.Compare(a.ID, b.ID) })
	return out.Data, nil
}

// hide keeps a key out of an error, which is shown: a provider may echo it.
func hide(err error, key string) error {
	if key == "" || !strings.Contains(err.Error(), key) {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), key, "[api key]"))
}

// DefaultTranscription is the model that transcribes, on Groq, when the
// settings name none.
const DefaultTranscription = "whisper-large-v3-turbo"

// Transcribe turns audio into text, with a provider that transcribes.
func Transcribe(ctx context.Context, p db.Provider, model, fileName string, audio []byte) (string, error) {
	k, err := kind(p)
	if err != nil {
		return "", err
	}
	if !k.Transcribes {
		return "", fmt.Errorf("provider %s doesn't transcribe audio", p.Slug)
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	form.WriteField("model", model)
	form.WriteField("response_format", "json")
	part, err := form.CreateFormFile("file", fileName)
	if err != nil {
		return "", err
	}
	part.Write(audio)
	form.Close()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(k.BaseURL, "/")+"/audio/transcriptions", &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+*p.ApiKey)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("User-Agent", "nexus/0.1")
	resp, err := (&http.Client{Timeout: 2 * time.Minute}).Do(req)
	if err != nil {
		return "", hide(err, *p.ApiKey)
	}
	defer resp.Body.Close()
	answer, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", hide(fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(answer[:min(len(answer), 500)]))), *p.ApiKey)
	}
	var out struct{ Text string }
	if err := json.Unmarshal(answer, &out); err != nil {
		return "", fmt.Errorf("reading the transcription: %w", err)
	}
	return strings.TrimSpace(out.Text), nil
}

// Transcriber is the provider and model that transcribe audio: those of the
// setting audio_transcription, "<provider>/<model>", or else the first
// provider of a kind that transcribes, with its default model. It returns
// none if there is none.
func Transcriber(ctx context.Context, q *db.Queries) (*db.Provider, string, error) {
	settings, err := q.ListSettings(ctx)
	if err != nil {
		return nil, "", err
	}
	chosen := ""
	for _, s := range settings {
		if s.Key == "audio_transcription" {
			chosen = strings.TrimSpace(s.Value)
		}
	}
	providers, err := q.ListProviders(ctx)
	if err != nil {
		return nil, "", err
	}
	model := DefaultTranscription
	if slug, chosenModel, ok := strings.Cut(chosen, "/"); ok {
		if !slices.ContainsFunc(providers, func(p db.ListProvidersRow) bool { return p.Slug == slug }) {
			return nil, "", fmt.Errorf("the setting audio_transcription names provider %s, which doesn't exist", slug)
		}
		providers = slices.DeleteFunc(providers, func(p db.ListProvidersRow) bool { return p.Slug != slug })
		model = chosenModel
	}
	for _, listed := range providers {
		if Kinds[listed.Kind].Transcribes && listed.Connected {
			p, err := q.GetProvider(ctx, listed.Slug)
			return &p, model, err
		}
	}
	if chosen != "" {
		return nil, "", fmt.Errorf("the provider of the setting audio_transcription doesn't transcribe or has no key")
	}
	return nil, "", nil
}
