package files

import (
	"bytes"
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
}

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
	return Reader{ReadCloser: io.NopCloser(bytes.NewReader(f.Content)), Size: int64(len(f.Content)), Type: f.Type}, nil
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
