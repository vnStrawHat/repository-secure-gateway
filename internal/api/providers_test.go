package api_test

import (
	"context"
	"os"
	"testing"

	"github.com/go-ldap/ldap/v3"
)

func TestProviderStore(t *testing.T) {
	e, _ := setup(t)
	code, out := e.admin("POST", "/api/v1/auth-providers", `{"name":"corp","type":"ldap","config":{"url":"http://x"}}`)
	expect(t, code, 422, "bad provider", out)
	if f, _ := out["error"].(map[string]any)["fields"].(map[string]any); f["config.url"] == nil || f["config.user_base_dn"] == nil {
		t.Fatalf("fields: %v", out)
	}
	code, out = e.admin("POST", "/api/v1/auth-providers", `{"name":"corp","type":"ldap","enabled":false,
		"config":{"url":"ldap://127.0.0.1:1","user_base_dn":"dc=x","bind_dn":"cn=a","bind_password":"s3cret","timeout_seconds":1},
		"default_roles":["admin"],"mappings":[{"group":"devs","roles":["admin"]}]}`)
	expect(t, code, 201, "create", out)
	cfg := out["config"].(map[string]any)
	if cfg["bind_password"] != nil || cfg["bind_password_set"] != true || cfg["user_filter"] != "(uid={username})" {
		t.Fatalf("config: %v", cfg)
	}
	code, out = e.admin("PUT", "/api/v1/auth-providers/corp", `{"config":{"url":"ldap://127.0.0.1:2","user_base_dn":"dc=y"},"mappings":[{"group":"devs","roles":["nope"]}]}`)
	expect(t, code, 422, "unknown role", out)
	code, out = e.admin("PUT", "/api/v1/auth-providers/corp", `{"type":"oidc","config":{"url":"ldap://127.0.0.1:2","user_base_dn":"dc=y","timeout_seconds":1}}`)
	expect(t, code, 200, "update", out)
	if out["type"] != "ldap" || out["config"].(map[string]any)["bind_password_set"] != true || len(out["mappings"].([]any)) != 0 {
		t.Fatalf("update kept type and secret: %v", out)
	}
	if code, out = e.admin("POST", "/api/v1/auth-providers/corp/test", `{}`); code != 200 || out["ok"] != false {
		t.Fatalf("test of unreachable server: %d %v", code, out)
	}
	code, out = e.admin("DELETE", "/api/v1/auth-providers/corp", "")
	expect(t, code, 204, "delete", out)
}

