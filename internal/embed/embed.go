// Package embed turns texts into vectors, with a model served on an
// OpenAI-compatible /v1/embeddings route, like llama.cpp's server. Texts
// that mean the same get vectors that point the same way.
package embed

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Embedder makes vectors of unit length: of passages to keep, or of a
// question to find them with.
type Embedder interface {
	Embed(ctx context.Context, texts []string, query bool) ([][]float32, error)
	// Model names the model: vectors of different models can't be compared.
	Model() string
}

// ErrRefused is the model taking none of the texts it got: one that is too
// long is enough.
var ErrRefused = errors.New("the texts were refused")

// Each makes the vectors of passages, when the model refuses them together:
// one at a time, and of one that is too long, its beginning. A passage that
// is refused even short has none, and is told in the error.
func Each(ctx context.Context, e Embedder, texts []string) ([][]float32, error) {
	vecs := make([][]float32, len(texts))
	var failed error
	for i, text := range texts {
		for runes := []rune(text); ; runes = runes[:len(runes)/2] {
			got, err := e.Embed(ctx, []string{string(runes)}, false)
			if err == nil {
				vecs[i] = got[0]
				break
			}
			if !errors.Is(err, ErrRefused) {
				return vecs, err
			}
			if len(runes) < 200 {
				failed = err
				break
			}
		}
	}
	return vecs, failed
}

// Client is an Embedder that asks a server.
type Client struct {
	URL  string // like http://embeddings:8080/v1
	Name string // the model's name
	Key  string // optional
	// What the model expects before a question and before a passage, if
	// anything: those of EmbeddingGemma by default. In the passage's, {title}
	// is the passage's first line, and the rest of it follows.
	QueryPrefix, PassagePrefix string
}

// Gemma's own prompts for retrieval.
const (
	gemmaQuery   = "task: search result | query: "
	gemmaPassage = "title: {title} | text: "
)

var httpClient = &http.Client{Timeout: 2 * time.Minute}

// prefixes are what goes before a question and before a passage.
func (c *Client) prefixes() (query, passage string) {
	if c.QueryPrefix == "" && c.PassagePrefix == "" {
		return gemmaQuery, gemmaPassage
	}
	return c.QueryPrefix, c.PassagePrefix
}

// Model names the model and how it is asked: other prompts give other
// vectors, which can't be compared with these.
func (c *Client) Model() string {
	query, passage := c.prefixes()
	h := fnv.New32a()
	h.Write([]byte(query + "\x00" + passage))
	return fmt.Sprintf("%s#%08x", c.Name, h.Sum32())
}

func (c *Client) Embed(ctx context.Context, texts []string, query bool) ([][]float32, error) {
	asked, passage := c.prefixes()
	input := make([]string, len(texts))
	for i, t := range texts {
		switch {
		case query:
			input[i] = asked + t
		case strings.Contains(passage, "{title}"):
			title, rest, _ := strings.Cut(t, "\n")
			input[i] = strings.Replace(passage, "{title}", strings.TrimSpace(title), 1) + strings.TrimSpace(rest)
		default:
			input[i] = passage + t
		}
	}
	body, err := json.Marshal(map[string]any{"model": c.Name, "input": input})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.URL, "/")+"/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Key != "" {
		req.Header.Set("Authorization", "Bearer "+c.Key)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("embeddings: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<10))
		err := fmt.Errorf("embeddings: %s: %s", resp.Status, bytes.TrimSpace(msg))
		switch resp.StatusCode {
		case http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusInternalServerError: // llama.cpp says 500 of a text too long
			err = fmt.Errorf("%w: %w", ErrRefused, err)
		}
		return nil, err
	}
	var out struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("embeddings: %w", err)
	}
	if len(out.Data) != len(texts) {
		return nil, fmt.Errorf("embeddings: %d vectors for %d texts", len(out.Data), len(texts))
	}
	vecs := make([][]float32, len(texts))
	for _, d := range out.Data {
		if d.Index < 0 || d.Index >= len(vecs) || len(d.Embedding) == 0 {
			return nil, errors.New("embeddings: a vector is missing")
		}
		vecs[d.Index] = Unit(d.Embedding)
	}
	return vecs, nil
}

// Unit scales a vector to length 1, so that a dot product is a cosine.
func Unit(v []float32) []float32 {
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	if sum == 0 {
		return v
	}
	norm := float32(1 / math.Sqrt(sum))
	for i := range v {
		v[i] *= norm
	}
	return v
}

// Dot is the dot product: the cosine, for vectors of unit length.
func Dot(a, b []float32) float32 {
	if len(a) != len(b) {
		return 0
	}
	var sum float32
	for i := range a {
		sum += a[i] * b[i]
	}
	return sum
}

// Fake is an Embedder for tests: a text's vector has its words, so texts
// with words in common are close. It knows nothing of meaning.
type Fake struct {
	Err  error
	Most int // the longest text it takes, in bytes; 0 for any
}

func (Fake) Model() string { return "fake" }

func (f Fake) Embed(_ context.Context, texts []string, _ bool) ([][]float32, error) {
	if f.Err != nil {
		return nil, f.Err
	}
	if f.Most > 0 && slices.ContainsFunc(texts, func(t string) bool { return len(t) > f.Most }) {
		return nil, fmt.Errorf("%w: too long", ErrRefused)
	}
	vecs := make([][]float32, len(texts))
	for i, text := range texts {
		v := make([]float32, 64)
		words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
		for _, w := range words {
			if len(w) < 3 {
				continue
			}
			h := fnv.New32a()
			h.Write([]byte(w))
			v[h.Sum32()%64]++
		}
		vecs[i] = Unit(v)
	}
	return vecs, nil
}
