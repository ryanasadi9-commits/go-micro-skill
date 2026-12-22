// Package pgtest gives a test a schema of its own in a real PostgreSQL. Only
// tests import it.
package pgtest

import (
	"context"
	"crypto/rand"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yourorg/common/config"
	"github.com/yourorg/common/doccheck"
	"github.com/yourorg/orders/pkg/pgdb"
)

// New returns a pool on a new schema with every *.up.sql file of migrations, a
// directory relative to the module's root, applied in order. The schema is
// dropped when the test ends.
//
// DB_TEST_URL names a database that the tests may write to. Without it the
// test fails, so a green run never hides database tests that did not run; go
// test -short leaves them out openly.
func New(t testing.TB, migrations string) *pgxpool.Pool {
	t.Helper()
	raw := os.Getenv("DB_TEST_URL")
	if raw == "" {
		if testing.Short() {
			t.Skip("skipped by -short: needs PostgreSQL")
		}
		t.Fatal("set DB_TEST_URL to a PostgreSQL the tests may write to, or run go test -short")
	}
	schema := createSchema(t, raw, filepath.Join(doccheck.Root(t), filepath.FromSlash(migrations)))
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema) // pgx sends unknown URL parameters as runtime parameters
	u.RawQuery = q.Encode()
	pool, err := pgdb.NewPool(t.Context(), pgdb.Options{
		URL:              config.Secret(u.String()),
		ConnectTimeout:   5 * time.Second,
		StatementTimeout: 5 * time.Second,
		LockTimeout:      500 * time.Millisecond,
		IdleInTxTimeout:  10 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func createSchema(t testing.TB, databaseURL, migrations string) string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(migrations, "*.up.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations in %s: %v", migrations, err)
	}
	admin, err := pgx.Connect(t.Context(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(context.Background()) })
	schema := "test_" + strings.ToLower(rand.Text())
	script := "CREATE SCHEMA " + schema + "; SET search_path TO " + schema + ";\n"
	for _, f := range files { // Glob returns them in name order, which is migration order
		up, err := fs.ReadFile(os.DirFS(filepath.Dir(f)), filepath.Base(f))
		if err != nil {
			t.Fatal(err)
		}
		script += string(up) + "\n"
	}
	// Without arguments, Exec uses the simple protocol, which runs a whole
	// script in one call.
	if _, err := admin.Exec(t.Context(), script); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE") })
	return schema
}
