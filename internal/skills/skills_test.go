package skills

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"nexus/internal/files"
	"nexus/internal/web"
)

var ctx = context.Background()

func TestParse(t *testing.T) {
	for content, want := range map[string][2]string{
		"---\nname: pdf\ndescription: \"Read and fill PDFs.\"\nlicense: x\n---\n# PDF\nUse it.": {"pdf", "Read and fill PDFs."},
		"---\nname: docx\ndescription: >\n  Make Word\n  documents.\nother: 1\n---\nbody":       {"docx", "Make Word documents."},
		"# Title\n\nFirst   line of text.\nSecond.":                                             {"", "First line of text."},
	} {
		if name, desc := Parse(content); name != want[0] || desc != want[1] {
			t.Errorf("Parse(%q) = %q, %q", content, name, desc)
		}
	}
}

func TestListAndIndex(t *testing.T) {
	store := &files.Memory{}
	f := files.Files{Store: store, Agent: "ana"}
	if text, version := Index(nil); text != "" || version != "" {
		t.Errorf("no skills: %q %q", text, version)
	}
	if _, err := Create(ctx, f, "pdf", " Read and\nfill PDFs. ", "Use pypdf."); err != nil {
		t.Fatal(err)
	}
	if _, err := Create(ctx, f, "Bad Name", "x", ""); err == nil {
		t.Error("a bad name was taken")
	}
	if _, err := Create(ctx, f, "pdf", "again", ""); err == nil {
		t.Error("a skill was created twice")
	}
	store.Put(ctx, "files/skills/pdf/scripts/fill.py", files.File{Content: []byte("print(1)")})
	store.Put(ctx, "files/skills/half/notes.md", files.File{Content: []byte("no SKILL.md")})
	store.Put(ctx, "files/skills/README.md", files.File{Content: []byte("not a skill")})
	list, err := List(ctx, store)
	if err != nil || len(list) != 2 || list[0].Name != "half" || !list[0].Missing || list[1].Name != "pdf" || list[1].Files != 2 ||
		list[1].Description != "Read and fill PDFs." || list[1].Missing {
		t.Fatalf("list = %+v, %v", list, err)
	}
	f1, _ := store.Get(ctx, "files/skills/pdf/SKILL.md")
	if string(f1.Content) != "---\nname: pdf\ndescription: Read and fill PDFs.\n---\n\nUse pypdf.\n" {
		t.Errorf("SKILL.md = %q", f1.Content)
	}
	text, v1 := Index(list)
	if !strings.HasSuffix(text, "\n\n- pdf: Read and fill PDFs.") || strings.Contains(text, "half") || v1 == "" {
		t.Errorf("index = %q %q", text, v1)
	}
	// A change of the description changes the version.
	store.Put(ctx, "files/skills/pdf/SKILL.md", files.File{Content: []byte("---\nname: pdf\ndescription: PDFs.\n---\n"), Version: f1.Version})
	list, _ = List(ctx, store)
	if _, v2 := Index(list); v2 == v1 {
		t.Error("same version after a change")
	}
	if n, err := Delete(ctx, f, "pdf"); err != nil || n != 2 {
		t.Errorf("delete = %d, %v", n, err)
	}
	if list, _ := List(ctx, store); len(list) != 1 {
		t.Errorf("after delete: %+v", list)
	}
}

func TestImport(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		file := func(path string) map[string]any {
			return map[string]any{"path": path, "type": "file", "size": 10, "download_url": server.URL + "/raw/" + path}
		}
		switch r.URL.Path + "?" + r.URL.RawQuery {
		case "/repos/acme/skills/contents/skills/pdf?ref=main":
			json.NewEncoder(w).Encode([]any{file("skills/pdf/SKILL.md"), map[string]any{"path": "skills/pdf/scripts", "type": "dir"}})
		case "/repos/acme/skills/contents/skills/pdf/scripts?ref=main":
			json.NewEncoder(w).Encode([]any{file("skills/pdf/scripts/fill.py")})
		case "/repos/acme/skills/contents/skills/none?ref=main":
			json.NewEncoder(w).Encode([]any{file("skills/none/README.md")})
		case "/raw/skills/pdf/SKILL.md?":
			fmt.Fprint(w, "---\nname: pdf-tools\ndescription: PDFs.\n---\nRun scripts/fill.py.")
		case "/raw/skills/pdf/scripts/fill.py?":
			fmt.Fprint(w, "print('fill')")
		default:
			w.WriteHeader(404)
			fmt.Fprint(w, `{"message":"Not Found"}`)
		}
	}))
	defer server.Close()
	oldAPI, oldClient := GitHubAPI, web.Client
	GitHubAPI, web.Client = server.URL, server.Client()
	defer func() { GitHubAPI, web.Client = oldAPI, oldClient }()

	store := &files.Memory{}
	f := files.Files{Store: store}
	s, err := Import(ctx, f, "https://github.com/acme/skills/tree/main/skills/pdf", "")
	if err != nil || s.Name != "pdf-tools" || s.Files != 2 || s.Description != "PDFs." {
		t.Fatalf("import = %+v, %v", s, err)
	}
	if got, err := store.Get(ctx, "files/skills/pdf-tools/scripts/fill.py"); err != nil || string(got.Content) != "print('fill')" || got.Author != "user" {
		t.Errorf("script = %+v, %v", got, err)
	}
	if _, err := Import(ctx, f, "https://github.com/acme/skills/blob/main/skills/pdf/SKILL.md", ""); err == nil || !strings.Contains(err.Error(), "already a skill pdf-tools") {
		t.Errorf("again: %v", err)
	}
	if s, err := Import(ctx, f, "https://github.com/acme/skills/blob/main/skills/pdf/SKILL.md", "pdf2"); err != nil || s.Name != "pdf2" {
		t.Errorf("named: %+v, %v", s, err)
	}
	for url, want := range map[string]string{
		"https://github.com/acme/skills/tree/main/skills/none": "no SKILL.md",
		"https://github.com/acme/skills/tree/main/skills/gone": "404",
		"https://gitlab.com/acme/skills":                       "a folder of a repository on GitHub",
	} {
		if _, err := Import(ctx, f, url, ""); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", url, err)
		}
	}
}
