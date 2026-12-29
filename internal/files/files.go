// Package files is the agents' file storage: one bucket with two folders:
// memory/, where each memory is a folder of its own, like an
// agent's memory/<slug>/, and files/, for the rest. Everyone reads and writes
// everything, except where a memory is plugged into an agent to read only.
package files

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// MaxSize is the largest text file, in bytes: agents read files whole.
	MaxSize = 100_000
	// MaxMedia is the largest file of any kind that is read whole, like an
	// image that arrived on WhatsApp.
	MaxMedia = 20 << 20
	// MaxLarge is the largest file kept as it comes, without holding it
	// whole: a long video brought from a server.
	MaxLarge = 300 << 20
	// MaxUpload is the largest file a person sends, in parts of PartSize:
	// what comes before Nexus may refuse a long body, as Cloudflare does
	// from 100 MB on.
	MaxUpload = 5 << 30
	PartSize  = 16 << 20
	// MaxList is the most files a list shows.
	MaxList = 500
	// appendTries is how many times to append while others change the file.
	appendTries = 10
)

// The two folders of the bucket.
const (
	MemoryDir = "memory/"
	WorkDir   = "files/"
)

// MemoryOf is the folder of the memory a path is in, like memory/ana/; "" if
// it is in none.
func MemoryOf(name string) string {
	rest, ok := strings.CutPrefix(name, MemoryDir)
	i := strings.Index(rest, "/")
	if !ok || i < 1 {
		return ""
	}
	return MemoryDir + rest[:i+1]
}

// moved tells where the files of before 2026-12-15 went, for a path outside
// the two folders, as old notes have.
func moved(name string) string {
	if strings.HasPrefix(name, WorkDir) || strings.HasPrefix(name, MemoryDir) {
		return ""
	}
	return ". Since 2026-12-15 the files are in two folders: agents/<slug>/ became memory/<slug>/, cards/<name>/ became memory/<name>/, " +
		"shared/ became the memory memory/equipe/ (AGENTS.md and USER.md are in its MEMORY.md), and skills/, whatsapp/, shared/perfis/ and the rest went into files/"
}

// Errors a Store returns, and an agent can act on.
var (
	ErrNotFound = errors.New("there is no such file")
	ErrChanged  = errors.New("the file changed or already exists: read it and try again with its version")
	ErrNoUpload = errors.New("there is no such upload: it was finished, abandoned or left for more than a day; start again")
)

// File is a file's content and what is known about it.
type File struct {
	Content []byte
	Version string // changes with the content
	Author  string // the last agent that wrote it, or User
	Type    string // the media type; empty for text
}

// Reader is a file read as it comes, from anywhere in it. Close it.
type Reader struct {
	io.ReadSeekCloser
	Size int64
	Type string // the media type, as written
}

// User is the author of what people write.
const User = "user"

