package index

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"nexus/internal/db"
	"nexus/internal/embed"
	"nexus/internal/files"
)

const (
	// sweepEvery is how often the whole bucket is compared with the index,
	// for what was written or deleted without going through Nexus.
	sweepEvery = 10 * time.Minute
	// settle is how long a changed file waits before it is indexed, so that
	// a burst of writes is indexed once.
	settle = 3 * time.Second
	// batch is how many passages go to the model at once.
	batch = 8
	// dirLimit is the most entries read of one folder.
	dirLimit = 10_000
)

// Index keeps the index of the files of a store. Embed may be nil: then
// passages are found by their words only.
type Index struct {
	Pool  *pgxpool.Pool
	Store files.Store
	Embed embed.Embedder

	wake chan struct{}
}

// New returns the index of a store, which may be nil: then it does nothing.
func New(pool *pgxpool.Pool, store files.Store, embedder embed.Embedder) *Index {
	return &Index{Pool: pool, Store: store, Embed: embedder, wake: make(chan struct{}, 1)}
}

// Watch returns the store through which Nexus writes: what is written or
// deleted through it is indexed at once, not at the next sweep.
func (x *Index) Watch() files.Store {
	if x.Store == nil {
		return nil
	}
	return &watched{Store: x.Store, x: x}
}

type watched struct {
	files.Store
	x *Index
}

func (w *watched) Put(ctx context.Context, path string, f files.File) (string, error) {
	version, err := w.Store.Put(ctx, path, f)
	if err == nil {
		// Not the size and time the sweep sees: only something else, so that it is stale.
		w.x.changed(ctx, path, "written "+version, int64(len(f.Content)))
	}
	return version, err
}

func (w *watched) Write(ctx context.Context, path string, body io.ReadSeeker, size int64, f files.File) (string, error) {
	version, err := w.Store.Write(ctx, path, body, size, f)
	if err == nil {
		w.x.changed(ctx, path, "written "+version, size)
	}
	return version, err
}

func (w *watched) Finish(ctx context.Context, path, upload string, size int64) (string, error) {
	version, err := w.Store.Finish(ctx, path, upload, size)
	if err == nil {
		w.x.changed(ctx, path, "written "+version, size)
	}
	return version, err
}

func (w *watched) Copy(ctx context.Context, from, to, author string) (string, int64, error) {
	version, size, err := w.Store.Copy(ctx, from, to, author)
	if err == nil {
		w.x.changed(ctx, to, "written "+version, size)
	}
	return version, size, err
}

func (w *watched) Delete(ctx context.Context, path string) error {
	err := w.Store.Delete(ctx, path)
	if err == nil {
		if err := db.New(w.x.Pool).ForgetFile(context.WithoutCancel(ctx), path); err != nil {
			log.Printf("index: forgetting %s: %v", path, err)
		}
	}
	return err
}

// DropEmpty passes on to a store that keeps a folder after its last file,
// like SeaweedFS, to remove it.
func (w *watched) DropEmpty(ctx context.Context, dir string) {
	if s, ok := w.Store.(interface{ DropEmpty(context.Context, string) }); ok {
		s.DropEmpty(ctx, dir)
	}
}

func (x *Index) changed(ctx context.Context, path, seen string, size int64) {
	err := db.New(x.Pool).SeeFile(context.WithoutCancel(ctx), db.SeeFileParams{Path: path, Seen: seen, Size: size})
	if err != nil {
		log.Printf("index: %s changed: %v", path, err) // the sweep finds it
		return
	}
	select {
	case x.wake <- struct{}{}:
	default:
	}
}

// Run keeps the index true to the bucket until ctx is done: it indexes what
// changed, sweeps the bucket now and then, and makes the vectors that are
// missing. Its failures are logged and tried again: the index is behind
// then, never wrong for long.
func (x *Index) Run(ctx context.Context) error {
	if x.Store == nil {
		<-ctx.Done()
		return nil
	}
	sweep := time.NewTimer(0)
	defer sweep.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-sweep.C:
			if err := x.Sweep(ctx); err != nil && ctx.Err() == nil {
				log.Printf("index: sweep: %v", err)
			}
			sweep.Reset(sweepEvery)
		case <-x.wake:
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(settle):
			}
		}
		if err := x.Catch(ctx); err != nil && ctx.Err() == nil {
			log.Printf("index: %v", err)
		}
	}
}

// signature is a file as a listing shows it.
func signature(f files.Info) string {
	return fmt.Sprintf("%d %d", f.Size, f.Modified.UnixNano())
}

