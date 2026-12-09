package api_test

import (
	"encoding/json"
	"testing"
)

// Changes made through the access API take effect on the next request.
func TestAccessAPI(t *testing.T) {
	e, _ := setup(t)
	code, out := e.admin("POST", "/api/v1/repositories", `{"name":"npm-a","format":"npm","type":"hosted","blob_store":"file-default"}`)
	expect(t, code, 201, "create repo", out)
	code, out = e.admin("POST", "/api/v1/privileges", `{"name":"npm-read","type":"repo","repo":"npm-*","format":"npm","actions":["browse","read"]}`)
	expect(t, code, 201, "create privilege", out)
	code, out = e.admin("POST", "/api/v1/roles", `{"name":"dev","privileges":["npm-read"]}`)
	expect(t, code, 201, "create role", out)
	code, out = e.admin("POST", "/api/v1/users", `{"username":"dev1","password":"dev1-password-12","roles":["dev"]}`)
	expect(t, code, 201, "create user", out)
	if out["status"] != "active" || len(out["roles"].([]any)) != 1 {
		t.Fatalf("user: %v", out)
	}
	code, out = e.admin("POST", "/api/v1/users", `{"username":"dev2","password":"short"}`)
	expect(t, code, 422, "bad password", out)

	dev := func(method, path string) int {
		code, _, _ := e.do(method, path, "dev1", "dev1-password-12", "")
		return code
	}
	expect(t, dev("GET", "/api/v1/repositories/npm-a"), 200, "dev reads npm-a", nil)
	expect(t, dev("GET", "/api/v1/users"), 403, "dev lists users", nil)

	code, out = e.admin("PUT", "/api/v1/users/dev1", `{"status":"active","roles":[]}`)
	expect(t, code, 200, "remove role", out)
	expect(t, dev("GET", "/api/v1/repositories/npm-a"), 404, "dev without role", nil)
	code, out = e.admin("PUT", "/api/v1/users/dev1", `{"status":"disabled","roles":["dev"]}`)
	expect(t, code, 200, "disable", out)
	expect(t, dev("GET", "/api/v1/repositories/npm-a"), 401, "disabled dev", nil)

	code, out = e.admin("PUT", "/api/v1/users/admin", `{"status":"active","roles":[]}`)
	expect(t, code, 409, "demote last admin", out)
	code, out = e.admin("DELETE", "/api/v1/roles/admin", "")
	expect(t, code, 409, "delete admin role", out)
	code, out = e.admin("DELETE", "/api/v1/privileges/npm-read", "")
	expect(t, code, 204, "delete privilege", out)

	// Anonymous is set per repository (spec 049).
	code, _, _ = e.do("GET", "/api/v1/repositories/npm-a", "", "", "")
	expect(t, code, 401, "anonymous before", nil)
	code, out = e.admin("GET", "/api/v1/repositories/npm-a", "")
	expect(t, code, 200, "get npm-a", out)
	out["anonymous"] = true
	delete(out, "can_edit")
	body, _ := json.Marshal(out)
	code, out = e.admin("PUT", "/api/v1/repositories/npm-a", string(body))
	expect(t, code, 200, "open npm-a", out)
	code, _, _ = e.do("GET", "/api/v1/repositories/npm-a", "", "", "")
	expect(t, code, 200, "anonymous reads npm-a", nil)
	code, _, _ = e.do("GET", "/api/v1/repositories", "", "", "")
	expect(t, code, 200, "anonymous lists", nil)
	if c, _, _ := e.do("PUT", "/repo/npm-a/x", "{}", "", ""); c != 401 && c != 403 {
		t.Fatalf("anonymous write: %d", c)
	}
}