// Info is a file in a list.
type Info struct {
	Path     string    `json:"path"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
}

// Dir is what is right inside a folder.
type Dir struct {
	Folders []string `json:"folders"` // ending in /
	Files   []Info   `json:"files"`
	More    bool     `json:"more"` // if there was more than the limit
}

// Store keeps the files.
type Store interface {
	// List returns up to limit files whose path starts with prefix, in order.
	List(ctx context.Context, prefix string, limit int) ([]Info, error)
	// Dir returns what is right inside dir, which is "" or ends with /: up to
	// limit folders and files in all, in order.
	Dir(ctx context.Context, dir string, limit int) (Dir, error)
	Get(ctx context.Context, path string) (File, error)
	// Open reads a file as it comes, of any size: one larger than MaxMedia,
	// like a long video that arrived, can't be held whole.
	Open(ctx context.Context, path string) (Reader, error)
	// Write keeps a file of size bytes as it comes, replacing the one there,
	// whatever its version, and returns the new version.
	Write(ctx context.Context, path string, body io.ReadSeeker, size int64, f File) (string, error)
	// Begin starts a file that comes in parts, and returns the upload's id.
	// Nothing is at the path until Finish, which replaces what is there.
	Begin(ctx context.Context, path string, f File) (string, error)
	// Part keeps a part, numbered from 1: all of PartSize but the last. One
	// that is sent again replaces itself.
	Part(ctx context.Context, path, upload string, number int, data []byte) error
	// Finish makes the file of its parts, if they are size bytes in all, and
	// returns its version.
	Finish(ctx context.Context, path, upload string, size int64) (string, error)
	// Abandon forgets an upload and its parts.
	Abandon(ctx context.Context, path, upload string) error
	// Copy copies a file of any size as it is, by author or, without one, by
	// who wrote it. If there is a file at the new path, it is ErrChanged. It
	// returns the copy's version and size.
	Copy(ctx context.Context, from, to, author string) (string, int64, error)
	// Put writes the file only if it still has that version or, when the
	// version is empty, only if it doesn't exist. If not, it is ErrChanged.
	// It checks and writes at once, and returns the new version.
	Put(ctx context.Context, path string, f File) (string, error)
	// Delete removes a file, or returns ErrNotFound.
	Delete(ctx context.Context, path string) error
}

var errNoStore = mistake("file storage isn't set up")

// Files is the storage as one agent uses it, or a person without an Agent.
// Without a Store, every call fails.
type Files struct {
	Store Store
	Agent string
	// ReadOnly are folders, ending in /, where nothing is written: those of
	// the memories plugged into the agent to read only.
	ReadOnly []string
	// Only are the folders, ending in /, it reaches, if it doesn't reach
	// all: nothing is there outside them. Bounded with none reaches nothing.
	Only    []string
	Bounded bool
}

// Reaches says why a file can't be reached, or nil.
func (f Files) Reaches(name string) error {
	name, err := clean(name)
	if err != nil {
		return err
	}
	if f.Bounded && !slices.ContainsFunc(f.Only, func(dir string) bool { return strings.HasPrefix(name, dir) }) {
		return mistake("%s isn't in a memory plugged into you, which is all you reach", name)
	}
	return nil
}

func (f Files) author() string {
	if f.Agent == "" {
		return User
	}
	return f.Agent
}

// Mistake is an error for the agent to correct.
type Mistake struct{ error }

func (m Mistake) Unwrap() error { return m.error }

func mistake(format string, args ...any) error { return Mistake{fmt.Errorf(format, args...)} }

// Mistakef is a Mistake, for packages that use the files.
func Mistakef(format string, args ...any) error { return mistake(format, args...) }

func (f Files) List(ctx context.Context, prefix string) ([]Info, error) {
	if f.Store == nil {
		return nil, errNoStore
	}
	if strings.ContainsRune(prefix, 0) {
		return nil, mistake("invalid prefix")
	}
	prefix = strings.TrimPrefix(prefix, "/")
	if !f.Bounded {
		return f.Store.List(ctx, prefix, MaxList)
	}
	var out []Info
	for _, dir := range f.Only {
		at := dir
		if strings.HasPrefix(prefix, dir) {
			at = prefix
		} else if !strings.HasPrefix(dir, prefix) {
			continue
		}
		list, err := f.Store.List(ctx, at, MaxList)
		if err != nil {
			return nil, err
		}
		out = append(out, list...)
	}
	return out[:min(len(out), MaxList)], nil
}

// Dir returns what is right inside a folder, like "files/" or "" for the
// top.
func (f Files) Dir(ctx context.Context, dir string) (Dir, error) {
	if f.Store == nil {
		return Dir{}, errNoStore
	}
	dir = strings.TrimPrefix(dir, "/")
	if strings.ContainsRune(dir, 0) || (dir != "" && !strings.HasSuffix(dir, "/")) {
		return Dir{}, mistake("invalid folder")
	}
	d, err := f.Store.Dir(ctx, dir, MaxList)
	if d.Folders == nil {
		d.Folders = []string{}
	}
	if d.Files == nil {
		d.Files = []Info{}
	}
	return d, err
}

func (f Files) Read(ctx context.Context, name string) (File, error) {
	file, err := f.Text(ctx, name)
	if err != nil {
		return File{}, err
	}
	if len(file.Content) > MaxSize {
		return File{}, mistake("%s has %d bytes, and up to %d are read whole: read a passage of it, by its lines", name, len(file.Content), MaxSize)
	}
	return file, nil
}

// Text reads a text file of any size up to MaxMedia, for who shows only a
// passage of it.
func (f Files) Text(ctx context.Context, name string) (File, error) {
	if f.Store == nil {
		return File{}, errNoStore
	}
	name, err := f.at(name)
	if err != nil {
		return File{}, err
	}
	file, err := f.Store.Get(ctx, name)
	if err != nil {
		return File{}, knownAt(name, err)
	}
	if !utf8.Valid(file.Content) {
		return File{}, mistake("%s isn't a text file (%s, %d bytes): look at it with fs_look", name, mediaType(file), len(file.Content))
	}
	return file, nil
}

// Media reads a file of any kind, as it is.
func (f Files) Media(ctx context.Context, name string) (File, error) {
	if f.Store == nil {
		return File{}, errNoStore
	}
	name, err := f.at(name)
	if err != nil {
		return File{}, err
	}
	file, err := f.Store.Get(ctx, name)
	if err != nil {
		return File{}, knownAt(name, err)
	}
	file.Type = mediaType(file)
	return file, nil
}

// Open reads a file of any kind and size as it comes, to pass it on: to a
// server, or to a person who downloads it.
func (f Files) Open(ctx context.Context, name string) (Reader, error) {
	if f.Store == nil {
		return Reader{}, errNoStore
	}
	name, err := f.at(name)
	if err != nil {
		return Reader{}, err
	}
	r, err := f.Store.Open(ctx, name)
	if err != nil {
		return Reader{}, knownAt(name, err)
	}
	if r.Type == "" || strings.HasPrefix(r.Type, "text/plain") {
		r.Type = cmp.Or(mime.TypeByExtension(path.Ext(name)), r.Type, "application/octet-stream")
	}
	return r, nil
}

// mediaType is a file's type, as written or as its content looks.
func mediaType(f File) string {
	if f.Type != "" && !strings.HasPrefix(f.Type, "text/plain") {
		return f.Type
	}
	return http.DetectContentType(f.Content)
}

// Write creates a file or, with the version that was read, replaces it. It
// returns the new version.
func (f Files) Write(ctx context.Context, name, content, version string) (string, error) {
	name, err := f.writable(name)
	if err != nil {
		return "", err
	}
	if len(content) > MaxSize {
		return "", mistake("the content has %d bytes, and the limit is %d: split it into more files", len(content), MaxSize)
	}
	version, err = f.Store.Put(ctx, name, File{Content: []byte(content), Version: version, Author: f.author()})
	return version, known(err)
}

// Save writes a file of any kind, up to MaxMedia, replacing the one there,
// if any. It returns the new version.
func (f Files) Save(ctx context.Context, name string, data []byte, mediaType string) (string, error) {
	name, err := f.writable(name)
	if err != nil {
		return "", err
	}
	if len(data) > MaxMedia {
		return "", mistake("the file has %d bytes, and the limit is %d", len(data), MaxMedia)
	}
	for range appendTries {
		old, err := f.Store.Get(ctx, name)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return "", known(err)
		}
		version, err := f.Store.Put(ctx, name, File{Content: data, Version: old.Version, Author: f.author(), Type: mediaType})
		if !errors.Is(err, ErrChanged) && !errors.Is(err, ErrNotFound) {
			return version, known(err)
		}
	}
	return "", mistake("others are changing the file: try again")
}

// Keep writes a file of any kind and up to MaxLarge bytes as it comes,
// replacing the one there: one too big to hold whole, like a long video.
func (f Files) Keep(ctx context.Context, name string, body io.ReadSeeker, size int64, mediaType string) (string, error) {
	name, err := f.writable(name)
	if err != nil {
		return "", err
	}
	if size > MaxLarge {
		return "", mistake("the file has %d bytes, and the limit is %d", size, MaxLarge)
	}
	version, err := f.Store.Write(ctx, name, body, size, File{Author: f.author(), Type: mediaType})
	return version, known(err)
}

// Begin starts a file of size bytes that comes in parts, up to MaxUpload, and
// returns the upload's id. Its parts are sent with Part, in any order, and
// Finish makes the file, replacing the one there.
func (f Files) Begin(ctx context.Context, name string, size int64) (string, error) {
	name, err := f.writable(name)
	if err != nil {
		return "", err
	}
	if size <= 0 {
		return "", mistake("size is how many bytes the file has, at least 1")
	}
	if size > MaxUpload {
		return "", mistake("the file has %d bytes, and the limit is %d", size, int64(MaxUpload))
	}
	kind := TypeOf(name, nil)
	if kind == "" && mime.TypeByExtension(strings.ToLower(path.Ext(name))) == "" {
		kind = "application/octet-stream" // not known, and too big to be text to edit
	}
	upload, err := f.Store.Begin(ctx, name, File{Author: f.author(), Type: kind})
	return upload, known(err)
}

func (f Files) Part(ctx context.Context, name, upload string, number int, data []byte) error {
	name, err := f.writable(name)
	if err != nil {
		return err
	}
	if number < 1 || number > (MaxUpload+PartSize-1)/PartSize {
		return mistake("there is no part %d: the first is 1, and each has %d bytes but the last", number, PartSize)
	}
	if len(data) == 0 || len(data) > PartSize {
		return mistake("the part has %d bytes: each has %d, but the last, which has the rest", len(data), PartSize)
	}
	return known(f.Store.Part(ctx, name, upload, number, data))
}

func (f Files) Finish(ctx context.Context, name, upload string, size int64) (string, error) {
	name, err := f.writable(name)
	if err != nil {
		return "", err
	}
	version, err := f.Store.Finish(ctx, name, upload, size)
	return version, known(err)
}

func (f Files) Abandon(ctx context.Context, name, upload string) error {
	name, err := f.writable(name)
	if err != nil {
		return err
	}
	return known(f.Store.Abandon(ctx, name, upload))
}

// whole says if the parts, by their sizes in order from the first, make a
// file of size bytes.
func whole(parts []int64, size int64) error {
	var sum int64
	for i, n := range parts {
		if n != PartSize && i < len(parts)-1 {
			return mistake("part %d has %d bytes, not %d: send it again", i+1, n, PartSize)
		}
		sum += n
	}
	if sum != size {
		return mistake("the parts have %d bytes, not %d: send what is missing", sum, size)
	}
	return nil
}

// TypeOf is the media type of a file, by its name's extension or else by its
// content, if given; "" for text of any kind or what isn't known.
func TypeOf(name string, data []byte) string {
	ext := strings.ToLower(path.Ext(name))
	media := map[string]string{
		".mp4": "video/mp4", ".mov": "video/quicktime", ".webm": "video/webm", ".mp3": "audio/mpeg", ".ogg": "audio/ogg",
		".opus": "audio/ogg", ".m4a": "audio/mp4", ".aac": "audio/aac", ".wav": "audio/wav", ".jpg": "image/jpeg",
		".jpeg": "image/jpeg", ".png": "image/png", ".webp": "image/webp", ".gif": "image/gif", ".pdf": "application/pdf",
		".zip": "application/zip",
	}
	t, ok := media[ext]
	if !ok {
		t = mime.TypeByExtension(ext)
	}
	if t == "" && data != nil {
		t = http.DetectContentType(data)
	}
	if strings.HasPrefix(t, "text/") {
		return "" // kept as text, which agents read and write
	}
	return t
}

// Move takes a file of any kind to another path, as it is: its content, its
// author and its type. It refuses to replace a file that is there.
func (f Files) Move(ctx context.Context, from, to string) (string, error) {
	from, err := f.writable(from)
	if err != nil {
		return "", err
	}
	if to, err = f.writable(to); err != nil {
		return "", err
	}
	if from == to {
		return "", mistake("%s is where the file already is", to)
	}
	version, err := f.copy(ctx, from, to, "")
	if err != nil {
		return "", err
	}
	return version, known(f.Store.Delete(ctx, from))
}

// Copy writes a copy of a file of any kind at another path, as it is: its
// content and its type, by who copies. It refuses to replace a file there.
func (f Files) Copy(ctx context.Context, from, to string) (string, error) {
	from, err := f.at(from)
	if err != nil {
		return "", err
	}
	if to, err = f.writable(to); err != nil {
		return "", err
	}
	return f.copy(ctx, from, to, f.author())
}

func (f Files) copy(ctx context.Context, from, to, author string) (string, error) {
	version, _, err := f.Store.Copy(ctx, from, to, author)
	if errors.Is(err, ErrChanged) {
		return "", mistake("there is a file at %s already: choose another path, or delete it first", to)
	}
	return version, knownAt(from, err)
}

// maxFolder is the most files a folder may have to be moved, copied or
// deleted at once.
const maxFolder = 2000

// folder checks the path of a folder, which ends in /.
func folder(name string) (string, error) {
	name = strings.TrimPrefix(name, "/")
	if !strings.HasSuffix(name, "/") {
		return "", mistake("%q isn't a folder: a folder ends in /", name)
	}
	if _, err := clean(strings.TrimSuffix(name, "/")); err != nil {
		return "", err
	}
	return name, nil
}

// inFolder lists every file of a folder, up to maxFolder.
func (f Files) inFolder(ctx context.Context, dir string) ([]Info, error) {
	list, err := f.Store.List(ctx, dir, maxFolder+1)
	if err != nil {
		return nil, err
	}
	if len(list) > maxFolder {
		return nil, mistake("%s has more than %d files, the most a folder may have to be moved, copied or deleted at once", dir, maxFolder)
	}
	if len(list) == 0 {
		return nil, mistake("there is no folder %s, or it is empty", dir)
	}
	return list, nil
}

// MoveFolder takes every file of a folder to another, keeping where each is
// inside it, or CopyFolder copies them. Neither replaces a file: if any is
// at its new path already, nothing is done. They return the files' old
// paths.
func (f Files) MoveFolder(ctx context.Context, from, to string) ([]string, error) {
	return f.eachTo(ctx, from, to, f.Move)
}

func (f Files) CopyFolder(ctx context.Context, from, to string) ([]string, error) {
	return f.eachTo(ctx, from, to, f.Copy)
}

func (f Files) eachTo(ctx context.Context, from, to string, do func(context.Context, string, string) (string, error)) ([]string, error) {
	if f.Store == nil {
		return nil, errNoStore
	}
	from, err := folder(from)
	if err != nil {
		return nil, err
	}
	if to, err = folder(to); err != nil {
		return nil, err
	}
	if strings.HasPrefix(to, from) {
		return nil, mistake("%s is inside %s: a folder doesn't go into itself", to, from)
	}
	list, err := f.inFolder(ctx, from)
	if err != nil {
		return nil, err
	}
	there, err := f.Store.List(ctx, to, maxFolder+1)
	if err != nil {
		return nil, err
	}
	taken := map[string]bool{}
	for _, t := range there {
		taken[t.Path] = true
	}
	for _, i := range list {
		if taken[to+strings.TrimPrefix(i.Path, from)] {
			return nil, mistake("there is a file at %s already: choose another folder", to+strings.TrimPrefix(i.Path, from))
		}
	}
	var done []string
	for _, i := range list {
		if _, err := do(ctx, i.Path, to+strings.TrimPrefix(i.Path, from)); err != nil {
			return done, err
		}
		done = append(done, i.Path)
	}
	return done, nil
}

// DeleteFolder removes every file of a folder, and returns their paths.
func (f Files) DeleteFolder(ctx context.Context, dir string) ([]string, error) {
	if f.Store == nil {
		return nil, errNoStore
	}
	dir, err := folder(dir)
	if err != nil {
		return nil, err
	}
	if _, err := f.writable(dir + "x"); err != nil {
		return nil, err
	}
	// A folder some stores keep empty, after its last file, goes too.
	if empty, ok := f.Store.(interface{ DropEmpty(context.Context, string) }); ok {
		if list, err := f.Store.List(ctx, dir, 1); err == nil && len(list) == 0 {
			empty.DropEmpty(ctx, dir)
			return nil, nil
		}
	}
	list, err := f.inFolder(ctx, dir)
	if err != nil {
		return nil, err
	}
	var done []string
	for _, i := range list {
		if err := f.Delete(ctx, i.Path); err != nil && !errors.Is(err, ErrNotFound) {
			return done, err
		}
		done = append(done, i.Path)
	}
	return done, nil
}

// Delete removes a file.
func (f Files) Delete(ctx context.Context, name string) error {
	name, err := f.writable(name)
	if err != nil {
		return err
	}
	return known(f.Store.Delete(ctx, name))
}

// Append adds text to the end of a file, on new lines, creating it if needed.
// Nothing is lost if others append at the same time.
func (f Files) Append(ctx context.Context, name, text string) (string, error) {
	name, err := f.writable(name)
	if err != nil {
		return "", err
	}
	for range appendTries {
		file, err := f.Store.Get(ctx, name)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return "", err
		}
		content := file.Content
		if len(content) > 0 && !bytes.HasSuffix(content, []byte("\n")) {
			content = append(slices.Clone(content), '\n')
		}
		content = append(slices.Clone(content), strings.TrimSuffix(text, "\n")+"\n"...)
		if len(content) > MaxSize {
			return "", mistake("the file would have %d bytes, and the limit is %d: use another file", len(content), MaxSize)
		}
		version, err := f.Store.Put(ctx, name, File{Content: content, Version: file.Version, Author: f.author()})
		if !errors.Is(err, ErrChanged) {
			return version, known(err)
		}
	}
	return "", mistake("others are changing the file: try again")
}

func (f Files) writable(name string) (string, error) {
	if f.Store == nil {
		return "", errNoStore
	}
	name, err := f.at(name)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(name, WorkDir) && MemoryOf(name) == "" {
		return "", mistake("%s is outside the two folders of the files, where nothing is written: memory/<name>/ is a memory, like your own memory/<your slug>/, "+
			"and files/ is for the rest, like files/<subject>/%s", name, moved(name))
	}
	for _, folder := range f.ReadOnly {
		if strings.HasPrefix(name, folder) {
			return "", mistake("%s is in %s, a memory plugged into you to read only: you don't write there", name, folder)
		}
	}
	return name, nil
}

// at is clean, of a file that is reached.
func (f Files) at(name string) (string, error) {
	if err := f.Reaches(name); err != nil {
		return "", err
	}
	return clean(name)
}

// clean checks a file's path. It refuses what isn't already clean, like
// files/../memory/other/x, instead of changing it.
func clean(name string) (string, error) {
	name = strings.TrimPrefix(name, "/")
	if name == "" || len(name) > 500 || name != path.Clean(name) || strings.HasPrefix(name, "..") || strings.HasPrefix(name, "/") ||
		strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || r == '\\' || r == utf8.RuneError }) {
		return "", mistake("invalid path %q", name)
	}
	return name, nil
}

// knownAt is known, saying where an old path went.
func knownAt(name string, err error) error {
	if errors.Is(err, ErrNotFound) {
		if hint := moved(name); hint != "" {
			return mistake("%w%s", err, hint)
		}
	}
	return known(err)
}

func known(err error) error {
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrChanged) || errors.Is(err, ErrNoUpload) {
		return Mistake{err}
	}
	return err
}
