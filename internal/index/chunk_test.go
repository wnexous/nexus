package index

import (
	"strings"
	"testing"
)

func TestSplit(t *testing.T) {
	doc := "---\ntitle: Padaria Aurora\n---\n# Padaria Aurora\n\nCliente desde 2024.\n\n## Contato\n\nPrefere orçamento por e-mail, nunca por WhatsApp.\nQuem decide é a Dona Lúcia.\n\n## Pagamento\n\n" +
		strings.Repeat("Paga no dia 10, por boleto. ", 60) + "\n\n" + strings.Repeat("Atrasou em março. ", 40) + "\n\n```\nlinha de código\n\n# não é título\n```\n"
	chunks := Split("files/clientes/padaria.md", doc, "escrito por ana em 2026-03-02")
	if len(chunks) != 3 {
		t.Fatalf("%d chunks: %+v", len(chunks), chunks)
	}
	// What is too small to stand alone goes with what follows it.
	if c := chunks[0]; c.Header != "files/clientes/padaria.md · Padaria Aurora › Pagamento\nescrito por ana em 2026-03-02" ||
		!strings.Contains(c.Body, "## Contato\n\nPrefere orçamento") || !strings.Contains(c.Body, "Cliente desde 2024.") || c.First != 1 || len(c.Body) > most {
		t.Errorf("the first: %d characters, lines %d-%d, %q", len(c.Body), c.First, c.Last, c.Header)
	}
	if c := chunks[2]; !strings.Contains(c.Body, "# não é título") || !strings.Contains(c.Header, "› Pagamento") {
		t.Errorf("the code stays whole, under its heading: %+v", c)
	}
	// Every line is in one passage, in order.
	next := 1
	for _, c := range chunks {
		if c.First < next || c.Last < c.First {
			t.Errorf("lines %d-%d after %d", c.First, c.Last, next)
		}
		next = c.Last + 1
	}

	if got := Split("notes.txt", "uma linha só", ""); len(got) != 1 || got[0].Header != "notes.txt" || got[0].Body != "uma linha só" {
		t.Errorf("a short file: %+v", got)
	}
	if got := Split("empty.md", "\n\n", ""); len(got) != 0 {
		t.Errorf("an empty file: %+v", got)
	}
}

func TestSkip(t *testing.T) {
	for name, want := range map[string]string{
		"files/a.md":        "",
		"files/tmp/a.md":    "it is in files/tmp/",
		"memory/ana/.env":   "its name looks like a secret's",
		"keys/id_ed25519":   "its name looks like a secret's",
		"media/photo.jpg":   "it is not text",
		"data/big.json":     "it is data, of more than 20 KB",
		"data/small.json":   "",
		"files/enormous.md": "it is larger than 1 MB",
	} {
		content, size := []byte("text"), 4
		switch name {
		case "media/photo.jpg":
			content = []byte{0xff, 0xd8, 0xff}
		case "data/big.json":
			size = 30_000
		case "files/enormous.md":
			size = 2 << 20
		}
		if got := Skip(name, size, content); got != want {
			t.Errorf("Skip(%s) = %q, want %q", name, got, want)
		}
	}
}
