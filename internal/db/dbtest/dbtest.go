// Package dbtest gives tests a real Postgres that lives only while they run.
package dbtest

import (
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"

	embedded "github.com/fergusstrange/embedded-postgres"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nexus/internal/db"
)

// version is the same major version as in production.
const version = embedded.PostgresVersion("19.0.0")

var (
	port      uint32
	databases atomic.Int64
)

// Main runs a package's tests with a throwaway Postgres on a free localhost
// port. Call it from TestMain.
func Main(m *testing.M) {
	code, err := run(m)
	if err != nil {
		log.Fatal(err)
	}
	os.Exit(code)
}

func run(m *testing.M) (int, error) {
	dir, err := os.MkdirTemp("", "nexus-pg-")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(dir)
	if port, err = freePort(); err != nil {
		return 0, err
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return 0, err
	}
	binaries := filepath.Join(cache, "nexus-test-postgres", string(version))
	pg := embedded.NewDatabase(embedded.DefaultConfig().
		Version(version).
		Port(port).
		RuntimePath(dir).
		BinariesPath(binaries).
		// Nothing here outlives the tests, so nothing waits for the disk.
		StartParameters(map[string]string{"listen_addresses": "127.0.0.1", "fsync": "off", "synchronous_commit": "off", "full_page_writes": "off"}).
		Logger(io.Discard))
	if err := start(pg, binaries+".lock"); err != nil {
		return 0, fmt.Errorf("start postgres: %w", err)
	}
	defer pg.Stop()
	return m.Run(), nil
}

// start starts pg under a file lock: the first start unpacks the binaries, and
// packages are tested in parallel processes that share them.
func start(pg *embedded.EmbeddedPostgres, lock string) error {
	if err := os.MkdirAll(filepath.Dir(lock), 0o755); err != nil {
		return err
	}
	f, err := os.Create(lock)
	if err != nil {
		return err
	}
	defer f.Close() // also unlocks
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	return pg.Start()
}

// New returns a fresh, migrated database that only this test uses.
func New(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, url("postgres"))
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	name := fmt.Sprintf("test_%d", databases.Add(1))
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	pool, err := db.Open(ctx, url(name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func url(database string) string {
	return fmt.Sprintf("postgres://postgres:postgres@127.0.0.1:%d/%s?sslmode=disable", port, database)
}

func freePort() (uint32, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return uint32(l.Addr().(*net.TCPAddr).Port), nil
}

// Engine makes sure there is an engine of Nexus's own kind on the fake
// provider for a model and an effort, and returns its slug.
func Engine(t *testing.T, q *db.Queries, model, effort string) string {
	t.Helper()
	ctx := context.Background()
	slug := "fake-" + model
	if effort != "" {
		slug += "-" + effort
	}
	if _, err := q.GetEngine(ctx, slug); err == nil {
		return slug
	}
	_, err := q.CreateEngine(ctx, db.CreateEngineParams{Slug: slug, Kind: "nexus", Name: slug, ProviderSlug: "fake", Model: model, Effort: effort})
	if err != nil {
		t.Fatal(err)
	}
	return slug
}
