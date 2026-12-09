package api_test

import (
	"context"
	"strings"
	"testing"
)

func TestSearchAndBrowse(t *testing.T) {
	e, _ := setup(t)
	ctx := context.Background()
	for _, body := range []string{
		`{"name":"npm-a","format":"npm","type":"hosted","blob_store":"file-default"}`,
		`{"name":"npm-b","format":"npm","type":"hosted","blob_store":"file-default"}`,
		`{"name":"npm-g","format":"npm","type":"group","members":["npm-a","npm-b"]}`,
		`{"name":"mvn-a","format":"maven","type":"hosted","blob_store":"file-default"}`,
	} {
		code, out := e.admin("POST", "/api/v1/repositories", body)
		expect(t, code, 201, "create repo", out)
	}
	sha := strings.Repeat("ab", 32)
	seed := []struct{ repo, ns, name, ver string }{
		{"npm-a", "", "is-number", "7.0.0"}, {"npm-a", "", "is-odd", "3.0.1"}, {"npm-b", "", "is-number", "7.0.0"},
		{"npm-b", "@demo", "colorkit", "2.4.1"}, {"mvn-a", "com.example", "is-kit", "1.0"},
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO blob (store_id, sha256, size) SELECT id, $1, 42 FROM blob_store WHERE name = 'file-default'`, sha); err != nil {
		t.Fatal(err)
	}
	for i, s := range seed {
		_, err := e.pool.Exec(ctx, `WITH c AS (INSERT INTO component (repo_id, namespace, name, version)
			SELECT id, $2, $3, $4 FROM repository WHERE name = $1 RETURNING id, repo_id)
			INSERT INTO asset (repo_id, path, component_id, kind, store_id, sha256, size)
			SELECT c.repo_id, $3 || '/-/' || $3 || '-' || $4 || '.tgz', c.id, 'artifact', s.id, $5, 42
			FROM c, blob_store s WHERE s.name = 'file-default'`, s.repo, s.ns, s.name, s.ver, sha)
		if err != nil {
			t.Fatalf("seed %d: %v", i, err)
		}
	}

	code, out := e.admin("GET", "/api/v1/search?q=IS-", "")
	expect(t, code, 200, "search", out)
	if out["total"] != 4.0 {
		t.Fatalf("total: %v", out)
	}
	facets := out["facets"].(map[string]any)
	if f := facets["format"].([]any); len(f) != 2 || f[0].(map[string]any)["value"] != "npm" || f[0].(map[string]any)["count"] != 3.0 {
		t.Fatalf("format facet: %v", f)
	}
	code, out = e.admin("GET", "/api/v1/search?q=is-&format=maven", "")
	expect(t, code, 200, "search maven", out)
	if out["total"] != 1.0 || len(out["facets"].(map[string]any)["format"].([]any)) != 2 {
		t.Fatalf("format filter keeps its facet: %v", out)
	}
	code, out = e.admin("GET", "/api/v1/search?q=is-&repository=npm-g", "")
	expect(t, code, 200, "search group", out)
	if out["total"] != 3.0 {
		t.Fatalf("group scope: %v", out)
	}
	code, out = e.admin("GET", "/api/v1/search?q=7.0.0", "")
	expect(t, code, 200, "search version", out)
	if out["total"] != 2.0 {
		t.Fatalf("version: %v", out)
	}
	code, out = e.admin("GET", "/api/v1/search?q="+sha, "")
	expect(t, code, 200, "search sha", out)
	if out["file"] == nil || out["total"] != 5.0 {
		t.Fatalf("sha: %v", out)
	}
	code, out = e.admin("GET", "/api/v1/search?q=%25", "")
	expect(t, code, 422, "short query", out)

	code, out = e.admin("GET", "/api/v1/repositories/npm-g/tree", "")
	expect(t, code, 200, "tree root", out)
	labels := func(o map[string]any) (s []string) {
		for _, n := range o["nodes"].([]any) {
			s = append(s, n.(map[string]any)["label"].(string))
		}
		return s
	}
	if got := strings.Join(labels(out), ","); got != "@demo,is-number,is-odd" {
		t.Fatalf("root: %s", got)
	}
	code, out = e.admin("GET", "/api/v1/repositories/npm-g/tree?name=is-number", "")
	expect(t, code, 200, "versions", out)
	if n := out["nodes"].([]any); len(n) != 1 || n[0].(map[string]any)["repository"] != "npm-a" {
		t.Fatalf("first member holds the version: %v", out)
	}
	code, out = e.admin("GET", "/api/v1/repositories/npm-g/tree?name=is-number&version=7.0.0", "")
	expect(t, code, 200, "files", out)
	if got := strings.Join(labels(out), ","); got != "is-number-7.0.0.tgz" {
		t.Fatalf("files: %s", got)
	}
	code, out = e.admin("GET", "/api/v1/repositories/npm-g/tree?filter=odd", "")
	expect(t, code, 200, "filter", out)
	if out["total"] != 1.0 {
		t.Fatalf("filter: %v", out)
	}
	code, out = e.admin("GET", "/api/v1/repositories/npm-g/tree?limit=1&offset=1", "")
	expect(t, code, 200, "paging", out)
	if out["total"] != 3.0 || strings.Join(labels(out), ",") != "is-number" {
		t.Fatalf("paging: %v", out)
	}

	code, out = e.admin("GET", "/api/v1/repositories/npm-g/node?name=is-number&version=7.0.0", "")
	expect(t, code, 200, "version node", out)
	if out["repository"] != "npm-a" || out["files"] != 1.0 || out["bytes"] != 42.0 {
		t.Fatalf("version node: %v", out)
	}
	code, out = e.admin("GET", "/api/v1/repositories/npm-g/node?path=is-odd/-/is-odd-3.0.1.tgz", "")
	expect(t, code, 200, "file node", out)
	if out["sha256"] != sha || out["blob_store"] != "file-default" {
		t.Fatalf("file node: %v", out)
	}
	code, out = e.admin("GET", "/api/v1/repositories/npm-g/node?namespace=@demo", "")
	expect(t, code, 200, "namespace node", out)
	if out["names"] != 1.0 {
		t.Fatalf("namespace node: %v", out)
	}
	code, out = e.admin("GET", "/api/v1/repositories/npm-g/node?name=nope&version=1", "")
	expect(t, code, 404, "missing node", out)

	// A user who may only browse npm-* repositories sees nothing of mvn-a.
	for _, c := range [][2]string{
		{"/api/v1/privileges", `{"name":"npm-browse","type":"repo","repo":"npm-*","format":"npm","actions":["browse","read"]}`},
		{"/api/v1/roles", `{"name":"npm-dev","description":"","children":[],"privileges":["npm-browse"]}`},
		{"/api/v1/users", `{"username":"dev1","password":"dev1-password-123","email":"","status":"active","roles":["npm-dev"]}`},
	} {
		code, out = e.admin("POST", c[0], c[1])
		expect(t, code, 201, "create "+c[0], out)
	}
	code, out, _ = e.do("GET", "/api/v1/search?q=is-", "dev1", "dev1-password-123", "")
	expect(t, code, 200, "limited search", out)
	if out["total"] != 3.0 || len(out["facets"].(map[string]any)["format"].([]any)) != 1 {
		t.Fatalf("limited search: %v", out)
	}
	code, out, _ = e.do("GET", "/api/v1/search?q=is-&repository=mvn-a", "dev1", "dev1-password-123", "")
	expect(t, code, 200, "hidden repository filter", out)
	if out["total"] != 0.0 {
		t.Fatalf("hidden repository: %v", out)
	}
	code, out, _ = e.do("GET", "/api/v1/repositories/mvn-a/tree", "dev1", "dev1-password-123", "")
	expect(t, code, 404, "hidden tree", out)
	code, out, _ = e.do("GET", "/api/v1/repositories/npm-a/node?path=is-odd/-/is-odd-3.0.1.tgz", "dev1", "dev1-password-123", "")
	expect(t, code, 200, "file node without policy:read", out)
	if _, ok := out["recent"]; ok {
		t.Fatalf("download history shown without policy:read: %v", out)
	}

	// A user who may only see the group searches its members, shown as the group.
	for _, c := range [][2]string{
		{"/api/v1/privileges", `{"name":"group-browse","type":"repo","repo":"npm-g","format":"npm","actions":["browse","read"]}`},
		{"/api/v1/roles", `{"name":"group-dev","description":"","children":[],"privileges":["group-browse"]}`},
		{"/api/v1/users", `{"username":"dev2","password":"dev2-password-123","email":"","status":"active","roles":["group-dev"]}`},
	} {
		code, out = e.admin("POST", c[0], c[1])
		expect(t, code, 201, "create "+c[0], out)
	}
	code, out, _ = e.do("GET", "/api/v1/search?q=is-", "dev2", "dev2-password-123", "")
	expect(t, code, 200, "group-only search", out)
	if out["total"] != 3.0 {
		t.Fatalf("group-only total: %v", out)
	}
	for _, it := range out["items"].([]any) {
		if r := it.(map[string]any)["repository"]; r != "npm-g" {
			t.Fatalf("member shown instead of group: %v", it)
		}
	}
	if f := out["facets"].(map[string]any)["repository"].([]any); len(f) != 1 || f[0].(map[string]any)["count"] != 3.0 {
		t.Fatalf("group facet: %v", f)
	}

	// A version's node carries the decision of the component view (spec 070): a
	// whitelist on npm-a allows is-number and blocks is-odd, directly and through the group.
	code, out = e.admin("PUT", "/api/v1/repositories/npm-a/whitelist", `{"enabled":true,"entries":[{"package":"is-number","versions":"7.0.0"}]}`)
	expect(t, code, 200, "whitelist", out)
	for _, c := range [][3]string{{"npm-a", "is-odd", "block"}, {"npm-g", "is-odd", "block"}, {"npm-g", "is-number", "allow"}} {
		code, out = e.admin("GET", "/api/v1/repositories/"+c[0]+"/tree?name="+c[1], "")
		expect(t, code, 200, "versions of "+c[1], out)
		node := out["nodes"].([]any)[0].(map[string]any)
		code, out = e.admin("GET", "/api/v1/repositories/"+c[0]+"/components?name="+c[1], "")
		expect(t, code, 200, "component "+c[1], out)
		if view := out["versions"].([]any)[0].(map[string]any); node["action"] != c[2] || view["action"] != c[2] {
			t.Fatalf("%s in %s: the tree says %v, the component %v, want %s", c[1], c[0], node["action"], view["action"], c[2])
		}
	}
	code, out = e.admin("GET", "/api/v1/repositories/npm-g/tree", "")
	expect(t, code, 200, "names", out)
	if a, ok := out["nodes"].([]any)[0].(map[string]any)["action"]; ok {
		t.Fatalf("a node above a version has a decision: %v", a)
	}
}
