package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nexus/internal/db"
	"nexus/internal/files"
)

// Until 2026-12-15 the bucket had a folder for each kind of thing: agents/,
// shared/, cards/, skills/, whatsapp/. Now it is in two: memory/, a
// folder for each memory, and files/, for the rest. Relayout takes what is
// still in the old folders to the new ones, once, when Nexus starts: first
// what the database says of the files, then the files. Done again, after a
// failure, it goes on from where it stopped.

// teamName is the memory that was shared/: a memory like any other, plugged
// into every agent there was, since there is no memory for all.
const teamName = "equipe"

// layout takes a path of before to where it is now.
type layout struct {
	team  string            // the folder of the memory that was shared/
	cards map[string]string // a name in cards/ to its memory's folder
}

// newLayout chooses the names: a memory of cards/ or the team's one with the
// name of an agent gets a number, since memory/<slug>/ is the agent's own.
func newLayout(agents []string, cards []string) layout {
	taken := map[string]bool{}
	for _, a := range agents {
		taken[a] = true
	}
	free := func(base string) string {
		name := base
		for n := 2; taken[name]; n++ {
			name = fmt.Sprintf("%s-%d", base, n)
		}
		taken[name] = true
		return name
	}
	l := layout{cards: map[string]string{}}
	l.team = files.MemoryDir + free(teamName) + "/"
	for _, c := range cards {
		l.cards[c] = files.MemoryDir + free(c) + "/"
	}
	return l
}

// photo is an agent's photo, in its folder of before.
var photo = regexp.MustCompile(`^perfil(-[0-9a-f]+\.jpg)$`)

// path is where a file, or a folder ending in /, of before is now.
func (l layout) path(old string) string {
	top, rest, ok := strings.Cut(old, "/")
	if !ok {
		return files.WorkDir + old // a file at the top
	}
	switch top {
	case "files", "memory":
		return old
	case "agents":
		slug, inside, _ := strings.Cut(rest, "/")
		if m := photo.FindStringSubmatch(inside); m != nil {
			return files.WorkDir + "perfis/" + slug + m[1]
		}
		return files.MemoryDir + rest
	case "cards":
		name, inside, ok := strings.Cut(rest, "/")
		if folder, known := l.cards[name]; known && ok {
			return folder + inside
		}
		return files.MemoryDir + rest
	case "shared":
		switch {
		case strings.HasPrefix(rest, "perfis/"):
			return files.WorkDir + rest
		case rest == "AGENTS.md" || rest == "USER.md":
			return l.team + "MEMORY.md"
		}
		return l.team + rest
	}
	return files.WorkDir + old // skills/, whatsapp/ and any other folder
}

// oldPath is a path of before in a text, where it starts: after nothing that
// could be part of a longer path, like a URL's .../skills/.
var oldPath = regexp.MustCompile(`(^|[^\w./-])((?:agents|cards|shared|skills|whatsapp)/[^\s"'` + "`" + `()\[\]<>,;]*)`)

// rewrite changes the paths of before in a text to where they are now.
func (l layout) rewrite(text string) string {
	return oldPath.ReplaceAllStringFunc(text, func(m string) string {
		at := oldPath.FindStringSubmatchIndex(m)
		return m[:at[4]] + l.path(m[at[4]:])
	})
}

// Relayout takes the files of before to the two folders, and what the
// database says of them with them. Without a store, there is nothing to do.
func Relayout(ctx context.Context, pool *pgxpool.Pool, store files.Store) error {
	if store == nil {
		return nil
	}
	top, err := store.Dir(ctx, "", files.MaxList)
	if err != nil {
		return err
	}
	var old []string
	for _, f := range top.Folders {
		if f != files.WorkDir && f != files.MemoryDir {
			old = append(old, f)
		}
	}
	if len(old) == 0 && len(top.Files) == 0 {
		return nil
	}
	log.Printf("files: taking %d folders and %d files of the old layout to memory/ and files/", len(old), len(top.Files))
	q := db.New(pool)
	agents, err := q.ListAgents(ctx)
	if err != nil {
		return err
	}
	var taken []string
	for _, a := range agents {
		taken = append(taken, a.Slug)
	}
	if slices.Contains(old, "agents/") {
		d, err := store.Dir(ctx, "agents/", files.MaxList)
		if err != nil {
			return err
		}
		for _, f := range d.Folders {
			taken = append(taken, strings.TrimSuffix(strings.TrimPrefix(f, "agents/"), "/"))
		}
	}
	var cards []string
	if slices.Contains(old, "cards/") {
		d, err := store.Dir(ctx, "cards/", files.MaxList)
		if err != nil {
			return err
		}
		for _, f := range d.Folders {
			cards = append(cards, strings.TrimSuffix(strings.TrimPrefix(f, "cards/"), "/"))
		}
	}
	l := newLayout(taken, cards)
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		return l.data(ctx, db.New(tx), agents, slices.Contains(old, "shared/"))
	}); err != nil {
		return fmt.Errorf("files: what the database says of them: %w", err)
	}
	for _, dir := range old {
		if err := l.moveAll(ctx, store, dir); err != nil {
			return fmt.Errorf("files: taking %s: %w", dir, err)
		}
	}
	for _, f := range top.Files {
		if err := l.move(ctx, store, f.Path); err != nil {
			return fmt.Errorf("files: taking %s: %w", f.Path, err)
		}
	}
	return nil
}

