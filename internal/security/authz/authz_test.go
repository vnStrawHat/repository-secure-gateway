package authz_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/platform/dbtest"
	"rsg/internal/security/authz"
)

func priv(typ, attrs string) authz.Privilege {
	return authz.Privilege{Name: "p", Type: typ, Attrs: json.RawMessage(attrs)}
}

func TestAllows(t *testing.T) {
	repoRead := authz.Perm{Type: "repo", Format: "maven", Repo: "libs-release", Action: "read"}
	tests := []struct {
		name string
		priv authz.Privilege
		perm authz.Perm
		want bool
	}{
		{"repo exact", priv("repo", `{"repo":"libs-release","format":"maven","actions":["read"]}`), repoRead, true},
		{"repo other action", priv("repo", `{"repo":"libs-release","format":"maven","actions":["browse"]}`), repoRead, false},
		{"repo glob", priv("repo", `{"repo":"libs-*","format":"maven","actions":["read"]}`), repoRead, true},
		{"repo glob miss", priv("repo", `{"repo":"npm-*","format":"maven","actions":["read"]}`), repoRead, false},
		{"repo glob ?", priv("repo", `{"repo":"libs-releas?","format":"maven","actions":["read"]}`), repoRead, true},
		{"format any", priv("repo", `{"repo":"*","format":"*","actions":["read"]}`), repoRead, true},
		{"format other", priv("repo", `{"repo":"*","format":"npm","actions":["read"]}`), repoRead, false},
		{"action any", priv("repo", `{"repo":"*","format":"maven","actions":["*"]}`), repoRead, true},
		{"repo vs repo-admin perm", priv("repo", `{"repo":"*","format":"*","actions":["*"]}`),
			authz.Perm{Type: "repo-admin", Format: "maven", Repo: "libs-release", Action: "read"}, false},
		{"repo-admin", priv("repo-admin", `{"repo":"libs-*","format":"maven","actions":["edit"]}`),
			authz.Perm{Type: "repo-admin", Format: "maven", Repo: "libs-release", Action: "edit"}, true},
		{"repo-admin vs repo perm", priv("repo-admin", `{"repo":"*","format":"*","actions":["*"]}`), repoRead, false},
		{"system", priv("system", `{"area":"users","actions":["read"]}`), authz.Perm{Type: "system", Area: "users", Action: "read"}, true},
		{"system other area", priv("system", `{"area":"roles","actions":["read"]}`), authz.Perm{Type: "system", Area: "users", Action: "read"}, false},
		{"system any area", priv("system", `{"area":"*","actions":["edit"]}`), authz.Perm{Type: "system", Area: "tasks", Action: "edit"}, true},
		{"system vs repo perm", priv("system", `{"area":"*","actions":["*"]}`), repoRead, false},
		{"wildcard all", priv("wildcard", `{"pattern":"*"}`), repoRead, true},
		{"wildcard all system", priv("wildcard", `{"pattern":"*"}`), authz.Perm{Type: "system", Area: "audit", Action: "read"}, true},
		{"wildcard maven", priv("wildcard", `{"pattern":"repo:maven:*"}`), repoRead, true},
		{"wildcard maven vs npm", priv("wildcard", `{"pattern":"repo:maven:*"}`),
			authz.Perm{Type: "repo", Format: "npm", Repo: "x", Action: "read"}, false},
		{"wildcard maven vs repo-admin", priv("wildcard", `{"pattern":"repo:maven:*"}`),
			authz.Perm{Type: "repo-admin", Format: "maven", Repo: "x", Action: "read"}, false},
		{"wildcard bad pattern", priv("wildcard", `{"pattern":"["}`), repoRead, false},
		{"wildcard empty pattern", priv("wildcard", `{}`), repoRead, false},
		{"malformed json", priv("repo", `{"repo":`), repoRead, false},
		{"wrong field type", priv("repo", `{"repo":5,"format":"*","actions":["*"]}`), repoRead, false},
		{"actions not a list", priv("repo", `{"repo":"*","format":"*","actions":"*"}`), repoRead, false},
		{"empty attrs", priv("repo", ``), repoRead, false},
		{"empty object", priv("repo", `{}`), repoRead, false},
		{"unknown type", priv("other", `{"pattern":"*","repo":"*","format":"*","actions":["*"]}`), repoRead, false},
	}
	for _, tc := range tests {
		if got := authz.Allows([]authz.Privilege{tc.priv}, tc.perm); got != tc.want {
			t.Errorf("%s: Allows = %v, want %v", tc.name, got, tc.want)
		}
	}
	if authz.Allows(nil, repoRead) {
		t.Error("empty privilege list allows")
	}
	if got := repoRead.String(); got != "repo:maven:libs-release:read" {
		t.Errorf("String = %q", got)
	}
}