// Sweep compares the whole bucket with the index: files that are new or
// changed become stale, and those that are gone are forgotten.
func (x *Index) Sweep(ctx context.Context) error {
	q := db.New(x.Pool)
	known, err := q.IndexedPaths(ctx)
	if err != nil {
		return err
	}
	seen := map[string]string{}
	for _, k := range known {
		seen[k.Path] = k.Seen
	}
	var walk func(dir string) error
	walk = func(dir string) error {
		d, err := x.Store.Dir(ctx, dir, dirLimit)
		if err != nil {
			return err
		}
		for _, f := range d.Files {
			sig, was := signature(f), seen[f.Path]
			delete(seen, f.Path)
			if was == sig || strings.HasPrefix(was, "written ") {
				continue // as it was, or already known to have changed
			}
			if err := q.SeeFile(ctx, db.SeeFileParams{Path: f.Path, Seen: sig, Size: f.Size, Modified: &f.Modified}); err != nil {
				return err
			}
		}
		for _, folder := range d.Folders {
			if err := walk(folder); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(""); err != nil {
		return err
	}
	for path := range seen {
		if err := q.ForgetFile(ctx, path); err != nil {
			return err
		}
	}
	return nil
}

// Catch indexes every stale file, and then makes the missing vectors.
func (x *Index) Catch(ctx context.Context) error {
	q := db.New(x.Pool)
	for {
		stale, err := q.StaleFiles(ctx, 100)
		if err != nil {
			return err
		}
		for _, path := range stale {
			if err := x.indexFile(ctx, q, path); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
		}
		if len(stale) < 100 {
			break
		}
	}
	return x.embedMissing(ctx, q)
}

// indexFile makes a file's passages again, from the file as it is.
func (x *Index) indexFile(ctx context.Context, q *db.Queries, path string) error {
	list, err := x.Store.List(ctx, path, 1)
	if err != nil {
		return err
	}
	if len(list) == 0 || list[0].Path != path {
		return q.ForgetFile(ctx, path) // gone meanwhile
	}
	info := list[0]
	was, err := q.SeenOf(ctx, path)
	if err != nil {
		return err
	}
	done := db.FileIndexedParams{Path: path, Version: signature(info), Was: was, Size: info.Size, Modified: &info.Modified}
	var chunks []Chunk
	if info.Size > MaxText {
		reason := Skip(path, int(info.Size), nil)
		done.Skipped = &reason
	} else {
		f, err := x.Store.Get(ctx, path)
		if errors.Is(err, files.ErrNotFound) {
			return q.ForgetFile(ctx, path)
		} else if err != nil {
			return err
		}
		done.Author = f.Author
		if reason := Skip(path, len(f.Content), f.Content); reason != "" {
			done.Skipped = &reason
		} else {
			content := string(f.Content)
			done.Title = Title(content)
			about := ""
			if f.Author != "" {
				about = "escrito por " + f.Author + " em " + info.Modified.Format("2006-01-02")
			}
			chunks = Split(path, content, about)
		}
	}
	tx, err := x.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	qtx := db.New(tx)
	if err := qtx.DeleteChunks(ctx, path); err != nil {
		return err
	}
	for _, c := range chunks {
		err := qtx.AddChunk(ctx, db.AddChunkParams{
			Path: path, Seq: int32(c.Seq), FirstLine: int32(c.First), LastLine: int32(c.Last),
			Header: clean(c.Header), Body: clean(c.Body), Hash: hashOf(c),
		})
		if err != nil {
			return err
		}
	}
	if err := qtx.FileIndexed(ctx, done); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func clean(s string) string { return strings.ReplaceAll(s, "\x00", "") }

// hashOf names a passage's text: the same text has the same vector.
func hashOf(c Chunk) []byte {
	sum := sha256.Sum256([]byte(clean(c.Header) + "\n\n" + clean(c.Body)))
	return sum[:]
}

// embedMissing makes the vectors of the passages that have none, a few at a
// time. Without a model there is nothing to do.
func (x *Index) embedMissing(ctx context.Context, q *db.Queries) error {
	if x.Embed == nil {
		return nil
	}
	for {
		missing, err := q.ChunksWithoutVector(ctx, db.ChunksWithoutVectorParams{Model: x.Embed.Model(), MaxChunks: batch})
		if err != nil || len(missing) == 0 {
			return err
		}
		texts := make([]string, len(missing))
		for i, m := range missing {
			texts[i] = m.Header + "\n\n" + m.Body
		}
		vecs, err := x.Embed.Embed(ctx, texts, false)
		if errors.Is(err, embed.ErrRefused) {
			vecs, err = embed.Each(ctx, x.Embed, texts)
		}
		if err != nil && !slices.ContainsFunc(vecs, func(v []float32) bool { return v != nil }) {
			return err // the passages are found by words meanwhile
		}
		for i, m := range missing {
			if vecs[i] == nil {
				continue
			}
			if err := q.AddVector(ctx, db.AddVectorParams{Hash: m.Hash, Model: x.Embed.Model(), Vec: pack(vecs[i])}); err != nil {
				return err
			}
		}
	}
}

// pack and unpack keep a vector as bytes: float32, little-endian.
func pack(v []float32) []byte {
	b := make([]byte, 4*len(v))
	for i, f := range v {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(f))
	}
	return b
}

func unpack(b []byte) []float32 {
	v := make([]float32, len(b)/4)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return v
}
