// Package skills is about skills, as in Anthropic's Agent Skills: each is a
// folder files/skills/<name>/, with a SKILL.md that starts with its
// name and description, between --- lines, and then has its instructions.
// Other files of the folder, like scripts or references, are for the agent
// to read when the instructions say so. Every agent sees the name and
// description of every skill in its prompt, and reads the rest when one fits.
package skills

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"nexus/internal/files"
)

const (
	// Dir is the folder of the skills.
	Dir = "files/skills/"
	// MaxFiles is the most files of all skills that Nexus looks through.
	MaxFiles = 5000
	// MaxDescription is how many characters of a description go in prompts.
	MaxDescription = 1024
)

// Name is a skill's name, which is its folder's: as in Agent Skills.
var Name = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// Skill is one of the skills.
type Skill struct {
	Name        string    `json:"name"`        // its folder
	Title       string    `json:"title"`       // the name in its SKILL.md, if another
	Description string    `json:"description"` // "" if SKILL.md has none
	Files       int       `json:"files"`       // in its folder, SKILL.md included
	Modified    time.Time `json:"modified"`    // of its newest file
	Missing     bool      `json:"missing"`     // it has no SKILL.md
}

// Path is where a skill's SKILL.md is.
func Path(name string) string { return Dir + name + "/SKILL.md" }

// head is what Nexus read of a SKILL.md, by its path, size and time.
type head struct {
	size     int64
	modified time.Time
	name     string
	desc     string
}

var (
	mu    sync.Mutex
	heads = map[string]head{} // SKILL.md files read before, not to read them each turn
)

// List lists the skills, in the order of their names.
func List(ctx context.Context, store files.Store) ([]Skill, error) {
	all, err := store.List(ctx, Dir, MaxFiles)
	if err != nil {
		return nil, err
	}
	var out []Skill
	for _, f := range all {
		name, rest, ok := strings.Cut(strings.TrimPrefix(f.Path, Dir), "/")
		if !ok || rest == "" {
			continue // a file right in skills/
		}
		if len(out) == 0 || out[len(out)-1].Name != name {
			out = append(out, Skill{Name: name, Missing: true})
		}
		s := &out[len(out)-1]
		s.Files++
		if f.Modified.After(s.Modified) {
			s.Modified = f.Modified
		}
		if rest != "SKILL.md" {
			continue
		}
		s.Missing = false
		h, err := read(ctx, store, f)
		if err != nil {
			return nil, err
		}
		s.Description = h.desc
		if h.name != "" && h.name != name {
			s.Title = h.name
		}
	}
	return out, nil
}

func read(ctx context.Context, store files.Store, f files.Info) (head, error) {
	mu.Lock()
	h, ok := heads[f.Path]
	mu.Unlock()
	if ok && h.size == f.Size && h.modified.Equal(f.Modified) {
		return h, nil
	}
	file, err := store.Get(ctx, f.Path)
	if err != nil {
		return head{}, fmt.Errorf("reading %s: %w", f.Path, err)
	}
	h = head{size: f.Size, modified: f.Modified}
	h.name, h.desc = Parse(string(file.Content))
	mu.Lock()
	heads[f.Path] = h
	mu.Unlock()
	return h, nil
}

// Parse reads the name and the description at the top of a SKILL.md. Without
// them, the description is its first line of text.
func Parse(content string) (name, description string) {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	if len(lines) > 0 && strings.TrimSpace(lines[0]) == "---" {
		for i := 1; i < len(lines); i++ {
			line := lines[i]
			if strings.TrimSpace(line) == "---" {
				lines = lines[i+1:]
				break
			}
			key, value, ok := strings.Cut(line, ":")
			if !ok || strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
				continue
			}
			value = strings.TrimSpace(value)
			if value == ">" || value == "|" || value == ">-" || value == "|-" {
				// A block: the indented lines that follow.
				var block []string
				for i+1 < len(lines) && (strings.HasPrefix(lines[i+1], " ") || strings.HasPrefix(lines[i+1], "\t")) {
					i++
					block = append(block, strings.TrimSpace(lines[i]))
				}
				value = strings.Join(block, " ")
			}
			value = strings.Trim(value, `"'`)
			switch strings.TrimSpace(key) {
			case "name":
				name = value
			case "description":
				description = value
			}
		}
	}
	if description == "" {
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if line != "" && !strings.HasPrefix(line, "#") && line != "---" {
				description = line
				break
			}
		}
	}
	description = strings.Join(strings.Fields(description), " ")
	if r := []rune(description); len(r) > MaxDescription {
		description = string(r[:MaxDescription]) + "…"
	}
	return name, description
}

// Index is what agents see of the skills in their prompt, and a version of
// it, which changes when it does. With no skills, both are "".
func Index(list []Skill) (text, version string) {
	list = slices.DeleteFunc(slices.Clone(list), func(s Skill) bool { return s.Missing })
	if len(list) == 0 {
		return "", ""
	}
	var sb strings.Builder
	sb.WriteString("Skills are instructions for kinds of tasks, each in a folder skills/<name>/ of the files. When one fits what you are doing, read its SKILL.md first, and then the other files of its folder that it points to. You may create and improve skills too: a SKILL.md starts with name and description between --- lines, then has the instructions.\n\n")
	for _, s := range list {
		fmt.Fprintf(&sb, "- %s: %s\n", s.Name, s.Description)
	}
	text = strings.TrimRight(sb.String(), "\n")
	sum := sha256.Sum256([]byte(text))
	return text, hex.EncodeToString(sum[:8])
}

// Create writes a new skill's SKILL.md.
func Create(ctx context.Context, f files.Files, name, description, instructions string) (string, error) {
	if !Name.MatchString(name) {
		return "", files.Mistakef("the name has lowercase letters, digits and -, up to 64")
	}
	description = strings.Join(strings.Fields(description), " ")
	if description == "" {
		return "", files.Mistakef("the description is required: it tells agents when to use the skill")
	}
	content := fmt.Sprintf("---\nname: %s\ndescription: %s\n---\n\n%s\n", name, description, strings.TrimSpace(instructions))
	return f.Write(ctx, Path(name), content, "")
}

// Delete deletes all the files of a skill, and says how many.
func Delete(ctx context.Context, f files.Files, name string) (int, error) {
	if !Name.MatchString(name) {
		return 0, files.ErrNotFound
	}
	all, err := f.Store.List(ctx, Dir+name+"/", MaxFiles)
	if err != nil {
		return 0, err
	}
	if len(all) == 0 {
		return 0, files.ErrNotFound
	}
	for _, file := range all {
		if err := f.Delete(ctx, file.Path); err != nil {
			return 0, err
		}
	}
	return len(all), nil
}
