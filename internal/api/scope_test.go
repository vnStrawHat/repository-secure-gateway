package api_test

import (
	"testing"
)

func TestContentScope(t *testing.T) {
	e, _ := setup(t)
	code, out := e.admin("POST", "/api/v1/repositories", `{"name":"mvn-a","format":"maven","type":"hosted","blob_store":"file-default","hosted":{"write_policy":"allow"}}`)
	expect(t, code, 201, "create repo", out)
	acme, other := "/repo/mvn-a/com/acme/x/1.0/x-1.0.pom", "/repo/mvn-a/org/other/y/1.0/y-1.0.pom"
	for _, p := range []string{acme, other} {
		code, _, _ := e.do("PUT", p, "admin", e.pw, "<project/>")
		expect(t, code, 201, "admin deploy "+p, nil)
	}

	for _, c := range [][2]string{
		{"/api/v1/privileges", `{"name":"acme-rw","type":"repo","repo":"mvn-*","format":"maven","actions":["browse","read","add"],"paths":["/com/acme/**"]}`},
		{"/api/v1/roles", `{"name":"acme","description":"","children":[],"privileges":["acme-rw"]}`},
		{"/api/v1/users", `{"username":"dev1","password":"dev1-password-123","email":"","status":"active","roles":["acme"]}`},
	} {
		code, out = e.admin("POST", c[0], c[1])
		expect(t, code, 201, "create "+c[0], out)
	}
	code, out = e.admin("POST", "/api/v1/privileges", `{"name":"bad","type":"repo","repo":"*","format":"*","actions":["read"],"paths":["com/acme"]}`)
	expect(t, code, 422, "pattern without leading slash", out)

	dev := func(method, path, body string) int {
		code, _, _ := e.do(method, path, "dev1", "dev1-password-123", body)
		return code
	}
	expect(t, dev("GET", acme, ""), 200, "read in scope", nil)
	expect(t, dev("GET", other, ""), 403, "read out of scope", nil)
	expect(t, dev("PUT", "/repo/mvn-a/com/acme/x/2.0/x-2.0.pom", "<project/>"), 201, "deploy in scope", nil)
	expect(t, dev("PUT", "/repo/mvn-a/org/other/y/2.0/y-2.0.pom", "<project/>"), 403, "deploy out of scope", nil)

	// Search, browse and the component screen show only what the scope allows (spec 034).
	get := func(path string, want int) map[string]any {
		t.Helper()
		code, out, _ := e.do("GET", path, "dev1", "dev1-password-123", "")
		expect(t, code, want, path, out)
		return out
	}
	if out := get("/api/v1/search?q=1.0", 200); out["total"] != 1.0 {
		t.Fatalf("scoped search: %v", out)
	}
	if _, out := e.admin("GET", "/api/v1/search?q=1.0", ""); out["total"] != 2.0 {
		t.Fatalf("admin search: %v", out)
	}
	if out := get("/api/v1/search?q=1.0&format=maven", 200); out["total"] != 1.0 {
		t.Fatalf("scoped search with a format: %v", out)
	}
	if out := get("/api/v1/repositories/mvn-a/tree", 200); out["total"] != 1.0 || out["nodes"].([]any)[0].(map[string]any)["label"] != "com.acme" {
		t.Fatalf("scoped tree: %v", out)
	}
	get("/api/v1/repositories/mvn-a/node?namespace=org.other", 404)
	get("/api/v1/repositories/mvn-a/node?namespace=com.acme", 200)
	get("/api/v1/repositories/mvn-a/node?path=/org/other/y/1.0/y-1.0.pom", 404)
	get("/api/v1/repositories/mvn-a/node?path=/com/acme/x/1.0/x-1.0.pom", 200)
	if out := get("/api/v1/repositories/mvn-a/components?namespace=org.other&name=y", 200); len(out["versions"].([]any)) != 0 {
		t.Fatalf("scoped component screen: %v", out)
	}
	if out := get("/api/v1/repositories/mvn-a/components?namespace=com.acme&name=x", 200); len(out["versions"].([]any)) != 2 {
		t.Fatalf("component screen in scope: %v", out)
	}

	// Without paths the same privilege grants the whole repository.
	code, out = e.admin("PUT", "/api/v1/privileges/acme-rw", `{"type":"repo","description":"","repo":"mvn-*","format":"maven","actions":["browse","read","add"]}`)
	expect(t, code, 200, "drop paths", out)
	expect(t, dev("GET", other, ""), 200, "read after dropping scope", nil)
	if out := get("/api/v1/repositories/mvn-a/tree", 200); out["total"] != 2.0 {
		t.Fatalf("tree after dropping scope: %v", out)
	}
}

