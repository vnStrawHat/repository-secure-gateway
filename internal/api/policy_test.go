package api_test

import (
	"context"
	"strconv"
	"testing"
)

func TestPolicyAPI(t *testing.T) {
	e, _ := setup(t)
	ctx := context.Background()
	for _, body := range []string{
		`{"name":"npm-a","format":"npm","type":"hosted","blob_store":"file-default"}`,
		`{"name":"npm-g","format":"npm","type":"group","members":["npm-a"]}`,
	} {
		code, out := e.admin("POST", "/api/v1/repositories", body)
		expect(t, code, 201, "create repo", out)
	}

	code, out := e.admin("POST", "/api/v1/policy/rules", `{"name":"block-high","min_severity":"HIGH","action":"block","enabled":true}`)
	expect(t, code, 201, "create rule", out)
	id := int(out["id"].(float64))
	code, out = e.admin("POST", "/api/v1/policy/rules", `{"name":"block-high","min_cvss":7,"action":"block"}`)
	expect(t, code, 409, "duplicate rule", out)
	code, out = e.admin("POST", "/api/v1/policy/rules", `{"name":"x","action":"deny","repository":"nope"}`)
	expect(t, code, 422, "bad rule", out)
	if f := out["error"].(map[string]any)["fields"].(map[string]any); len(f) != 3 {
		t.Fatalf("fields: %v", f)
	}
	code, out = e.admin("PUT", "/api/v1/policy/rules/"+itoa(id), `{"name":"block-high","min_severity":"CRITICAL","action":"warn","enabled":true,"repository":"npm-a"}`)
	expect(t, code, 200, "update rule", out)
	if out["repository"] != "npm-a" || out["action"] != "warn" {
		t.Fatalf("updated: %v", out)
	}
	code, out = e.admin("GET", "/api/v1/policy/rules", "")
	expect(t, code, 200, "list rules", out)
	if len(out["list"].([]any)) != 1 {
		t.Fatalf("rules: %v", out)
	}

	code, out = e.admin("POST", "/api/v1/policy/exceptions", `{"format":"npm","package":"left-*","versions":">=1.0.0","reason":"vetted"}`)
	expect(t, code, 201, "create exception", out)
	if out["approved_by"] != "admin" {
		t.Fatalf("exception: %v", out)
	}
	xid := int(out["id"].(float64))
	code, out = e.admin("GET", "/api/v1/policy/exceptions", "")
	if len(out["list"].([]any)) != 1 {
		t.Fatalf("exceptions: %d %v", code, out)
	}
	code, out = e.admin("DELETE", "/api/v1/policy/exceptions/"+itoa(xid), "")
	expect(t, code, 204, "delete exception", out)

	code, out = e.admin("PUT", "/api/v1/repositories/npm-a/whitelist", `{"enabled":true,"entries":[{"package":"left-pad","versions":"1.3.0"},{"package":"","versions":">="}]}`)
	expect(t, code, 422, "bad whitelist", out)
	code, out = e.admin("PUT", "/api/v1/repositories/npm-a/whitelist", `{"enabled":true,"entries":[{"package":"left-pad","versions":"1.3.0"}]}`)
	expect(t, code, 200, "whitelist", out)
	code, out = e.admin("PUT", "/api/v1/repositories/npm-g/whitelist", `{"enabled":true,"entries":[]}`)
	expect(t, code, 404, "group whitelist", out)

	// Check and components, through the group.
	var repoID int64
	e.pool.QueryRow(ctx, `SELECT id FROM repository WHERE name = 'npm-a'`).Scan(&repoID)
	for _, v := range []string{"1.3.0", "1.10.0", "1.2.0"} {
		e.pool.Exec(ctx, `INSERT INTO component (repo_id, name, version) VALUES ($1, 'left-pad', $2)`, repoID, v)
	}
	code, out = e.admin("GET", "/api/v1/policy/check?repository=npm-g&name=left-pad&version=1.2.0", "")
	expect(t, code, 200, "check", out)
	if out["action"] != "block" || out["repository"] != "npm-a" || len(out["steps"].([]any)) != 3 {
		t.Fatalf("check: %v", out)
	}
	code, out = e.admin("GET", "/api/v1/repositories/npm-g/components?name=left-pad", "")
	expect(t, code, 200, "components", out)
	vs := out["versions"].([]any)
	if len(vs) != 3 || vs[0].(map[string]any)["version"] != "1.10.0" || vs[1].(map[string]any)["action"] != "allow" || out["whitelist_enabled"] != true {
		t.Fatalf("components: %v", out)
	}
	code, out = e.admin("DELETE", "/api/v1/policy/rules/"+itoa(id), "")
	expect(t, code, 204, "delete rule", out)
	if code, _, _ := e.do("GET", "/api/v1/policy/rules", "", "", ""); code != 401 {
		t.Fatalf("anonymous: %d", code)
	}
}

func itoa(i int) string { return strconv.Itoa(i) }
