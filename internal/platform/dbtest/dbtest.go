// Package dbtest gives integration tests a fresh, migrated database on the
// dev Postgres (RSG_TEST_PG_DSN). A missing dev service fails the test.
package dbtest

import (
	"context"
	"crypto/rand"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/platform/db"
)

// DSN creates an empty database and returns its DSN; it is dropped when the
// test ends.
func DSN(t testing.TB) string {
	t.Helper()
	base := os.Getenv("RSG_TEST_PG_DSN")
	if base == "" {
		t.Fatal("RSG_TEST_PG_DSN is not set; run scripts/dev-services.sh up and load the project env")
	}
	ctx := context.Background()
	admin, err := db.Open(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	// Random, not time-based: test binaries of several packages run at once
	// and the clock on some systems is too coarse to tell them apart.
	name := "rsg_test_" + strings.ToLower(rand.Text())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Exec(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)") })
	// URL-form DSN: postgres://u:p@h:port/<db>?opts. Test pools stay small:
	// every package runs at once, and a burst of hundreds of new connections
	// overruns the dev container's port forward.
	i := strings.LastIndex(base, "/")
	j := strings.IndexByte(base[i:], '?')
	if j < 0 {
		return base[:i+1] + name + "?pool_max_conns=4"
	}
	return base[:i+1] + name + base[i+j:] + "&pool_max_conns=4"
}

// Pool returns a pool on a fresh database with all migrations applied.
func Pool(t testing.TB) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	pool, err := db.Open(ctx, DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	return pool
}