// TestSharedScope: privileges reference a named scope; editing it changes
// access at once; a scope in use cannot be deleted (spec 037).
func TestSharedScope(t *testing.T) {
	e, _ := setup(t)
	code, out := e.admin("POST", "/api/v1/repositories", `{"name":"mvn-a","format":"maven","type":"hosted","blob_store":"file-default","hosted":{"write_policy":"allow"}}`)
	expect(t, code, 201, "create repo", out)
	acme, other := "/repo/mvn-a/com/acme/x/1.0/x-1.0.pom", "/repo/mvn-a/org/other/y/1.0/y-1.0.pom"
	for _, p := range []string{acme, other} {
		code, _, _ := e.do("PUT", p, "admin", e.pw, "<project/>")
		expect(t, code, 201, "admin deploy "+p, nil)
	}
	for _, c := range [][2]string{
		{"/api/v1/content-scopes", `{"name":"acme","description":"team acme","paths":["/com/acme/**"]}`},
		{"/api/v1/privileges", `{"name":"acme-read","type":"repo","repo":"mvn-*","format":"maven","actions":["browse","read"],"scopes":["acme"]}`},
		{"/api/v1/privileges", `{"name":"ghost-read","type":"repo","repo":"mvn-*","format":"maven","actions":["browse","read"],"scopes":["acme"]}`},
		{"/api/v1/roles", `{"name":"acme","description":"","children":[],"privileges":["acme-read"]}`},
		{"/api/v1/roles", `{"name":"ghost","description":"","children":[],"privileges":["ghost-read"]}`},
		{"/api/v1/users", `{"username":"dev1","password":"dev1-password-123","email":"","status":"active","roles":["acme"]}`},
		{"/api/v1/users", `{"username":"dev2","password":"dev2-password-123","email":"","status":"active","roles":["ghost"]}`},
	} {
		code, out = e.admin("POST", c[0], c[1])
		expect(t, code, 201, "create "+c[0], out)
	}
	for _, bad := range []string{
		`{"name":"x","type":"repo","repo":"*","format":"*","actions":["read"],"scopes":["missing"]}`,
		`{"name":"y","type":"repo","repo":"*","format":"*","actions":["read"],"scopes":["Bad Name"]}`,
	} {
		code, out = e.admin("POST", "/api/v1/privileges", bad)
		expect(t, code, 422, bad, out)
	}
	code, out = e.admin("POST", "/api/v1/content-scopes", `{"name":"empty","paths":[]}`)
	expect(t, code, 422, "scope without patterns", out)

	dev := func(path string) int {
		code, _, _ := e.do("GET", path, "dev1", "dev1-password-123", "")
		return code
	}
	expect(t, dev(acme), 200, "in the shared scope", nil)
	expect(t, dev(other), 403, "outside the shared scope", nil)
	code, out = e.admin("PUT", "/api/v1/content-scopes/acme", `{"description":"team acme","paths":["/com/acme/**","/org/other/**"]}`)
	expect(t, code, 200, "widen the scope", out)
	expect(t, dev(other), 200, "after the scope gained the path", nil)
	if c, out, _ := e.do("GET", "/api/v1/search?q=1.0", "dev1", "dev1-password-123", ""); c != 200 || out["total"] != 2.0 {
		t.Fatalf("search after the scope changed: %d %v", c, out)
	}

	code, out = e.admin("GET", "/api/v1/content-scopes", "")
	expect(t, code, 200, "list", out)
	code, out = e.admin("DELETE", "/api/v1/content-scopes/acme", "")
	expect(t, code, 409, "delete in use", out)

	// A scope that disappears behind the service's back narrows to nothing.
	e.pool.Exec(t.Context(), `DELETE FROM content_scope WHERE name = 'acme'`)
	e.admin("PUT", "/api/v1/privileges/ghost-read", `{"type":"repo","repo":"mvn-*","format":"maven","actions":["browse","read"],"paths":["/com/acme/**"]}`)
	code, _, _ = e.do("GET", other, "dev2", "dev2-password-123", "")
	expect(t, code, 403, "ghost privilege, paths only", nil)
	code, _, _ = e.do("GET", acme, "dev1", "dev1-password-123", "")
	expect(t, code, 403, "a missing scope matches nothing", nil)
}
