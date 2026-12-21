package db_test

import (
	"io/fs"
	"os"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"nexus/internal/db/dbtest"
)

// The version before starts on the tables of a newer one, which it doesn't
// know: a deploy that didn't work is undone by deploying what was there.
func TestOlderVersionStartsOnNewerTables(t *testing.T) {
	pool := dbtest.New(t) // with every migration
	conn := stdlib.OpenDBFromPool(pool)
	defer conn.Close()
	all, err := fs.Glob(os.DirFS("migrations"), "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(all)
	older := fstest.MapFS{}
	for _, name := range all[:len(all)-1] {
		data, err := os.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		older[name] = &fstest.MapFile{Data: data}
	}
	migrations, err := goose.NewProvider(goose.DialectPostgres, conn, older)
	if err != nil {
		t.Fatal(err)
	}
	done, err := migrations.Up(ctx)
	if err != nil || len(done) != 0 {
		t.Fatalf("the older version ran %d migrations: %v", len(done), err)
	}
}
