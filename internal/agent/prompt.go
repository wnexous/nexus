package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"nexus/internal/db"
	"nexus/internal/files"
	"nexus/internal/skills"
)

// maxPromptFile is how many characters of each prompt file go in the prompt.
const maxPromptFile = 20_000

// Covers are the files of a memory that go in the prompt of every agent it
// is plugged into, as the default rules describe them. A memory has no
// owner: the one with an agent's name is plugged into it like any other.
var Covers = []string{"SOUL.md", "IDENTITY.md", "MEMORY.md"}

// promptFile is one as it is now; without a version, it doesn't exist.
type promptFile struct {
	path, version, author, content string
	// card is the folder of the memory plugged into the agent that this is
	// a cover of; "" for the index of the skills.
	card     string
	writable bool // of a card: the agent may write in its folder
}

// label is what the prompt says of a file besides its path.
func (f promptFile) label() string {
	switch {
	case f.card == "":
		return ""
	case f.writable:
		return " (a memory plugged into you, which you read and write: the rest of " + f.card + " you read and search with the fs tools)"
	}
	return " (a memory plugged into you, to read only: the rest of " + f.card + " you read and search with the fs tools, and you don't write there)"
}

func (r *Runner) promptFiles(ctx context.Context, q *db.Queries, slug string) ([]promptFile, error) {
	return promptFiles(ctx, q, r.Files, slug)
}

// promptFiles are the files of an agent's prompt as they are now: the covers
// of each memory plugged into it, in order, and the index of the skills.
func promptFiles(ctx context.Context, q *db.Queries, store files.Store, slug string) ([]promptFile, error) {
	cards, err := q.AgentCards(ctx, slug)
	if err != nil {
		return nil, err
	}
	var out []promptFile
	for _, c := range cards {
		for _, name := range Covers {
			out = append(out, promptFile{path: c.Folder + name, card: c.Folder, writable: c.Writable})
		}
	}
	if store == nil {
		return out, nil
	}
	for i := range out {
		f := &out[i]
		file, err := store.Get(ctx, f.path)
		if err != nil && !errors.Is(err, files.ErrNotFound) {
			return nil, fmt.Errorf("reading %s: %w", f.path, err)
		}
		f.version, f.author, f.content = file.Version, file.Author, shorten(f.path, file.Content)
	}
	if me, err := q.GetAgent(ctx, slug); err != nil {
		return nil, err
	} else if me.Service {
		for i := range out {
			out[i].writable = false // see service.go
		}
		return out, nil // skills are for work it doesn't do
	}
	// The skills come as one more file: their index, which changes when
	// any of their names or descriptions does.
	list, err := skills.List(ctx, store)
	if err != nil {
		return nil, fmt.Errorf("listing the skills: %w", err)
	}
	text, version := skills.Index(list)
	out = append(out, promptFile{path: skills.Dir, version: version, content: shorten(skills.Dir, []byte(text))})
	return out, nil
}

// PromptTokens is an estimate of what a file of a prompt takes there: one
// token for each 4 characters of what goes in, which is cut when long.
func PromptTokens(path string, content []byte) int {
	return (utf8.RuneCountInString(shorten(path, content)) + 3) / 4
}

// readOnly are the folders of the memories plugged into an agent to read only.
func readOnly(fs []promptFile) []string {
	var out []string
	for _, f := range fs {
		if f.card != "" && !f.writable {
			out = append(out, f.card)
		}
	}
	return out
}

// MemoryFile is a file of an agent's prompt, and what it takes there.
type MemoryFile struct {
	Path     string `json:"path"`
	Card     string `json:"card"`     // the folder of the memory plugged into the agent; "" for the skills
	Writable bool   `json:"writable"` // of a card: the agent may write in its folder
	Exists   bool   `json:"exists"`
	Chars    int    `json:"chars"`  // of what goes in the prompt, which is cut when long
	Tokens   int    `json:"tokens"` // an estimate: one for each 4 characters
}

// Memory is what of the files goes in an agent's prompt now, file by file.
func Memory(ctx context.Context, q *db.Queries, store files.Store, slug string) ([]MemoryFile, error) {
	fs, err := promptFiles(ctx, q, store, slug)
	if err != nil {
		return nil, err
	}
	out := make([]MemoryFile, 0, len(fs))
	for _, f := range fs {
		if f.version == "" && f.card != "" && !strings.HasSuffix(f.path, "/MEMORY.md") {
			continue // a SOUL.md or IDENTITY.md a memory hasn't
		}
		m := MemoryFile{Path: f.path, Card: f.card, Writable: f.writable, Exists: f.version != ""}
		if m.Exists {
			m.Chars = utf8.RuneCountInString(f.content)
			m.Tokens = (m.Chars + 3) / 4
		}
		out = append(out, m)
	}
	return out, nil
}

// shorten keeps the start and the end of a long file.
func shorten(path string, b []byte) string {
	if !utf8.Valid(b) {
		return "(not text, so left out)"
	}
	s := strings.TrimRight(string(b), "\n")
	if utf8.RuneCountInString(s) <= maxPromptFile {
		return s
	}
	r := []rune(s)
	return string(r[:maxPromptFile*3/4]) + "\n[... cut here: read " + path + " for all of it ...]\n" +
		string(r[len(r)-maxPromptFile/4:])
}

