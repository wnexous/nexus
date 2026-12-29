package files

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	s3api "github.com/aws/aws-sdk-go-v2/service/s3"
	"sync"
	"testing"
	"time"
)

var ctx = context.Background()

func isMistake(err error) bool {
	var m Mistake
	return errors.As(err, &m)
}

func TestPaths(t *testing.T) {
	f := Files{Store: &Memory{}, Agent: "ana"}
	for path, ok := range map[string]bool{
		"files/a.md": true, "/files/a/b/c.md": true, "memory/ana/notes.md": true, "files/ação 1.md": true,
		"memory/bia/x": true, "memory/ana2/x": true, // the other agents' too
		// Nothing outside the two folders.
		"a.md": false, "other/x": false, "memory/x": false, "shared/a/b/c.md": false, "memory/": false,
		"": false, "files/": false,
		"files/../agents/bia/x": false, "files/./x": false, "files//x": false,
		"../shared/x": false, "//shared/x": false, "files/a\x00": false, "files/a\nb": false, `shared\x`: false,
		"files/" + strings.Repeat("a", 500): false, "files/\xff": false,
	} {
		_, err := f.Write(ctx, path, "x", "")
		_, appendErr := f.Append(ctx, path, "x")
		if (err == nil) != ok || (appendErr == nil) != ok || (!ok && (!isMistake(err) || !isMistake(appendErr))) {
			t.Errorf("%q: write %v, append %v; want ok %v", path, err, appendErr, ok)
		}
	}
	// Everyone reads everything.
	if file, err := (Files{Store: f.Store, Agent: "bia"}).Read(ctx, "memory/ana/notes.md"); err != nil || file.Author != "ana" {
		t.Errorf("read = %+v, %v", file, err)
	}
	if err := f.Delete(ctx, "memory/bia/x"); err != nil {
		t.Error(err)
	}
	// An old path says where its file went.
	if _, err := f.Read(ctx, "agents/ana/notes.md"); err == nil || !strings.Contains(err.Error(), "agents/<slug>/ became memory/<slug>/") {
		t.Errorf("reading an old path: %v", err)
	}
	if MemoryOf("memory/ana/x/y.md") != "memory/ana/" || MemoryOf("memory/x") != "" || MemoryOf("files/memory/a/b") != "" {
		t.Error("MemoryOf is wrong")
	}
}

func TestMemory(t *testing.T) { testStore(t, &Memory{}) }

// TestS3 needs a real service, such as a local SeaweedFS:
// NEXUS_TEST_S3="http://127.0.0.1:8333 key secret" go test ./internal/files
func TestS3(t *testing.T) {
	config := strings.Fields(os.Getenv("NEXUS_TEST_S3"))
	if len(config) != 3 {
		t.Skip("NEXUS_TEST_S3 is not set")
	}
	bucket := fmt.Sprintf("nexus-test-%d", time.Now().UnixNano())
	var store *S3
	for range 2 { // the second time, the bucket exists
		var err error
		if store, err = NewS3(ctx, config[0], bucket, config[1], config[2]); err != nil {
			t.Fatal(err)
		}
	}
	testStore(t, store)
	// An upload nobody finished goes when it is old: not one of now.
	left, err := store.Begin(ctx, "files/left.bin", File{})
	if err != nil {
		t.Fatal(err)
	}
	store.tidyUploads(ctx)
	if err := store.Part(ctx, "files/left.bin", left, 1, []byte("x")); err != nil {
		t.Errorf("an upload of now is gone: %v", err)
	}
	list, err := store.client.ListMultipartUploads(ctx, &s3api.ListMultipartUploadsInput{Bucket: &store.bucket})
	if err != nil || len(list.Uploads) != 1 || time.Since(aws.ToTime(list.Uploads[0].Initiated)) > time.Minute {
		t.Errorf("uploads there are = %+v, %v", list, err)
	}
	if _, err := NewS3(ctx, config[0], bucket, config[1], "wrong"); err == nil {
		t.Error("connected with a wrong key")
	}
}

