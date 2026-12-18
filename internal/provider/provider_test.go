package provider

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"nexus/internal/db"
	"nexus/internal/llm"
)

var ctx = context.Background()

func TestDial(t *testing.T) {
	key := "k"
	for _, tt := range []struct {
		provider db.Provider
		ok       bool
	}{
		{db.Provider{Slug: "f", Kind: "fake"}, true},
		{db.Provider{Slug: "d", Kind: "deepseek", ApiKey: &key}, true},
		{db.Provider{Slug: "d", Kind: "deepseek"}, false},
		{db.Provider{Slug: "o", Kind: "openai", ApiKey: &key}, false},
	} {
		if _, err := Dial(tt.provider, 1); (err == nil) != tt.ok {
			t.Errorf("Dial(%+v): %v", tt.provider, err)
		}
	}
	c, err := Dial(db.Provider{Slug: "go2", Kind: "opencode", ApiKey: &key}, 7)
	if o, ok := c.(*llm.OpenAI); err != nil || !ok || o.Header.Get("x-opencode-session") != "nexus-7" || o.BaseURL != Kinds["opencode"].BaseURL {
		t.Errorf("opencode client = %+v, %v", c, err)
	}
	c, err = Dial(db.Provider{Slug: "claude", Kind: "anthropic", ApiKey: &key}, 7)
	if a, ok := c.(*llm.Anthropic); err != nil || !ok || a.APIKey != key || a.BaseURL != "https://api.anthropic.com" {
		t.Errorf("anthropic client = %+v, %v", c, err)
	}
}

func TestAnthropicModels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"id":"claude-sonnet-5-5","display_name":"Claude Sonnet 5.5","lifecycle":"active"},` +
			`{"id":"claude-opus-5-5","display_name":"Claude Opus 5.5","lifecycle":"active"}],"has_more":false}`))
	}))
	defer srv.Close()
	Kinds["test"] = Kind{Name: "Test", BaseURL: srv.URL, Anthropic: true}
	defer delete(Kinds, "test")
	key := "k"
	models, err := Models(ctx, db.Provider{Slug: "t", Kind: "test", ApiKey: &key})
	want := []Model{{"claude-opus-5-5", "Claude Opus 5.5"}, {"claude-sonnet-5-5", "Claude Sonnet 5.5"}}
	if err != nil || !slices.Equal(models, want) {
		t.Errorf("models = %+v, %v", models, err)
	}
}

func TestModels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path != "/v1/models":
			http.NotFound(w, r)
		case r.Header.Get("Authorization") != "Bearer good":
			http.Error(w, `{"error":"bad key bad"}`, http.StatusUnauthorized)
		default:
			w.Write([]byte(`{"object":"list","data":[{"id":"z-1","name":"Z","extra":1},{"id":""},{"id":"a-2"}]}`))
		}
	}))
	defer srv.Close()
	Kinds["test"] = Kind{Name: "Test", BaseURL: srv.URL + "/v1/"}
	defer delete(Kinds, "test")

	good, bad := "good", "bad"
	models, err := Models(ctx, db.Provider{Slug: "t", Kind: "test", ApiKey: &good})
	if err != nil || !slices.Equal(models, []Model{{ID: "a-2"}, {ID: "z-1", Name: "Z"}}) {
		t.Errorf("models = %+v, %v", models, err)
	}
	_, err = Models(ctx, db.Provider{Slug: "t", Kind: "test", ApiKey: &bad})
	if err == nil || !strings.Contains(err.Error(), "401") || strings.Contains(err.Error(), "bad key bad") {
		t.Errorf("with a wrong key: %v; want the 401 without the key", err)
	}
	if models, err := Models(ctx, db.Provider{Slug: "f", Kind: "fake"}); err != nil || len(models) != 1 || models[0].ID != "echo" {
		t.Errorf("fake models = %+v, %v", models, err)
	}
	if _, err := Models(ctx, db.Provider{Slug: "t", Kind: "test"}); err == nil {
		t.Error("listed without a key")
	}
}

// TestTranscribeGroq calls Groq for real, with a second of a tone:
// NEXUS_TEST_GROQ=<key> go test ./internal/provider -run Groq
func TestTranscribeGroq(t *testing.T) {
	key := os.Getenv("NEXUS_TEST_GROQ")
	if key == "" {
		t.Skip("NEXUS_TEST_GROQ is not set")
	}
	var wav bytes.Buffer
	const rate = 16000
	samples := make([]int16, rate)
	for i := range samples {
		samples[i] = int16(8000 * math.Sin(2*math.Pi*440*float64(i)/rate))
	}
	wav.WriteString("RIFF")
	binary.Write(&wav, binary.LittleEndian, uint32(36+2*len(samples)))
	wav.WriteString("WAVEfmt ")
	for _, v := range []any{uint32(16), uint16(1), uint16(1), uint32(rate), uint32(2 * rate), uint16(2), uint16(16)} {
		binary.Write(&wav, binary.LittleEndian, v)
	}
	wav.WriteString("data")
	binary.Write(&wav, binary.LittleEndian, uint32(2*len(samples)))
	binary.Write(&wav, binary.LittleEndian, samples)
	text, err := Transcribe(context.Background(), db.Provider{Slug: "g", Kind: "groq", ApiKey: &key}, DefaultTranscription, "tone.wav", wav.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("transcribed: %q", text)
}