// TestLDAP needs the dev LDAP container (scripts/dev-services.sh up).
func TestLDAP(t *testing.T) {
	url, bindDN, bindPW := os.Getenv("RSG_TEST_LDAP_URL"), os.Getenv("RSG_TEST_LDAP_BIND_DN"), os.Getenv("RSG_TEST_LDAP_PASSWORD")
	if url == "" {
		t.Skip("RSG_TEST_LDAP_URL not set")
	}
	dir, err := ldap.DialURL(url)
	if err != nil {
		t.Skipf("LDAP not reachable: %v", err)
	}
	t.Cleanup(func() { dir.Close() }) // after the directory restore below
	if err := dir.Bind(bindDN, bindPW); err != nil {
		t.Fatal(err)
	}
	e, _ := setup(t)
	signIn := func(user, pw string) int {
		code, _, _ := e.do("GET", "/api/v1/me/tokens", user, pw, "")
		return code
	}
	code, out := e.admin("POST", "/api/v1/roles", `{"name":"devs","privileges":["repo-all-read"]}`)
	expect(t, code, 201, "role", out)
	code, out = e.admin("POST", "/api/v1/auth-providers", `{"name":"corp","type":"ldap","enabled":true,"config":{"url":"`+url+`",
		"bind_dn":"`+bindDN+`","bind_password":"`+bindPW+`","user_base_dn":"ou=people,dc=example,dc=org","group_base_dn":"ou=groups,dc=example,dc=org"},
		"mappings":[{"group":"Developers","roles":["devs"]},{"group":"gateway-admins","roles":["admin"]}]}`)
	expect(t, code, 201, "provider", out)

	code, out = e.admin("POST", "/api/v1/auth-providers/corp/test", `{"username":"alice","password":"alice-password-123"}`)
	if u, _ := out["user"].(map[string]any); code != 200 || out["ok"] != true || u == nil || len(u["roles"].([]any)) != 1 {
		t.Fatalf("test: %d %v", code, out)
	}
	if c := signIn("alice", "wrong-password"); c != 401 {
		t.Fatalf("wrong password: %d", c)
	}
	if c := signIn("alice", "alice-password-123"); c != 200 {
		t.Fatalf("alice sign-in: %d", c)
	}
	code, out = e.admin("GET", "/api/v1/users/alice", "")
	if code != 200 || out["source"] != "ldap" || out["provider"] != "corp" || out["email"] != "alice@example.org" || len(out["managed_roles"].([]any)) != 1 {
		t.Fatalf("alice: %d %v", code, out)
	}
	// An admin edit keeps the managed role.
	code, out = e.admin("PUT", "/api/v1/users/alice", `{"email":"alice@example.org","status":"active","roles":[]}`)
	if code != 200 {
		t.Fatalf("admin edit: %d %v", code, out)
	}
	if _, out = e.admin("GET", "/api/v1/users/alice", ""); len(out["roles"].([]any)) != 1 {
		t.Fatalf("managed role dropped by admin edit: %v", out)
	}

	// One directory entry, one account: alice signing in by mail is refused.
	code, out = e.admin("PUT", "/api/v1/auth-providers/corp", `{"enabled":true,"config":{"url":"`+url+`",
		"bind_dn":"`+bindDN+`","user_base_dn":"ou=people,dc=example,dc=org","group_base_dn":"ou=groups,dc=example,dc=org",
		"user_filter":"(|(uid={username})(mail={username}))"},
		"mappings":[{"group":"Developers","roles":["devs"]},{"group":"gateway-admins","roles":["admin"]}]}`)
	expect(t, code, 200, "mail filter", out)
	if c := signIn("alice@example.org", "alice-password-123"); c != 401 {
		t.Fatalf("second account for one DN: %d", c)
	}
	// A local user's name is never taken over.
	code, out = e.admin("POST", "/api/v1/users", `{"username":"bob","password":"local-password-123","roles":[]}`)
	expect(t, code, 201, "local bob", out)
	if c := signIn("bob", "bob-password-123"); c != 401 {
		t.Fatalf("takeover: %d", c)
	}

	// Break-glass: an LDAP admin does not count as the last admin.
	if c := signIn("admin2", "admin2-password-123"); c != 200 {
		t.Fatalf("admin2: %d", c)
	}
	code, out = e.admin("PUT", "/api/v1/users/admin", `{"email":"","status":"active","roles":[]}`)
	expect(t, code, 409, "demote last local admin", out)

	// Recheck: group removal drops the role; a deleted entry disables the user.
	alice, group := "uid=alice,ou=people,dc=example,dc=org", "cn=developers,ou=groups,dc=example,dc=org"
	modify := func(add bool, dn string) {
		m := ldap.NewModifyRequest(group, nil)
		if add {
			m.Add("member", []string{dn})
		} else {
			m.Delete("member", []string{dn})
		}
		if err := dir.Modify(m); err != nil {
			t.Fatal(err)
		}
	}
	// groupOfNames needs a member: add bob before removing alice.
	modify(true, "uid=bob,ou=people,dc=example,dc=org")
	modify(false, alice)
	t.Cleanup(func() {
		modify(true, alice)
		modify(false, "uid=bob,ou=people,dc=example,dc=org")
	})
	carol := ldap.NewAddRequest("uid=carol,ou=people,dc=example,dc=org", nil)
	carol.Attribute("objectClass", []string{"inetOrgPerson"})
	carol.Attribute("uid", []string{"carol"})
	carol.Attribute("cn", []string{"Carol"})
	carol.Attribute("sn", []string{"Example"})
	carol.Attribute("userPassword", []string{"carol-password-123"})
	if err := dir.Add(carol); err != nil && !ldap.IsErrorWithCode(err, ldap.LDAPResultEntryAlreadyExists) {
		t.Fatal(err)
	}
	if c := signIn("carol", "carol-password-123"); c != 200 {
		t.Fatalf("carol: %d", c)
	}
	if err := dir.Del(ldap.NewDelRequest("uid=carol,ou=people,dc=example,dc=org", nil)); err != nil {
		t.Fatal(err)
	}
	if err := e.ext.Recheck(context.Background(), t.Logf); err != nil {
		t.Fatal(err)
	}
	if _, out = e.admin("GET", "/api/v1/users/alice", ""); len(out["managed_roles"].([]any)) != 0 {
		t.Fatalf("alice after recheck: %v", out)
	}
	if _, out = e.admin("GET", "/api/v1/users/carol", ""); out["status"] != "disabled" {
		t.Fatalf("carol after recheck: %v", out)
	}
	if c := signIn("carol", "carol-password-123"); c != 401 {
		t.Fatalf("disabled carol: %d", c)
	}
	code, out = e.admin("DELETE", "/api/v1/auth-providers/corp", "")
	expect(t, code, 409, "delete provider in use", out)
}
