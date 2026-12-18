package api

import (
	"errors"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"nexus/internal/agent"
	"nexus/internal/caller"
	"nexus/internal/db"
	"nexus/internal/files"
)

// Memories plugged into an agent, the cards: folders of memory/ whose covers
// (SOUL.md, IDENTITY.md and MEMORY.md) go in the agent's prompt. A memory
// has no owner: even the one with the agent's name is plugged like any other.

const maxCards = 30 // plugged into one agent

type cardView struct {
	Folder   string `json:"folder"`
	Writable bool   `json:"writable"`
}

// memory is what of the files goes in an agent's prompt, file by file, and
// the memories plugged into it.
func (s *Server) memory(_ http.ResponseWriter, r *http.Request) (any, error) {
	slug := r.PathValue("slug")
	if _, err := s.q.GetAgent(r.Context(), slug); err != nil {
		return nil, err
	}
	list, err := agent.Memory(r.Context(), s.q, s.files.Store, slug)
	if err != nil {
		return nil, err
	}
	cards, err := s.q.AgentCards(r.Context(), slug)
	if err != nil {
		return nil, err
	}
	out := struct {
		Cards  []cardView         `json:"cards"`
		Files  []agent.MemoryFile `json:"files"`
		Tokens int                `json:"tokens"` // of all the files, an estimate
	}{Cards: []cardView{}, Files: list}
	for _, c := range cards {
		out.Cards = append(out.Cards, cardView{c.Folder, c.Writable})
	}
	for _, f := range list {
		out.Tokens += f.Tokens
	}
	return out, nil
}

// cardFolder checks a memory to plug into an agent, and writes it as it is
// kept: without a / in front, with one at the end. A memory is a folder of
// memory/: files/ isn't memory.
func cardFolder(folder, slug string) (string, error) {
	folder = strings.Trim(strings.TrimSpace(folder), "/")
	if len(folder) > 298 || path.Clean(folder) != folder || !memoryFolder.MatchString(folder+"/") ||
		strings.ContainsFunc(folder, func(r rune) bool { return r < ' ' || r == '\\' }) {
		return "", fail(http.StatusBadRequest, fmt.Sprintf("%q isn't a memory: one is a folder of memory/, like memory/<name>/", folder))
	}
	return folder + "/", nil
}

// memoryFolder is the folder of a memory that can be plugged.
var memoryFolder = regexp.MustCompile(`^memory/[^/.][^/]*/$`)

// memoryCard is a memory as the Memória page shows it.
type memoryCard struct {
	Folder string `json:"folder"`
	Files  int    `json:"files"` // the files in its folder, up to the most a list shows
	// Tokens is what it puts in a prompt: its SOUL.md, IDENTITY.md and
	// MEMORY.md. An estimate.
	Tokens  int          `json:"tokens"`
	Updated *time.Time   `json:"updated"` // when one of its files last changed
	Plugged []pluggedOne `json:"plugged"` // the agents it is plugged into
	// Contents are its files, when one memory is asked for.
	Contents []memoryFile `json:"contents,omitempty"`
}

type memoryFile struct {
	files.Info
	Prompt bool `json:"prompt"` // if it goes in the prompt of who has it plugged
}

type pluggedOne struct {
	Agent    string `json:"agent"`
	Writable bool   `json:"writable"`
}

// memories lists every memory, each folder of memory/, with where each is
// plugged.
func (s *Server) memories(_ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	plugs, err := s.q.AllCards(ctx)
	if err != nil {
		return nil, err
	}
	out := []memoryCard{}
	store := s.files.Store
	one := r.URL.Query().Get("folder") // only this one, with its contents
	if one != "" {
		if !memoryFolder.MatchString(one) {
			return out, nil // not a memory
		}
		out = append(out, memoryCard{Folder: one})
	} else {
		// Every folder of memory/, and those plugged that have no file yet.
		seen := map[string]bool{}
		if store != nil {
			dir, err := store.Dir(ctx, files.MemoryDir, files.MaxList)
			if err != nil {
				return nil, err
			}
			for _, folder := range dir.Folders {
				seen[folder] = true
				out = append(out, memoryCard{Folder: folder})
			}
		}
		for _, p := range plugs {
			if !seen[p.Folder] {
				seen[p.Folder] = true
				out = append(out, memoryCard{Folder: p.Folder})
			}
		}
		slices.SortFunc(out, func(a, b memoryCard) int { return strings.Compare(a.Folder, b.Folder) })
	}
	for i := range out {
		m := &out[i]
		m.Plugged = []pluggedOne{}
		for _, p := range plugs {
			if p.Folder == m.Folder {
				m.Plugged = append(m.Plugged, pluggedOne{p.AgentSlug, p.Writable})
			}
		}
		if store == nil {
			continue
		}
		// The whole folder is the memory's, like a bucket of its own; what goes
		// in a prompt is its cover.
		var prompt []string
		for _, cover := range agent.Covers {
			prompt = append(prompt, m.Folder+cover)
		}
		list, err := store.List(ctx, m.Folder, files.MaxList)
		if err != nil {
			return nil, err
		}
		for _, f := range list {
			m.Files++
			if one != "" {
				m.Contents = append(m.Contents, memoryFile{f, slices.Contains(prompt, f.Path)})
			}
			if m.Updated == nil || f.Modified.After(*m.Updated) {
				at := f.Modified
				m.Updated = &at
			}
			if slices.Contains(prompt, f.Path) {
				got, err := store.Get(ctx, f.Path)
				if err != nil && !errors.Is(err, files.ErrNotFound) {
					return nil, err
				}
				m.Tokens += agent.PromptTokens(f.Path, got.Content)
			}
		}
	}
	return out, nil
}

