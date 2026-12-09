package db_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"rsg/internal/platform/dbtest"
)

// TestAnonymousRoleMigration (spec 049): the built-in anonymous role goes
// unless something still names it; a sign-in provider's default roles count.
func TestAnonymousRoleMigration(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t)
	b, err := os.ReadFile("migrations/00027_repo_anonymous.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, _, _ := strings.Cut(strings.SplitN(string(b), "-- +goose Up", 2)[1], "-- +goose Down")
	exists := func() (n int, builtin bool) {
		pool.QueryRow(ctx, `SELECT count(*), bool_or(builtin) FROM role WHERE name = 'anonymous'`).Scan(&n, &builtin)
		return
	}
	for _, named := range []bool{false, true} {
		pool.Exec(ctx, `DELETE FROM auth_provider`)
		if _, err := pool.Exec(ctx, `INSERT INTO role (name, builtin) VALUES ('anonymous', true) ON CONFLICT (name) DO UPDATE SET builtin = true`); err != nil {
			t.Fatal(err)
		}
		if named {
			if _, err := pool.Exec(ctx, `INSERT INTO auth_provider (name, type, config, default_roles) VALUES ('corp', 'ldap', '{}', '{anonymous}')`); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := pool.Exec(ctx, up); err != nil {
			t.Fatal(err)
		}
		n, builtin := exists()
		if named && (n != 1 || builtin) || !named && n != 0 {
			t.Fatalf("named by a provider %v: %d roles, built-in %v", named, n, builtin)
		}
	}
}
