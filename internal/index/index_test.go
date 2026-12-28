package index

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"nexus/internal/db/dbtest"
	"nexus/internal/embed"
	"nexus/internal/files"
)

var ctx = context.Background()

func TestMain(m *testing.M) { dbtest.Main(m) }

func put(t *testing.T, store files.Store, path, content, author string) {
	t.Helper()
	old, err := store.Get(ctx, path)
	if err != nil && !errors.Is(err, files.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := store.Put(ctx, path, files.File{Content: []byte(content), Author: author, Version: old.Version}); err != nil {
		t.Fatal(err)
	}
}

func paths(found Found) (out []string) {
	for _, r := range found.Results {
		out = append(out, r.Path+" "+r.Match)
	}
	return out
}

// Files written through Nexus are indexed, and found by what they say: by
// meaning when a model makes vectors, with the passages that have every
// word of the question first; and by words alone without one.
func TestIndexAndSearch(t *testing.T) {
	pool := dbtest.New(t)
	bucket := &files.Memory{}
	x := New(pool, bucket, embed.Fake{})
	store := x.Watch()
	put(t, store, "files/clientes/padaria.md", "# Padaria Aurora\n\n## Contato\n\nA padaria prefere receber orçamento por e-mail, nunca por WhatsApp.\n", "ana")
	put(t, store, "files/servidores.md", "# Servidores\n\nO hermes roda o ffmpeg e fica em 192.168.1.50. Código de acesso: ZX-4471.\n", "user")
	put(t, store, "memory/ana/memory/2026-05-01.md", "Hoje a padaria pediu orçamento de 200 pães.\n", "ana")
	put(t, store, "media/foto.jpg", "\xff\xd8\xff\xe0", "whatsapp:wolf")
	put(t, store, "files/tmp/rascunho.md", "padaria padaria padaria", "ana")
	if err := x.Catch(ctx); err != nil {
		t.Fatal(err)
	}
	status, err := x.Status(ctx)
	if err != nil || status.Files != 3 || status.Skipped != 2 || status.Waiting != 0 || status.Chunks != 3 || status.WithVector != 3 {
		t.Fatalf("status = %+v, %v", status, err)
	}

	found, err := x.Search(ctx, Query{Text: "como a padaria prefere receber orçamento"})
	if err != nil || len(found.Results) == 0 || found.Results[0].Path != "files/clientes/padaria.md" || found.Index != "by meaning and words" {
		t.Fatalf("found %q (%s), %v", paths(found), found.Index, err)
	}
	if r := found.Results[0]; r.Lines != "1-6" || r.Author != "ana" || r.Title != "Padaria Aurora" || !strings.Contains(r.Text, "por e-mail") || r.Modified == "" {
		t.Errorf("the first: %+v", r)
	}
	// A code is found as it is written, and goes first.
	if found, err := x.Search(ctx, Query{Text: "ZX-4471"}); err != nil || len(found.Results) == 0 || found.Results[0].Path != "files/servidores.md" || found.Results[0].Match != "strong" {
		t.Errorf("the code: %q, %v", paths(found), err)
	}
	// Filters.
	if found, err := x.Search(ctx, Query{Text: "padaria orçamento", Folder: "memory/ana/"}); err != nil || len(found.Results) != 1 || found.Results[0].Path != "memory/ana/memory/2026-05-01.md" {
		t.Errorf("in a folder: %q, %v", paths(found), err)
	}
	if found, err := x.Search(ctx, Query{Text: "padaria", Author: "user"}); err != nil || len(found.Results) != 1 || found.Results[0].Path != "files/servidores.md" {
		t.Errorf("by an author: %q, %v", paths(found), err)
	}

	// A file that changes is indexed again; one that is deleted is forgotten.
	put(t, store, "files/clientes/padaria.md", "# Padaria Aurora\n\nFechou em junho.\n", "ana")
	if err := store.Delete(ctx, "files/servidores.md"); err != nil {
		t.Fatal(err)
	}
	if err := x.Catch(ctx); err != nil {
		t.Fatal(err)
	}
	if found, err := x.Search(ctx, Query{Text: "ZX-4471 hermes ffmpeg"}); err != nil || strings.Contains(strings.Join(paths(found), " "), "servidores") {
		t.Errorf("after the delete: %q, %v", paths(found), err)
	}
	if found, err := x.Search(ctx, Query{Text: "fechou em junho"}); err != nil || len(found.Results) == 0 || found.Results[0].Path != "files/clientes/padaria.md" {
		t.Errorf("after the change: %q, %v", paths(found), err)
	}

	// What is written or deleted without Nexus is found by the sweep.
	put(t, bucket, "files/novo.md", "Um arquivo que chegou por fora, sobre tartarugas.\n", "")
	if err := bucket.Delete(ctx, "memory/ana/memory/2026-05-01.md"); err != nil {
		t.Fatal(err)
	}
	if err := x.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if err := x.Catch(ctx); err != nil {
		t.Fatal(err)
	}
	if found, err := x.Search(ctx, Query{Text: "tartarugas"}); err != nil || len(found.Results) != 1 || found.Results[0].Path != "files/novo.md" {
		t.Errorf("after the sweep: %q, %v", paths(found), err)
	}
	if status, _ := x.Status(ctx); status.Files != 2 || status.Waiting != 0 {
		t.Errorf("status = %+v", status)
	}

	// Without a model, or with it out, passages are found by their words.
	for _, e := range []embed.Embedder{nil, embed.Fake{Err: errors.New("connection refused")}} {
		x.Embed = e
		found, err := x.Search(ctx, Query{Text: "tartarugas chegaram"})
		if err != nil || len(found.Results) != 1 || found.Results[0].Match != "has the words" || !strings.HasPrefix(found.Index, "by words only") {
			t.Errorf("by words: %q (%s), %v", paths(found), found.Index, err)
		}
	}
}

// The store through which Nexus writes passes on what a store that keeps
// empty folders does to remove them.
func TestWatchDropsEmpty(t *testing.T) {
	x := New(nil, &files.Memory{}, nil)
	if _, ok := x.Watch().(interface{ DropEmpty(context.Context, string) }); !ok {
		t.Error("the watched store hides DropEmpty")
	}
}

// A passage that the model finds too long doesn't keep the others without a
// vector: it has one of its beginning.
func TestTooLongForTheModel(t *testing.T) {
	pool := dbtest.New(t)
	x := New(pool, &files.Memory{}, embed.Fake{Most: 900})
	store := x.Watch()
	put(t, store, "files/longo.md", "# Receita\n\nbolo de cenoura "+strings.Repeat("xis ", 400), "ana")
	for i := range 12 {
		put(t, store, fmt.Sprintf("files/curto-%d.md", i), fmt.Sprintf("# Curto\n\nnota de número %d", i), "ana")
	}
	if err := x.Catch(ctx); err != nil {
		t.Fatal(err)
	}
	if status, err := x.Status(ctx); err != nil || status.Chunks < 13 || status.WithVector != status.Chunks {
		t.Fatalf("status = %+v, %v", status, err)
	}
	// One that it refuses even short has none, and the rest still do.
	x = New(pool, &files.Memory{}, refuses{word: "proibido"})
	store = x.Watch()
	put(t, store, "files/proibido.md", "proibido", "ana")
	put(t, store, "files/aceito.md", "aceito", "ana")
	if err := x.Catch(ctx); !errors.Is(err, embed.ErrRefused) {
		t.Errorf("a refused passage is told as %v", err)
	}
	if status, err := x.Status(ctx); err != nil || status.WithVector != status.Chunks-1 {
		t.Errorf("with one refused: %+v, %v", status, err)
	}
}

// refuses is a model that takes no text with a word.
type refuses struct {
	embed.Fake
	word string
}

func (r refuses) Embed(ctx context.Context, texts []string, query bool) ([][]float32, error) {
	for _, t := range texts {
		if strings.Contains(t, r.word) {
			return nil, fmt.Errorf("%w: %s", embed.ErrRefused, r.word)
		}
	}
	return r.Fake.Embed(ctx, texts, query)
}