// data changes what the database says of the files: where memories are
// plugged, the public files, the profiles' photos and the open sessions. Done
// twice, it changes nothing more.
func (l layout) data(ctx context.Context, q *db.Queries, agents []db.ListAgentsRow, team bool) error {
	cards, err := q.AllCards(ctx)
	if err != nil {
		return err
	}
	for _, c := range cards {
		if to := l.path(c.Folder); to != c.Folder {
			if err := q.RenameCardFolder(ctx, db.RenameCardFolderParams{FromFolder: c.Folder, ToFolder: to}); err != nil {
				return err
			}
		}
	}
	// What was for all is a memory plugged into each agent there was, that
	// each reads and writes, as before.
	for _, a := range agents {
		if !team {
			break
		}
		plugged, err := q.AgentCards(ctx, a.Slug)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(plugged, func(c db.AgentCardsRow) bool { return c.Folder == l.team }) {
			continue
		}
		if err := q.AddAgentCard(ctx, db.AddAgentCardParams{Agent: a.Slug, Folder: l.team, Writable: true, Position: int32(len(plugged))}); err != nil {
			return err
		}
	}
	public, err := q.ListPublic(ctx)
	if err != nil {
		return err
	}
	for _, p := range public {
		if to := l.path(p.Path); to != p.Path {
			if err := q.MovePublic(ctx, db.MovePublicParams{FromPath: p.Path, ToPath: to}); err != nil {
				return err
			}
		}
	}
	photos, err := q.ProfilePhotos(ctx)
	if err != nil {
		return err
	}
	for _, p := range photos {
		if to := l.path(p.Photo); to != p.Photo {
			if err := q.SetProfilePhoto(ctx, db.SetProfilePhotoParams{Handle: p.Handle, Photo: to}); err != nil {
				return err
			}
		}
	}
	// An open session keeps its files by their paths: the new ones, so that it
	// is told only what changed. What was shared/AGENTS.md and USER.md is now
	// in the team's MEMORY.md, which it is told of as new.
	sessions, err := q.OpenSessions(ctx)
	if err != nil {
		return err
	}
	for _, s := range sessions {
		var seen map[string]string
		if json.Unmarshal(s.Files, &seen) != nil {
			continue
		}
		now := map[string]string{}
		for p, v := range seen {
			if p != "shared/AGENTS.md" && p != "shared/USER.md" {
				now[l.path(p)] = v
			}
		}
		b, err := json.Marshal(now)
		if err != nil {
			return err
		}
		system := s.System
		if i := strings.Index(system, filesTitle); i >= 0 {
			system = system[:i] + l.rewrite(system[i:])
		}
		if system != s.System || !bytes.Equal(b, s.Files) {
			if err := q.SetSessionSystemFiles(ctx, db.SetSessionSystemFilesParams{ID: s.ID, System: system, Files: b}); err != nil {
				return err
			}
		}
	}
	return nil
}

// moveAll takes every file of an old folder to where it goes now.
func (l layout) moveAll(ctx context.Context, store files.Store, dir string) error {
	done := map[string]bool{}
	for {
		list, err := store.List(ctx, dir, 1000)
		if err != nil || len(list) == 0 {
			return err
		}
		for _, f := range list {
			if done[f.Path] {
				return fmt.Errorf("%s is still there after it was moved", f.Path)
			}
			done[f.Path] = true
			if err := l.move(ctx, store, f.Path); err != nil {
				return err
			}
		}
	}
}

// move takes one file to where it goes now. In a memory, the paths of before
// in a text change to the new ones, as Nexus wrote them. Where there is a
// file with other content already, it goes beside it, with a number.
func (l layout) move(ctx context.Context, store files.Store, from string) error {
	f, err := store.Get(ctx, from)
	if errors.Is(err, files.ErrNotFound) {
		return nil
	} else if err != nil {
		return err
	}
	to := l.path(from)
	text := utf8.Valid(f.Content) && (f.Type == "" || strings.HasPrefix(f.Type, "text/"))
	if text && strings.HasPrefix(to, files.MemoryDir) {
		if now := l.rewrite(string(f.Content)); now != string(f.Content) {
			f.Content, f.Author = []byte(now), seedAuthor
		}
	}
	if to == l.team+"MEMORY.md" && (from == "shared/AGENTS.md" || from == "shared/USER.md") {
		err = join(ctx, store, to, f)
	} else {
		err = put(ctx, store, to, f)
	}
	if err != nil {
		return err
	}
	if err := store.Delete(ctx, from); err != nil && !errors.Is(err, files.ErrNotFound) {
		return err
	}
	return nil
}

// put writes a file that is moved, unless it is there already.
func put(ctx context.Context, store files.Store, to string, f files.File) error {
	ext := path.Ext(to)
	base := strings.TrimSuffix(to, ext)
	for n := 2; ; n++ {
		_, err := store.Put(ctx, to, files.File{Content: f.Content, Author: f.Author, Type: f.Type})
		if !errors.Is(err, files.ErrChanged) {
			return err
		}
		there, err := store.Get(ctx, to)
		if err != nil {
			return err
		}
		if bytes.Equal(there.Content, f.Content) {
			return nil // moved before, and not deleted where it was
		}
		to = fmt.Sprintf("%s (%d)%s", base, n, ext)
	}
}

// join adds a file of before to the end of one that is now both.
func join(ctx context.Context, store files.Store, to string, f files.File) error {
	for range 10 {
		there, err := store.Get(ctx, to)
		if err != nil && !errors.Is(err, files.ErrNotFound) {
			return err
		}
		content := bytes.TrimRight(f.Content, "\n")
		if bytes.Contains(there.Content, content) {
			return nil
		}
		if len(there.Content) > 0 {
			content = append(append(bytes.TrimRight(there.Content, "\n"), "\n\n"...), content...)
			f.Author = seedAuthor
		}
		_, err = store.Put(ctx, to, files.File{Content: append(content, '\n'), Version: there.Version, Author: f.Author})
		if !errors.Is(err, files.ErrChanged) {
			return err
		}
	}
	return fmt.Errorf("%s kept changing", to)
}
