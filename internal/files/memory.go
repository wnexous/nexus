package files

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"sync"
	"time"
)

// Memory is a Store for tests.
type Memory struct {
	mu    sync.Mutex
	files map[string]File
	times map[string]time.Time
	count int
	// uploads are those that come in parts, by id.
	uploads map[string]*upload
}

type upload struct {
	path  string
	file  File
	parts map[int][]byte
}

func (m *Memory) Begin(_ context.Context, path string, f File) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.uploads == nil {
		m.uploads = map[string]*upload{}
	}
	m.count++
	id := fmt.Sprintf("u%d", m.count)
	m.uploads[id] = &upload{path, f, map[int][]byte{}}
	return id, nil
}

func (m *Memory) Part(_ context.Context, path, id string, number int, data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	u := m.uploads[id]
	if u == nil || u.path != path {
		return ErrNoUpload
	}
	u.parts[number] = bytes.Clone(data)
	return nil
}

func (m *Memory) Finish(ctx context.Context, path, id string, size int64) (string, error) {
	m.mu.Lock()
	u := m.uploads[id]
	m.mu.Unlock()
	if u == nil || u.path != path {
		return "", ErrNoUpload
	}
	var content []byte
	var sizes []int64
	for n := 1; n <= len(u.parts); n++ {
		if u.parts[n] == nil {
			return "", mistake("part %d is missing: send it", n)
		}
		content = append(content, u.parts[n]...)
		sizes = append(sizes, int64(len(u.parts[n])))
	}
	if err := whole(sizes, size); err != nil {
		return "", err
	}
	if err := m.Abandon(ctx, path, id); err != nil {
		return "", err
	}
	return m.Write(ctx, path, bytes.NewReader(content), size, u.file)
}

func (m *Memory) Abandon(_ context.Context, path, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if u := m.uploads[id]; u == nil || u.path != path {
		return ErrNoUpload
	}
	delete(m.uploads, id)
	return nil
}

func (m *Memory) Copy(ctx context.Context, from, to, author string) (string, int64, error) {
	f, err := m.Get(ctx, from)
	if err != nil {
		return "", 0, err
	}
	version, err := m.Put(ctx, to, File{Content: f.Content, Author: cmp.Or(author, f.Author), Type: f.Type})
	return version, int64(len(f.Content)), err
}

// held is a file in memory, read as one that comes.
type held struct{ *bytes.Reader }

func (held) Close() error { return nil }

func (m *Memory) List(_ context.Context, prefix string, limit int) ([]Info, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Info
	for path, f := range m.files {
		if strings.HasPrefix(path, prefix) {
			out = append(out, Info{path, int64(len(f.Content)), m.times[path]})
		}
	}
	slices.SortFunc(out, func(a, b Info) int { return strings.Compare(a.Path, b.Path) })
	return out[:min(len(out), limit)], nil
}

func (m *Memory) Dir(ctx context.Context, dir string, limit int) (Dir, error) {
	all, err := m.List(ctx, dir, math.MaxInt)
	var d Dir
	for _, f := range all {
		rest := strings.TrimPrefix(f.Path, dir)
		i := strings.IndexByte(rest, '/')
		if i >= 0 && slices.Contains(d.Folders, dir+rest[:i+1]) {
			continue
		}
		if len(d.Folders)+len(d.Files) == limit {
			d.More = true
			break
		}
		if i >= 0 {
			d.Folders = append(d.Folders, dir+rest[:i+1])
		} else {
			d.Files = append(d.Files, f)
		}
	}
	return d, err
}

func (m *Memory) Get(_ context.Context, path string) (File, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, ok := m.files[path]
	if !ok {
		return File{}, ErrNotFound
	}
	return f, nil
}

func (m *Memory) Open(ctx context.Context, path string) (Reader, error) {
	f, err := m.Get(ctx, path)
	if err != nil {
		return Reader{}, err
	}
	return Reader{ReadSeekCloser: held{bytes.NewReader(f.Content)}, Size: int64(len(f.Content)), Type: f.Type}, nil
}

func (m *Memory) Write(ctx context.Context, path string, body io.ReadSeeker, size int64, f File) (string, error) {
	content, err := io.ReadAll(io.LimitReader(body, size+1))
	if err != nil {
		return "", err
	}
	if int64(len(content)) != size {
		return "", fmt.Errorf("%s: %d bytes, not %d", path, len(content), size)
	}
	m.mu.Lock()
	old := m.files[path].Version
	m.mu.Unlock()
	f.Content, f.Version = content, old
	return m.Put(ctx, path, f)
}

func (m *Memory) Put(_ context.Context, path string, f File) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if old, ok := m.files[path]; !ok && f.Version != "" {
		return "", ErrNotFound
	} else if old.Version != f.Version {
		return "", ErrChanged
	}
	if m.files == nil {
		m.files, m.times = map[string]File{}, map[string]time.Time{}
	}
	m.times[path] = time.Now().UTC().Truncate(time.Millisecond)
	m.count++
	f.Version = fmt.Sprintf(`"v%d"`, m.count)
	m.files[path] = f
	return f.Version, nil
}

func (m *Memory) Delete(_ context.Context, path string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.files[path]; !ok {
		return ErrNotFound
	}
	delete(m.files, path)
	delete(m.times, path)
	return nil
}
