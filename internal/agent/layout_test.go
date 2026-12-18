package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"nexus/internal/db"
	"nexus/internal/files"
)

// The files of the old layout go to memory/ and files/ when Nexus starts,
// and what the database says of them goes with them.
func TestRelayout(t *testing.T) {
	_, q, pool := setup(t, nil)
	store := &files.Memory{}
	addAgent(t, q, "ana")
	addAgent(t, q, "bia")
	put := func(path, content, author string) {
		t.Helper()
		if _, err := store.Put(ctx, path, files.File{Content: []byte(content), Author: author}); err != nil {
			t.Fatal(err)
		}
	}
	put("agents/ana/SOUL.md", "Notes go in agents/ana/memory/<data>.md; see shared/AGENTS.md and https://x.com/a/skills/y.\n", "ana")
	put("agents/ana/memory/2026-12-01.md", "dia 1\n", "ana")
	put("agents/ana/perfil-ab12.jpg", "\xff\xd8jpeg", "user")
	put("agents/velho/MEMORY.md", "an agent that is gone\n", "velho")
	put("shared/AGENTS.md", "# Agentes\n\n- Seja breve.\n", "nexus")
	put("shared/USER.md", "# Pessoas\n\nJoão.\n", "wolf")
	put("shared/nota.md", "palavra\n", "user")
	put("shared/perfis/joao-1234.jpg", "\xff\xd8jpeg", "user")
	put("cards/ana/MEMORY.md", "a card named as an agent\n", "user")
	put("cards/clientes/MEMORY.md", "clientes\n", "user")
	put("skills/pdf/SKILL.md", "---\nname: pdf\n---\nskills/pdf/x.py\n", "user")
	put("whatsapp/zap/2026-12-01/a.ogg", "OggS", "")
	put("top.md", "at the top\n", "user")
	put("files/relatorio.md", "already in its place\n", "user")

	for _, c := range []db.AddAgentCardParams{
		{Agent: "bia", Folder: "cards/clientes/"}, {Agent: "bia", Folder: "agents/ana/", Writable: true, Position: 1},
	} {
		if err := q.AddAgentCard(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := q.MakePublic(ctx, db.MakePublicParams{Token: strings.Repeat("t", 26), Path: "whatsapp/zap/2026-12-01/a.ogg", MadeBy: "user"}); err != nil {
		t.Fatal(err)
	}
	for handle, photo := range map[string]string{"ana": "agents/ana/perfil-ab12.jpg", "joao": "shared/perfis/joao-1234.jpg"} {
		if err := q.SaveProfileLook(ctx, db.SaveProfileLookParams{Handle: handle, Photo: photo, Language: "en"}); err != nil {
			t.Fatal(err)
		}
	}
	system := "rules" + filesTitle + "\n## shared/USER.md\nJoão.\n\n## agents/ana/SOUL.md\nNotes go in agents/ana/memory/<data>.md\n"
	session, err := q.CreateSession(ctx, db.CreateSessionParams{AgentSlug: "ana", System: system,
		Files: json.RawMessage(`{"shared/USER.md":"v1","agents/ana/SOUL.md":"v2","skills/":"v3"}`)})
	if err != nil {
		t.Fatal(err)
	}

	for range 2 { // the second time, there is nothing to do
		if err := Relayout(ctx, pool, store); err != nil {
			t.Fatal(err)
		}
	}

	all, _ := store.List(ctx, "", 100)
	var paths []string
	for _, f := range all {
		paths = append(paths, f.Path)
	}
	want := "files/perfis/ana-ab12.jpg files/perfis/joao-1234.jpg files/relatorio.md files/skills/pdf/SKILL.md files/top.md " +
		"files/whatsapp/zap/2026-12-01/a.ogg memory/ana-2/MEMORY.md memory/ana/SOUL.md memory/ana/memory/2026-12-01.md " +
		"memory/clientes/MEMORY.md memory/equipe/MEMORY.md memory/equipe/nota.md memory/velho/MEMORY.md"
	if got := strings.Join(paths, " "); got != want {
		t.Errorf("files =\n%s\nwant\n%s", got, want)
	}
	read := func(path string) files.File {
		t.Helper()
		f, err := store.Get(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	// In a memory, the old paths of a text are the new ones, as Nexus wrote them.
	if soul := read("memory/ana/SOUL.md"); string(soul.Content) != "Notes go in memory/ana/memory/<data>.md; see memory/equipe/MEMORY.md and https://x.com/a/skills/y.\n" || soul.Author != "nexus" {
		t.Errorf("SOUL.md = %q by %s", soul.Content, soul.Author)
	}
	if note := read("memory/ana/memory/2026-12-01.md"); note.Author != "ana" {
		t.Errorf("a note moved as it was is by %s", note.Author)
	}
	if team := read("memory/equipe/MEMORY.md"); string(team.Content) != "# Agentes\n\n- Seja breve.\n\n# Pessoas\n\nJoão.\n" {
		t.Errorf("the team's cover = %q", team.Content)
	}
	if skill := read("files/skills/pdf/SKILL.md"); !strings.HasSuffix(string(skill.Content), "\nskills/pdf/x.py\n") {
		t.Errorf("a file out of memory changed: %q", skill.Content)
	}

	// Where memories were plugged, they still are; what was for all is
	// plugged into each agent.
	cards, err := q.AllCards(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(cards); got != "[{ana memory/ana/ true} {bia memory/ana/ true} {bia memory/bia/ true} {bia memory/clientes/ false} {ana memory/equipe/ true} {bia memory/equipe/ true}]" {
		t.Errorf("cards = %s", got)
	}
	if p, err := q.PublicByToken(ctx, strings.Repeat("t", 26)); err != nil || p.Path != "files/whatsapp/zap/2026-12-01/a.ogg" {
		t.Errorf("public = %+v, %v", p, err)
	}
	photos, _ := q.ProfilePhotos(ctx)
	if got := fmt.Sprint(photos); got != "[{ana files/perfis/ana-ab12.jpg} {joao files/perfis/joao-1234.jpg}]" && got != "[{joao files/perfis/joao-1234.jpg} {ana files/perfis/ana-ab12.jpg}]" {
		t.Errorf("photos = %s", got)
	}
	s, err := q.GetSession(ctx, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	var seen map[string]string
	json.Unmarshal(s.Files, &seen)
	if fmt.Sprint(seen) != "map[files/skills/:v3 memory/ana/SOUL.md:v2]" {
		t.Errorf("files seen = %v", seen)
	}
	if want := "rules" + filesTitle + "\n## memory/equipe/MEMORY.md\nJoão.\n\n## memory/ana/SOUL.md\nNotes go in memory/ana/memory/<data>.md\n"; s.System != want {
		t.Errorf("system = %q", s.System)
	}
}

// A move cut halfway goes on: a file at both places goes from the old one,
// and one with other content at the new place keeps both.
func TestRelayoutAgain(t *testing.T) {
	_, _, pool := setup(t, nil)
	store := &files.Memory{}
	for path, content := range map[string]string{
		"agents/ana/a.md": "same\n", "memory/ana/a.md": "same\n",
		"agents/ana/b.md": "old\n", "memory/ana/b.md": "new\n",
	} {
		store.Put(ctx, path, files.File{Content: []byte(content)})
	}
	if err := Relayout(ctx, pool, store); err != nil {
		t.Fatal(err)
	}
	all, _ := store.List(ctx, "", 100)
	var got []string
	for _, f := range all {
		c, _ := store.Get(ctx, f.Path)
		got = append(got, f.Path+"="+strings.TrimSpace(string(c.Content)))
	}
	if strings.Join(got, " ") != "memory/ana/a.md=same memory/ana/b (2).md=old memory/ana/b.md=new" {
		t.Errorf("files = %v", got)
	}
}
