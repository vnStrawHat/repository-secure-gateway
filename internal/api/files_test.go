package api_test

import (
	"context"
	"strings"
	"testing"
)

// Deleting one stored file over the API (spec 069).
func TestDeleteFile(t *testing.T) {
	e, _ := setup(t)
	ctx := context.Background()
	for _, body := range []string{
		`{"name":"raw-a","format":"raw","type":"hosted","blob_store":"file-default","hosted":{"write_policy":"allow"}}`,
		`{"name":"mvn-a","format":"maven","type":"hosted","blob_store":"file-default","hosted":{"write_policy":"allow"}}`,
		`{"name":"npm-p","format":"npm","type":"proxy","blob_store":"file-default","proxy":{"url":"http://127.0.0.1:1"}}`,
		`{"name":"npm-g","format":"npm","type":"group","members":["npm-p"]}`,
	} {
		code, out := e.admin("POST", "/api/v1/repositories", body)
		expect(t, code, 201, "create repo", out)
	}
	for _, p := range []string{"/repo/raw-a/docs/a.txt", "/repo/raw-a/docs/b.txt", "/repo/raw-a/other/c.txt", "/repo/mvn-a/com/acme/x/1.0/x-1.0.pom"} {
		code, _, _ := e.do("PUT", p, "admin", e.pw, "<project/>")
		expect(t, code, 201, "put "+p, nil)
	}
	// A proxy's cached file, as a download would have stored it.
	sha := strings.Repeat("cd", 32)
	if _, err := e.pool.Exec(ctx, `WITH b AS (INSERT INTO blob (store_id, sha256, size) SELECT id, $1, 42 FROM blob_store WHERE name = 'file-default' RETURNING store_id),
		c AS (INSERT INTO component (repo_id, namespace, name, version) SELECT id, '', 'is-odd', '3.0.1' FROM repository WHERE name = 'npm-p' RETURNING id, repo_id)
		INSERT INTO asset (repo_id, path, component_id, kind, store_id, sha256, size) SELECT c.repo_id, '/is-odd/-/is-odd-3.0.1.tgz', c.id, 'artifact', b.store_id, $1, 42 FROM c, b`, sha); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][2]string{
		{"/api/v1/privileges", `{"name":"docs-rw","type":"repo","repo":"raw-*","format":"raw","actions":["browse","read","delete"],"paths":["/docs/**"]}`},
		{"/api/v1/privileges", `{"name":"npm-ro","type":"repo","repo":"npm-*","format":"npm","actions":["browse","read"]}`},
		{"/api/v1/roles", `{"name":"docs","description":"","children":[],"privileges":["docs-rw","npm-ro"]}`},
		{"/api/v1/users", `{"username":"dev1","password":"dev1-password-123","email":"","status":"active","roles":["docs"]}`},
	} {
		code, out := e.admin("POST", c[0], c[1])
		expect(t, code, 201, "create "+c[0], out)
	}
	dev := func(method, path string) (int, map[string]any) {
		code, out, _ := e.do(method, path, "dev1", "dev1-password-123", "")
		return code, out
	}
	const cached = "path=/is-odd/-/is-odd-3.0.1.tgz"

	// A raw file's version has no decision in the tree: no policy applies to it (spec 070).
	code, out := e.admin("GET", "/api/v1/repositories/raw-a/tree?namespace=docs&name=b.txt", "")
	expect(t, code, 200, "raw versions", out)
	if n := out["nodes"].([]any)[0].(map[string]any); n["level"] != "version" || n["action"] != nil {
		t.Fatalf("raw version node: %v", n)
	}

	// The details say whether this caller may delete the file.
	code, out = dev("GET", "/api/v1/repositories/raw-a/node?path=/docs/a.txt")
	expect(t, code, 200, "node in scope", out)
	if out["can_delete"] != true || len(out["daily"].([]any)) != 30 || out["blob_created"] == nil || out["blob_touched"] == nil {
		t.Fatalf("file node: %v", out)
	}
	code, out = dev("GET", "/api/v1/repositories/npm-g/node?"+cached)
	expect(t, code, 200, "node without delete", out)
	if out["can_delete"] == true || out["last_verified"] == nil {
		t.Fatalf("proxy file node: %v", out)
	}
	code, out = e.admin("GET", "/api/v1/repositories/mvn-a/node?path=/com/acme/x/1.0/x-1.0.pom", "")
	expect(t, code, 200, "hosted maven node", out)
	if out["can_delete"] == true || out["last_verified"] != nil {
		t.Fatalf("hosted maven file is not deleted alone: %v", out)
	}

	code, out, _ = e.do("DELETE", "/api/v1/repositories/raw-a/files?path=/docs/a.txt", "", "", "")
	expect(t, code, 401, "delete without signing in", out)
	code, out = e.admin("PUT", "/api/v1/repositories/raw-a/status", `{"status":"offline"}`)
	expect(t, code, 200, "take offline", out)
	code, out = e.admin("DELETE", "/api/v1/repositories/raw-a/files?path=/docs/a.txt", "")
	expect(t, code, 409, "delete in an offline repository", out)
	code, out = e.admin("PUT", "/api/v1/repositories/raw-a/status", `{"status":"active"}`)
	expect(t, code, 200, "back online", out)
	code, out = dev("DELETE", "/api/v1/repositories/npm-p/files?"+cached)
	expect(t, code, 403, "delete without the permission", out)
	code, out = dev("DELETE", "/api/v1/repositories/raw-a/files?path=/other/c.txt")
	expect(t, code, 403, "delete out of scope", out)
	code, out = e.admin("DELETE", "/api/v1/repositories/npm-g/files?"+cached, "")
	expect(t, code, 409, "delete in a group", out)
	code, out = e.admin("DELETE", "/api/v1/repositories/mvn-a/files?path=/com/acme/x/1.0/x-1.0.pom", "")
	expect(t, code, 409, "delete in a hosted repository with an index", out)
	code, out = e.admin("DELETE", "/api/v1/repositories/raw-a/files", "")
	expect(t, code, 422, "delete without a path", out)
	code, out = e.admin("DELETE", "/api/v1/repositories/raw-a/files?path=/docs/none.txt", "")
	expect(t, code, 404, "delete an unknown path", out)

	code, out = dev("DELETE", "/api/v1/repositories/raw-a/files?path=/docs/a.txt")
	expect(t, code, 204, "delete in scope", out)
	code, out = e.admin("DELETE", "/api/v1/repositories/npm-p/files?"+cached, "")
	expect(t, code, 204, "evict from a proxy", out)

	var assets, comps, audits int
	e.pool.QueryRow(ctx, `SELECT count(*) FROM asset a JOIN repository r ON r.id = a.repo_id WHERE r.name IN ('raw-a', 'npm-p')`).Scan(&assets)
	e.pool.QueryRow(ctx, `SELECT count(*) FROM component c JOIN repository r ON r.id = c.repo_id WHERE r.name IN ('raw-a', 'npm-p')`).Scan(&comps)
	e.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'content.delete' AND target_id IN ('raw-a/docs/a.txt', 'npm-p/is-odd/-/is-odd-3.0.1.tgz')`).Scan(&audits)
	if assets != 2 || comps != 2 || audits != 2 {
		t.Fatalf("after the deletes: %d files, %d versions, %d audit entries", assets, comps, audits)
	}
}