// plugCards sets the memories plugged into an agent, all of them, in order.
// A folder with no MEMORY.md gets one, which is its cover. An agent that
// plugs into another asks a person first, as for another's rules.
func (s *Server) plugCards(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Cards []cardView `json:"cards"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	slug := r.PathValue("slug")
	a, err := s.q.GetAgent(r.Context(), slug)
	if err != nil {
		return nil, err
	}
	if len(in.Cards) > maxCards {
		return nil, fail(http.StatusBadRequest, fmt.Sprintf("an agent has up to %d memories plugged into it", maxCards))
	}
	seen := map[string]bool{}
	for i, c := range in.Cards {
		folder, err := cardFolder(c.Folder, slug)
		if err != nil {
			return nil, err
		}
		if seen[folder] {
			return nil, fail(http.StatusBadRequest, folder+" is there twice")
		}
		seen[folder] = true
		in.Cards[i].Folder = folder
	}
	if by := caller.Agent(r.Context()); by != "" && by != slug {
		if err := s.asks(w, r, agent.Words{
			EN: "change the memories plugged into the agent " + a.Name,
			PT: "mudar as memórias plugadas no agente " + a.Name,
		}, in); err != nil {
			return nil, err
		}
	} else if by != "" {
		// A memory plugged into an agent to read only is one it may not
		// write: taking it out, or making it writable, is a person's call.
		now, err := s.q.AgentCards(r.Context(), slug)
		if err != nil {
			return nil, err
		}
		for _, c := range now {
			if c.Writable {
				continue
			}
			kept := false
			for _, n := range in.Cards {
				kept = kept || (n.Folder == c.Folder && !n.Writable)
			}
			if !kept {
				if err := s.asks(w, r, agent.Words{
					EN: "unplug or make writable the memory " + named(c.Folder) + ", which is read-only for the agent " + a.Name,
					PT: "tirar ou liberar para escrita a memória " + named(c.Folder) + ", que está só para leitura no agente " + a.Name,
				}, in); err != nil {
					return nil, err
				}
				break
			}
		}
	}
	err = s.inTx(r.Context(), func(q *db.Queries) error {
		if err := q.DeleteAgentCards(r.Context(), slug); err != nil {
			return err
		}
		for i, c := range in.Cards {
			if err := q.AddAgentCard(r.Context(), db.AddAgentCardParams{Agent: slug, Folder: c.Folder, Writable: c.Writable, Position: int32(i)}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// A card without a cover gets one, which whoever writes there fills.
	if s.files.Store != nil {
		for _, c := range in.Cards {
			cover := c.Folder + "MEMORY.md"
			if _, err := s.files.Store.Get(r.Context(), cover); err == nil {
				continue
			}
			name := strings.TrimSuffix(c.Folder[strings.LastIndex(strings.TrimSuffix(c.Folder, "/"), "/")+1:], "/")
			text := "# " + name + "\n\nThe cover of this memory: what everyone who has it plugged must always know, short and current, with dates.\n"
			// Written as who asked, even in a folder it only reads: it is the card's cover, made with the card.
			author := files.Files{Store: s.files.Store, Agent: caller.Agent(r.Context())}
			var mistake files.Mistake
			if _, err := author.Write(r.Context(), cover, text, ""); err != nil && !errors.As(err, &mistake) {
				return nil, err
			}
		}
	}
	return s.memory(w, r)
}