// versions is what a session keeps of its files, to see later what changed.
func versions(fs []promptFile) json.RawMessage {
	m := map[string]string{}
	for _, f := range fs {
		if f.version != "" {
			m[f.path] = f.version
		}
	}
	b, _ := json.Marshal(m)
	return b
}

// filesTitle is where the files start in a session's prompt: what comes
// before it is the agent's own, its rules and instructions.
const filesTitle = "\n\n# Your files, as they were when this session started\n"

// retune brings the session to the agent and its engine as they are now: its
// rules, instructions, provider, model or effort may have changed since the session
// started, and a change counts at the agent's next turn, or when a turn that
// waits goes on. The files in the prompt stay as they were: their changes
// are told apart. It returns what to tell the model; "" if nothing changed
// that it should know.
func (run *run) retune(ctx context.Context) (string, error) {
	agent, engine, session := run.agent, run.engine, run.session
	own, rest := session.System, ""
	if i := strings.Index(own, filesTitle); i >= 0 {
		own, rest = own[:i], own[i:]
	}
	now := system(agent, nil)
	provider := *engine.ProviderSlug // plugged: begin leaves an unplugged agent
	model := session.ProviderSlug != provider || session.Model != engine.Model
	if own == now && !model && session.Effort == engine.Effort {
		return "", nil
	}
	var err error
	if run.session, err = run.q.RetuneSession(ctx, db.RetuneSessionParams{
		ID: session.ID, System: now + rest, ProviderSlug: provider, Model: engine.Model, Effort: engine.Effort, Plain: model,
	}); err != nil {
		return "", err
	}
	var note string
	// On the SDK a conversation that recorded its prompt keeps the old one at
	// the top: the turn tells the new one in a message (see promptNote).
	recorded := engine.Kind == kindClaude && session.EnginePrompt != ""
	if own != now && !recorded {
		note += nexus + "Your rules or instructions were changed since your last turn. The ones at the top of this conversation are the current ones: follow them from now on, even where you did otherwise before.\n\n"
	}
	if model {
		note += fmt.Sprintf("%sYou were moved to another model since your last turn: %s, of %s (before: %s, of %s). What you wrote and did before is in this conversation; your reasoning of then was not kept.\n\n",
			nexus, engine.Model, provider, session.Model, session.ProviderSlug)
	}
	return note, nil
}

// plain is an assistant's message without what only the model that wrote it
// can read, like its reasoning: what it said and the tools it called. Other
// messages stay as they are.
func plain(message json.RawMessage) json.RawMessage {
	var m struct {
		Role      string          `json:"role"`
		Content   json.RawMessage `json:"content"`
		ToolCalls json.RawMessage `json:"tool_calls,omitempty"`
	}
	if json.Unmarshal(message, &m) != nil || m.Role != "assistant" {
		return message
	}
	if len(m.Content) == 0 {
		m.Content = json.RawMessage(`""`)
	}
	b, err := json.Marshal(m)
	if err != nil {
		return message
	}
	return b
}

// system is the prompt of a new session: the agent's rules, which can be
// changed, and its instructions.
func system(agent db.Agent, fs []promptFile) string {
	var sb strings.Builder
	sb.WriteString(strings.TrimRight(agent.Rules, "\n") + "\n\nYour slug is " + agent.Slug + ".\nYour instructions:\n" + agent.Prompt)
	title := filesTitle
	for _, f := range fs {
		if f.version != "" {
			fmt.Fprintf(&sb, "%s\n## %s%s\n%s\n", title, f.path, f.label(), f.content)
			title = ""
		}
	}
	return sb.String()
}

// changes tells a session of the files that someone else changed since it saw
// them; "" if none did.
func changes(seen json.RawMessage, fs []promptFile, agent string) string {
	var old map[string]string
	json.Unmarshal(seen, &old) // nothing seen, if it fails
	var sb strings.Builder
	head := func() {
		if sb.Len() == 0 {
			sb.WriteString("Files of your prompt that changed since you last saw them:\n")
		}
	}
	present := map[string]bool{}
	for _, f := range fs {
		present[f.path] = true
		if f.version == old[f.path] || (f.version != "" && f.author == agent) {
			continue
		}
		head()
		if f.version == "" {
			fmt.Fprintf(&sb, "\n## %s%s\n(deleted)\n", f.path, f.label())
		} else if f.author == "" {
			fmt.Fprintf(&sb, "\n## %s%s\n%s\n", f.path, f.label(), f.content)
		} else {
			fmt.Fprintf(&sb, "\n## %s%s (written by %s)\n%s\n", f.path, f.label(), f.author, f.content)
		}
	}
	// A memory that was unplugged: what it said no longer counts.
	for _, path := range slices.Sorted(maps.Keys(old)) {
		if !present[path] {
			head()
			fmt.Fprintf(&sb, "\n## %s\n(no longer plugged into you: what it said above no longer counts for you)\n", path)
		}
	}
	if sb.Len() > 0 {
		sb.WriteString("\n")
	}
	return sb.String()
}
