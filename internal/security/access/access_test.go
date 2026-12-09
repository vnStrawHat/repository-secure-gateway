package access

import (
	"context"
	"errors"
	"testing"

	"rsg/internal/platform/dbtest"
	"rsg/internal/security/audit"
)

func TestAccess(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t)
	bumps := 0
	s := New(pool, func() { bumps++ })
	as := func(actor string) audit.Entry { return audit.Entry{Actor: actor} }
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	conflict := func(err error, what string) {
		t.Helper()
		var ce *ConflictError
		if !errors.As(err, &ce) {
			t.Fatalf("%s: want conflict, got %v", what, err)
		}
	}
	invalid := func(err error, field string) {
		t.Helper()
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Fields[field] == "" {
			t.Fatalf("want invalid %s, got %v", field, err)
		}
	}

	must(s.CreateUser(ctx, UserInput{Username: "root", Password: "root-password-1", Roles: []string{"admin"}}, as("system")))
	invalid(s.CreateUser(ctx, UserInput{Username: "Bad", Password: "short"}, as("root")), "username")
	invalid(s.CreateUser(ctx, UserInput{Username: "x", Password: "rsg_aaaaaaaaaaaaaa"}, as("root")), "password")
	invalid(s.CreateUser(ctx, UserInput{Username: "x", Password: "long-enough-pw", Roles: []string{"nope"}}, as("root")), "roles")
	conflict(s.CreateUser(ctx, UserInput{Username: "root", Password: "root-password-1"}, as("root")), "duplicate")

	// Privileges: per-type validation; built-in ones are fixed.
	must(s.CreatePrivilege(ctx, Privilege{Name: "npm-read", Type: "repo", Repo: "npm-*", Format: "npm", Actions: []string{"browse", "read"}, Area: "ignored"}, as("root")))
	p, err := s.Privilege(ctx, "npm-read")
	must(err)
	if p.Area != "" || p.Repo != "npm-*" || len(p.Actions) != 2 {
		t.Fatalf("privilege %+v", p)
	}
	invalid(s.CreatePrivilege(ctx, Privilege{Name: "x", Type: "repo", Repo: "[", Format: "npm", Actions: []string{"read"}}, as("root")), "repo")
	invalid(s.CreatePrivilege(ctx, Privilege{Name: "x", Type: "system", Area: "nope", Actions: []string{"read"}}, as("root")), "area")
	invalid(s.CreatePrivilege(ctx, Privilege{Name: "x", Type: "repo-admin", Repo: "*", Format: "*", Actions: []string{"browse"}}, as("root")), "actions")
	conflict(s.UpdatePrivilege(ctx, "all", Privilege{Type: "wildcard", Pattern: "system:*"}, as("root")), "built-in privilege")
	conflict(s.DeletePrivilege(ctx, "all", as("root")), "delete built-in privilege")

	// Roles: links by name, cycles refused, admin fixed.
	must(s.CreateRole(ctx, Role{Name: "dev", Privileges: []string{"npm-read"}}, as("root")))
	must(s.CreateRole(ctx, Role{Name: "lead", Children: []string{"dev"}}, as("root")))
	invalid(s.UpdateRole(ctx, "dev", Role{Children: []string{"lead"}}, as("root")), "children")
	invalid(s.CreateRole(ctx, Role{Name: "x", Privileges: []string{"nope"}}, as("root")), "privileges")
	conflict(s.UpdateRole(ctx, "admin", Role{Description: "x", Privileges: []string{"npm-read"}}, as("root")), "admin privileges")
	conflict(s.DeleteRole(ctx, "admin", as("root")), "built-in role")
	admin, err := s.Role(ctx, "admin")
	must(err)
	must(s.UpdateRole(ctx, "admin", Role{Description: "Everything", Children: admin.Children, Privileges: admin.Privileges}, as("root")))

	// Lockout: the last admin cannot go, by any path.
	conflict(s.UpdateUser(ctx, "root", UserInput{Status: "disabled", Roles: []string{"admin"}}, as("root")), "disable self")
	conflict(s.DeleteUser(ctx, "root", as("root")), "delete self")
	conflict(s.UpdateUser(ctx, "root", UserInput{Status: "active"}, as("other")), "demote last admin")
	conflict(s.DeleteUser(ctx, "root", as("other")), "delete last admin")
	// An admin through a parent role counts.
	must(s.CreateRole(ctx, Role{Name: "super", Children: []string{"admin"}}, as("root")))
	must(s.CreateUser(ctx, UserInput{Username: "ops", Password: "ops-password-12", Roles: []string{"super"}}, as("root")))
	must(s.UpdateUser(ctx, "root", UserInput{Status: "active", Roles: []string{"dev"}}, as("ops")))
	conflict(s.UpdateRole(ctx, "super", Role{}, as("ops")), "unlink admin from the last holder's role")
	conflict(s.DeleteRole(ctx, "super", as("ops")), "delete the last holder's role")
	u, err := s.User(ctx, "root")
	must(err)
	if len(u.Roles) != 1 || u.Roles[0] != "dev" {
		t.Fatalf("roles %v", u.Roles)
	}

	// Passwords: local only, rule enforced.
	invalid(s.SetPassword(ctx, "root", "short", as("ops")), "password")
	must(s.SetPassword(ctx, "root", "new-root-password", as("ops")))
	if _, err := pool.Exec(ctx, `UPDATE users SET source = 'ldap' WHERE username = 'root'`); err != nil {
		t.Fatal(err)
	}
	conflict(s.SetPassword(ctx, "root", "new-root-password", as("ops")), "external user password")
	if err := s.SetPassword(ctx, "ghost", "new-root-password", as("ops")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ghost: %v", err)
	}

	us, err := s.Users(ctx, "OP")
	must(err)
	if len(us) != 1 || us[0].Username != "ops" {
		t.Fatalf("search %v", us)
	}
	var events int
	must(pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action LIKE 'user.%' OR action LIKE 'role.%' OR action LIKE 'privilege.%'`).Scan(&events))
	if events != bumps || bumps < 9 {
		t.Fatalf("%d audit events, %d bumps", events, bumps)
	}
}