// testLarge sends a file in parts, larger than what is read whole, reads it
// from its middle, copies it and moves it.
func testLarge(t *testing.T, store Store) {
	f := Files{Store: store, Agent: "ana"}
	const path = "files/grandes/vídeo 1.mp4"
	content := make([]byte, PartSize*2+1234)
	for i := range content {
		content[i] = byte(i * 7 >> 8)
	}
	size := int64(len(content))
	upload, err := f.Begin(ctx, path, size)
	if err != nil {
		t.Fatal(err)
	}
	send := func(n int) {
		t.Helper()
		if err := f.Part(ctx, path, upload, n, content[(n-1)*PartSize:min(n*PartSize, len(content))]); err != nil {
			t.Fatal(err)
		}
	}
	send(3)
	send(1)
	if _, err := f.Finish(ctx, path, upload, size); !isMistake(err) || !strings.Contains(err.Error(), "part 2") {
		t.Errorf("finished without part 2: %v", err)
	}
	send(2)
	send(2) // again, as after an answer that was lost
	if _, err := f.Finish(ctx, path, upload, size+1); !isMistake(err) {
		t.Errorf("finished with a byte missing: %v", err)
	}
	if _, err := f.Open(ctx, path); !errors.Is(err, ErrNotFound) {
		t.Errorf("a file is there before it is finished: %v", err)
	}
	if _, err := f.Finish(ctx, path, upload, size); err != nil {
		t.Fatal(err)
	}
	if err := f.Part(ctx, path, upload, 1, content[:9]); !errors.Is(err, ErrNoUpload) || !isMistake(err) {
		t.Errorf("a part of what is finished: %v", err)
	}
	same := func(path string) {
		t.Helper()
		r, err := f.Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		if r.Size != size || r.Type != "video/mp4" {
			t.Errorf("%s has %d bytes, of type %s", path, r.Size, r.Type)
		}
		for _, at := range []int64{0, PartSize - 5, size - 10, 3} {
			got := make([]byte, 10)
			if _, err := r.Seek(at, io.SeekStart); err != nil {
				t.Fatal(err)
			}
			if _, err := io.ReadFull(r, got); err != nil || !bytes.Equal(got, content[at:at+10]) {
				t.Errorf("%s at %d = %v, %v", path, at, got, err)
			}
		}
		r.Seek(0, io.SeekStart)
		if got, err := io.ReadAll(r); err != nil || !bytes.Equal(got, content) {
			t.Errorf("%s read whole has %d bytes, %v", path, len(got), err)
		}
	}
	same(path)
	if _, err := f.Copy(ctx, path, "files/grandes/cópia+1.mp4"); err != nil {
		t.Fatal(err)
	}
	same("files/grandes/cópia+1.mp4")
	if _, err := f.Copy(ctx, path, "files/grandes/cópia+1.mp4"); !isMistake(err) || !strings.Contains(err.Error(), "already") {
		t.Errorf("a copy over a file: %v", err)
	}
	if _, err := f.Move(ctx, path, "files/grandes/b.mp4"); err != nil {
		t.Fatal(err)
	}
	same("files/grandes/b.mp4")
	if _, err := f.Open(ctx, path); !errors.Is(err, ErrNotFound) {
		t.Errorf("what moved is still there: %v", err)
	}

	gone, err := f.Begin(ctx, path, 5)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Abandon(ctx, path, gone); err != nil {
		t.Error(err)
	}
	if err := f.Part(ctx, path, gone, 1, []byte("12345")); !errors.Is(err, ErrNoUpload) {
		t.Errorf("a part of what was abandoned: %v", err)
	}
	for _, size := range []int64{0, -1, MaxUpload + 1} {
		if _, err := f.Begin(ctx, path, size); !isMistake(err) {
			t.Errorf("began a file of %d bytes: %v", size, err)
		}
	}
	if _, err := f.Begin(ctx, "outside.bin", 5); !isMistake(err) {
		t.Errorf("began outside the folders: %v", err)
	}
	if _, err := f.DeleteFolder(ctx, "files/grandes/"); err != nil {
		t.Error(err)
	}
}

