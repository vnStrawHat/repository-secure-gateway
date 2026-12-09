package api_test

import (
	"strings"
	"testing"
)

func TestSigningKeys(t *testing.T) {
	e, _ := setup(t)
	code, out := e.admin("POST", "/api/v1/signing-keys", `{"name":"apk-main"}`)
	expect(t, code, 201, "generate", out)
	if out["kind"] != "rsa" || !strings.Contains(out["public_pem"].(string), "PUBLIC KEY") || out["private_pem"] != nil {
		t.Fatalf("key: %v", out)
	}
	code, out = e.admin("POST", "/api/v1/signing-keys", `{"name":"apk-main"}`)
	expect(t, code, 409, "duplicate", out)
	code, out = e.admin("POST", "/api/v1/signing-keys", `{"name":"x","private_pem":"nope"}`)
	expect(t, code, 422, "bad pem", out)
	code, out = e.admin("POST", "/api/v1/signing-keys", `{"name":"deb-main","kind":"openpgp"}`)
	expect(t, code, 201, "openpgp", out)
	if out["kind"] != "openpgp" || !strings.Contains(out["public_pem"].(string), "PGP PUBLIC KEY BLOCK") {
		t.Fatalf("openpgp key: %v", out)
	}
	code, out = e.admin("POST", "/api/v1/repositories", `{"name":"deb-h","format":"apt","type":"hosted","blob_store":"file-default","signing":{"key":"apk-main"}}`)
	expect(t, code, 422, "rsa key for apt", out)
	code, out = e.admin("POST", "/api/v1/repositories", `{"name":"deb-h","format":"apt","type":"hosted","blob_store":"file-default","signing":{"key":"deb-main"}}`)
	expect(t, code, 201, "apt repo", out)
	if a, _ := out["apt"].(map[string]any); a["distribution"] != "stable" {
		t.Fatalf("apt defaults: %v", out["apt"])
	}

	code, out = e.admin("POST", "/api/v1/repositories", `{"name":"apk-h","format":"apk","type":"hosted","blob_store":"file-default","signing":{"key":"apk-main"}}`)
	expect(t, code, 201, "apk repo", out)
	code, out = e.admin("GET", "/api/v1/signing-keys/apk-main", "")
	expect(t, code, 200, "get", out)
	if rs, _ := out["repositories"].([]any); len(rs) != 1 || rs[0] != "apk-h" {
		t.Fatalf("used by: %v", out["repositories"])
	}
	code, out = e.admin("DELETE", "/api/v1/signing-keys/apk-main", "")
	expect(t, code, 409, "delete in use", out)
	code, out = e.admin("DELETE", "/api/v1/repositories/apk-h", "")
	expect(t, code, 204, "delete repo", out)
	code, out = e.admin("DELETE", "/api/v1/signing-keys/apk-main", "")
	expect(t, code, 204, "delete key", out)
	code, out = e.admin("GET", "/api/v1/signing-keys/apk-main", "")
	expect(t, code, 404, "gone", out)
}