func exec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func id(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func user(t *testing.T, pool *pgxpool.Pool, name string) int64 {
	return id(t, pool, `INSERT INTO users (username) VALUES ($1) RETURNING id`, name)
}

func role(t *testing.T, pool *pgxpool.Pool, name string) int64 {
	return id(t, pool, `INSERT INTO role (name) VALUES ($1) RETURNING id`, name)
}

func grant(t *testing.T, pool *pgxpool.Pool, roleID int64, name, typ, attrs string) {
	t.Helper()
	exec(t, pool, `INSERT INTO role_privilege VALUES ($1, $2)`, roleID,
		id(t, pool, `INSERT INTO privilege (name, type, attrs) VALUES ($1, $2, $3) RETURNING id`, name, typ, attrs))
}

func names(privs []authz.Privilege) []string {
	var out []string
	for _, p := range privs {
		out = append(out, p.Name)
	}
	return out
}

func setChildren(t *testing.T, pool *pgxpool.Pool, roleID int64, children ...int64) error {
	t.Helper()
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := authz.SetRoleChildren(ctx, tx, roleID, children); err != nil {
		tx.Rollback(ctx)
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return nil
}

func TestNestedRoles(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t)
	s := authz.NewStore(pool)
	u := user(t, pool, "alice")
	r1, r2, r3 := role(t, pool, "r1"), role(t, pool, "r2"), role(t, pool, "r3")
	exec(t, pool, `INSERT INTO user_role VALUES ($1, $2)`, u, r1)
	exec(t, pool, `INSERT INTO role_child VALUES ($1, $2), ($2, $3)`, r1, r2, r3)
	grant(t, pool, r3, "deep", "repo", `{"repo":"x","format":"npm","actions":["read"]}`)

	privs, err := s.ForUser(ctx, u, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !authz.Allows(privs, authz.Perm{Type: "repo", Format: "npm", Repo: "x", Action: "read"}) {
		t.Fatalf("3-deep privilege not granted: %v", names(privs))
	}

	// A hand-inserted cycle must not hang flattening.
	exec(t, pool, `INSERT INTO role_child VALUES ($1, $2)`, r3, r1)
	if privs, err = s.ForUser(ctx, u, 2); err != nil || len(privs) != 1 {
		t.Fatalf("with cycle: %v %v", names(privs), err)
	}
}

func TestBuiltins(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t)
	s := authz.NewStore(pool)
	u := user(t, pool, "root")
	exec(t, pool, `INSERT INTO user_role SELECT $1, id FROM role WHERE name = 'admin'`, u)
	privs, err := s.ForUser(ctx, u, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []authz.Perm{
		{Type: "repo", Format: "npm", Repo: "x", Action: "delete"},
		{Type: "repo-admin", Format: "maven", Repo: "y", Action: "edit"},
		{Type: "system", Area: "users", Action: "edit"},
	} {
		if !authz.Allows(privs, p) {
			t.Errorf("admin denied %s", p)
		}
	}
}

func TestDisabledUser(t *testing.T) {
	pool := dbtest.Pool(t)
	u := user(t, pool, "bob")
	exec(t, pool, `INSERT INTO user_role SELECT $1, id FROM role WHERE name = 'admin'`, u)
	exec(t, pool, `UPDATE users SET status = 'disabled' WHERE id = $1`, u)
	privs, err := authz.NewStore(pool).ForUser(context.Background(), u, 1)
	if err != nil || len(privs) != 0 {
		t.Fatalf("disabled user: %v %v", names(privs), err)
	}
}

func TestSetRoleChildren(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t)
	r1, r2, r3, r4 := role(t, pool, "r1"), role(t, pool, "r2"), role(t, pool, "r3"), role(t, pool, "r4")

	if err := setChildren(t, pool, r1, r1); !errors.Is(err, authz.ErrCycle) {
		t.Fatalf("self child: %v", err)
	}

	// r1 -> r2 -> r3, then r3 -> r1 closes a 3-step cycle.
	if err := setChildren(t, pool, r1, r2); err != nil {
		t.Fatal(err)
	}
	if err := setChildren(t, pool, r2, r3); err != nil {
		t.Fatal(err)
	}
	if err := setChildren(t, pool, r3, r1); !errors.Is(err, authz.ErrCycle) {
		t.Fatalf("3-step cycle: %v", err)
	}

	// Diamond: r1 -> r2, r1 -> r3, r2 -> r4, r3 -> r4.
	if err := setChildren(t, pool, r2, r4); err != nil {
		t.Fatal(err)
	}
	if err := setChildren(t, pool, r3, r4); err != nil {
		t.Fatal(err)
	}
	if err := setChildren(t, pool, r1, r2, r3, r3); err != nil {
		t.Fatalf("diamond: %v", err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM role_child`).Scan(&n); err != nil || n != 4 {
		t.Fatalf("role_child rows = %d %v, want 4", n, err)
	}

	// The same privilege reached twice through the diamond appears once.
	u := user(t, pool, "carol")
	exec(t, pool, `INSERT INTO user_role VALUES ($1, $2)`, u, r1)
	grant(t, pool, r4, "leaf", "system", `{"area":"*","actions":["read"]}`)
	grant(t, pool, r2, "mid", "system", `{"area":"*","actions":["read"]}`)
	exec(t, pool, `INSERT INTO role_privilege SELECT $1, id FROM privilege WHERE name = 'mid'`, r3)
	privs, err := authz.NewStore(pool).ForUser(ctx, u, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(privs); len(got) != 2 || got[0] != "leaf" || got[1] != "mid" {
		t.Fatalf("diamond privileges = %v, want [leaf mid]", got)
	}

	// Empty list clears the children.
	if err := setChildren(t, pool, r1); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM role_child WHERE role_id = $1`, r1).Scan(&n); err != nil || n != 0 {
		t.Fatalf("r1 children after clear = %d %v", n, err)
	}
}

func TestCacheGeneration(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t)
	s := authz.NewStore(pool)
	u := user(t, pool, "dave")
	r := role(t, pool, "dev")
	exec(t, pool, `INSERT INTO user_role VALUES ($1, $2)`, u, r)
	grant(t, pool, r, "a", "system", `{"area":"tasks","actions":["read"]}`)

	if privs, err := s.ForUser(ctx, u, 7); err != nil || len(privs) != 1 {
		t.Fatalf("first load: %v %v", names(privs), err)
	}
	grant(t, pool, r, "b", "system", `{"area":"users","actions":["read"]}`)
	if privs, err := s.ForUser(ctx, u, 7); err != nil || len(privs) != 1 {
		t.Fatalf("same gen should be cached: %v %v", names(privs), err)
	}
	privs, err := s.ForUser(ctx, u, 8)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(privs); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("new gen = %v, want [a b]", got)
	}
}