func testStore(t *testing.T, store Store) {
	testLarge(t, store)
	// A folder whose files are all deleted is gone: it isn't listed empty.
	f := Files{Store: store, Agent: "ana"}
	for _, p := range []string{"files/pasta/a/b/x.md", "files/pasta/a/y.md", "files/pasta/z.md"} {
		if _, err := f.Write(ctx, p, "x", ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.DeleteFolder(ctx, "files/pasta/a/"); err != nil {
		t.Fatal(err)
	}
	if d, err := f.Dir(ctx, "files/pasta/"); err != nil || len(d.Folders) != 0 || len(d.Files) != 1 {
		t.Errorf("files/pasta/ after its folder a/ is deleted = %+v, %v", d, err)
	}
	if err := f.Delete(ctx, "files/pasta/z.md"); err != nil {
		t.Fatal(err)
	}
	if d, err := f.Dir(ctx, "files/"); err != nil || slices.Contains(d.Folders, "files/pasta/") {
		t.Errorf("files/ after pasta/ is emptied = %+v, %v", d, err)
	}
	if s3, ok := store.(*S3); ok {
		// Folders a store kept empty before, by a marker or after their last
		// file went by other means, are deleted as folders with nothing.
		raw := func(key string, put bool) {
			var err error
			if put {
				_, err = s3.client.PutObject(ctx, &s3api.PutObjectInput{Bucket: &s3.bucket, Key: aws.String(key), Body: strings.NewReader("")})
			} else {
				_, err = s3.client.DeleteObject(ctx, &s3api.DeleteObjectInput{Bucket: &s3.bucket, Key: aws.String(key)})
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		raw("files/vazia/", true)
		raw("files/velha/x", true)
		raw("files/velha/x", false)
		if d, _ := f.Dir(ctx, "files/"); len(d.Files) != 0 {
			t.Errorf("a marker is listed as a file: %+v", d)
		}
		for _, dir := range []string{"files/vazia/", "files/velha/"} {
			if _, err := f.DeleteFolder(ctx, dir); err != nil {
				t.Error(err)
			}
		}
		if d, _ := f.Dir(ctx, "files/"); slices.Contains(d.Folders, "files/vazia/") || slices.Contains(d.Folders, "files/velha/") {
			t.Errorf("an empty folder is still there: %+v", d)
		}
	}

	ana, bia := Files{Store: store, Agent: "ana"}, Files{Store: store, Agent: "bia"}
	const path = "files/clientes/ação 1.md"
	if _, err := ana.Read(ctx, path); !errors.Is(err, ErrNotFound) || !isMistake(err) {
		t.Errorf("reading what doesn't exist: %v", err)
	}
	if _, err := ana.Write(ctx, path, "x", `"abc"`); !isMistake(err) {
		t.Errorf("replacing what doesn't exist: %v", err)
	}

	first, err := ana.Write(ctx, path, "olá", "")
	if err != nil || first == "" {
		t.Fatal(first, err)
	}
	if _, err := bia.Write(ctx, path, "oops", ""); !errors.Is(err, ErrChanged) || !isMistake(err) {
		t.Errorf("creating what exists: %v", err)
	}
	file, err := bia.Read(ctx, path)
	if err != nil || string(file.Content) != "olá" || file.Version != first || file.Author != "ana" {
		t.Fatalf("read = %+v, %v; want version %s", file, err, first)
	}
	second, err := bia.Write(ctx, path, "olá 2", file.Version)
	if err != nil || second == first {
		t.Fatalf("replacing = %s, %v", second, err)
	}
	if _, err := ana.Write(ctx, path, "lost update", first); !errors.Is(err, ErrChanged) {
		t.Errorf("replacing an old version: %v", err)
	}
	if file, err := ana.Read(ctx, path); err != nil || string(file.Content) != "olá 2" || file.Version != second || file.Author != "bia" {
		t.Errorf("read = %+v, %v", file, err)
	}

	// Everyone appends and replaces at once, and nothing is lost.
	const log, writers, lines = "files/log.md", 4, 8
	var wg sync.WaitGroup
	for w := range writers {
		wg.Go(func() {
			f := Files{Store: store, Agent: fmt.Sprintf("a%d", w)}
			for l := range lines {
				for {
					if _, err := f.Append(ctx, log, fmt.Sprintf("line %d-%d", w, l)); err == nil {
						break
					} else if !isMistake(err) {
						t.Error(err)
						return
					}
				}
			}
		})
	}
	wg.Wait()
	file, err = ana.Read(ctx, log)
	if err != nil {
		t.Fatal(err)
	}
	content := string(file.Content)
	for w := range writers {
		for l := range lines {
			if strings.Count(content, fmt.Sprintf("line %d-%d\n", w, l)) != 1 {
				t.Errorf("line %d-%d isn't there once", w, l)
			}
		}
	}
	// Only one of those who create a file at once gets to.
	var created sync.Map
	for w := range writers {
		wg.Go(func() {
			if _, err := (Files{Store: store, Agent: fmt.Sprintf("a%d", w)}).Write(ctx, "files/once", "x", ""); err == nil {
				created.Store(w, true)
			} else if !isMistake(err) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	n := 0
	created.Range(func(any, any) bool { n++; return true })
	if n != 1 {
		t.Errorf("%d agents created the same file", n)
	}

	if _, err := ana.Write(ctx, "memory/ana/big", strings.Repeat("x", MaxSize), ""); err != nil {
		t.Error(err)
	}
	if _, err := ana.Write(ctx, "memory/ana/too-big", strings.Repeat("x", MaxSize+1), ""); !isMistake(err) {
		t.Errorf("too big: %v", err)
	}
	if _, err := ana.Append(ctx, "memory/ana/big", "x"); !isMistake(err) {
		t.Errorf("append past the limit: %v", err)
	}
	if _, err := ana.Append(ctx, "memory/ana/notes", "a"); err != nil {
		t.Error(err)
	}
	if _, err := ana.Write(ctx, "memory/ana/empty", "", ""); err != nil {
		t.Error(err)
	}
	if _, err := ana.Write(ctx, "memory/ana/gone", "x", ""); err != nil {
		t.Error(err)
	}
	if err := ana.Delete(ctx, "memory/ana/gone"); err != nil {
		t.Error(err)
	}
	if _, err := ana.Read(ctx, "memory/ana/gone"); !errors.Is(err, ErrNotFound) {
		t.Errorf("read after delete: %v", err)
	}
	if err := ana.Delete(ctx, "memory/ana/gone"); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete twice: %v", err)
	}

	for prefix, want := range map[string]string{
		"":             "files/clientes/ação 1.md files/log.md files/once memory/ana/big memory/ana/empty memory/ana/notes",
		"/memory/ana/": "memory/ana/big memory/ana/empty memory/ana/notes",
		"files/cl":     path,
		"nothing/":     "",
	} {
		list, err := ana.List(ctx, prefix)
		var paths []string
		for _, f := range list {
			paths = append(paths, f.Path)
		}
		if got := strings.Join(paths, " "); err != nil || got != want {
			t.Errorf("List(%q) = %s, %v; want %s", prefix, got, err, want)
		}
	}
	list, err := store.List(ctx, "memory/", 1)
	if err != nil || len(list) != 1 || list[0].Path != "memory/ana/big" || list[0].Size != MaxSize ||
		time.Since(list[0].Modified) > time.Minute {
		t.Errorf("limited list = %+v, %v", list, err)
	}

	for dir, want := range map[string]string{
		"":                "files/ memory/ |",
		"/files/":         "files/clientes/ | files/log.md files/once",
		"files/clientes/": "| " + path,
		"nothing/":        "|",
	} {
		d, err := ana.Dir(ctx, dir)
		got := strings.Join(append(d.Folders, "|"), " ")
		for _, f := range d.Files {
			got += " " + f.Path
		}
		if err != nil || got != want || d.More {
			t.Errorf("Dir(%q) = %q, %v, more %v; want %q", dir, got, err, d.More, want)
		}
	}
	for _, dir := range []string{"files", "a\x00/"} {
		if _, err := ana.Dir(ctx, dir); !isMistake(err) {
			t.Errorf("Dir(%q) = %v", dir, err)
		}
	}
	if d, err := store.Dir(ctx, "files/", 2); err != nil || !d.More || len(d.Folders)+len(d.Files) != 2 {
		t.Errorf("limited dir = %+v, %v", d, err)
	}
}

func TestFolders(t *testing.T) {
	f := Files{Store: &Memory{}, Agent: "ana"}
	for _, p := range []string{"files/a/x.md", "files/a/b/y.md", "files/c/z.md"} {
		if _, err := f.Write(ctx, p, p, ""); err != nil {
			t.Fatal(err)
		}
	}
	paths := func(prefix string) []string {
		list, err := f.List(ctx, prefix)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, i := range list {
			out = append(out, i.Path)
		}
		return out
	}
	moved, err := f.MoveFolder(ctx, "files/a/", "files/d/")
	if err != nil || len(moved) != 2 || fmt.Sprint(paths("files/d/")) != "[files/d/b/y.md files/d/x.md]" || len(paths("files/a/")) != 0 {
		t.Errorf("move = %v, %v; d/ = %v, a/ = %v", moved, err, paths("files/d/"), paths("files/a/"))
	}
	if file, err := f.Read(ctx, "files/d/b/y.md"); err != nil || string(file.Content) != "files/a/b/y.md" {
		t.Errorf("moved = %q, %v", file.Content, err)
	}
	if _, err := f.CopyFolder(ctx, "files/d/", "files/c/"); err != nil || fmt.Sprint(paths("files/c/")) != "[files/c/b/y.md files/c/x.md files/c/z.md]" || len(paths("files/d/")) != 2 {
		t.Errorf("copy: %v; c/ = %v", err, paths("files/c/"))
	}
	// Nothing replaced, nothing into itself, and a folder ends in /.
	for _, bad := range [][2]string{{"files/d/", "files/c/"}, {"files/d/", "files/d/e/"}, {"files/d", "files/e/"}, {"files/nada/", "files/e/"}, {"files/d/", "../e/"}} {
		if _, err := f.MoveFolder(ctx, bad[0], bad[1]); !isMistake(err) {
			t.Errorf("move %v: %v", bad, err)
		}
	}
	if len(paths("files/d/")) != 2 {
		t.Errorf("a refused move moved: d/ = %v", paths("files/d/"))
	}
	if _, err := f.Copy(ctx, "files/c/z.md", "files/c/x.md"); !isMistake(err) {
		t.Errorf("a copy replaced a file: %v", err)
	}
	if _, err := f.Copy(ctx, "files/c/z.md", "files/c/z2.md"); err != nil {
		t.Error(err)
	}
	deleted, err := f.DeleteFolder(ctx, "files/c/")
	if err != nil || len(deleted) != 4 || len(paths("files/c/")) != 0 {
		t.Errorf("delete = %v, %v", deleted, err)
	}

	// Where an agent only reads, nothing goes in, and nothing leaves.
	ro := Files{Store: f.Store, Agent: "ana", ReadOnly: []string{"memory/x/"}}
	if _, err := f.Write(ctx, "memory/x/a.md", "a", ""); err != nil {
		t.Fatal(err)
	}
	for _, try := range []error{
		func() error { _, err := ro.Move(ctx, "files/d/x.md", "memory/x/b.md"); return err }(),
		func() error { _, err := ro.Copy(ctx, "files/d/x.md", "memory/x/b.md"); return err }(),
		func() error { _, err := ro.MoveFolder(ctx, "files/d/", "memory/x/d/"); return err }(),
		func() error { _, err := ro.MoveFolder(ctx, "memory/x/", "files/e/"); return err }(),
		func() error { _, err := ro.DeleteFolder(ctx, "memory/x/"); return err }(),
	} {
		if !isMistake(try) {
			t.Errorf("read only: %v", try)
		}
	}
	if _, err := ro.Copy(ctx, "memory/x/a.md", "files/e/a.md"); err != nil {
		t.Errorf("copying out of what it reads: %v", err)
	}
}
