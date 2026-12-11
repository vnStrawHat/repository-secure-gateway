package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"rsg/internal/security/auth"
)

func TestOpenAPICoversEveryRoute(t *testing.T) {
	_, mount := setup(t)
	rec := &recorder{}
	mount(rec)
	var doc struct {
		Paths map[string]map[string]any `json:"paths"`
	}
	code, body := fetch(t, mount)
	if code != 200 || json.Unmarshal(body, &doc) != nil {
		t.Fatalf("openapi.json: %d", code)
	}
	documented := map[string]bool{}
	for p, ops := range doc.Paths {
		for m := range ops {
			if m != "parameters" {
				documented[strings.ToUpper(m)+" "+p] = true
			}
		}
	}
	registered := map[string]bool{}
	for _, p := range rec.patterns {
		if strings.Contains(p, " /api/v1/") {
			registered[p] = true
			if !documented[p] {
				t.Errorf("route %q is not in openapi.json", p)
			}
		}
	}
	var extra []string
	for d := range documented {
		if !registered[d] {
			extra = append(extra, d)
		}
	}
	sort.Strings(extra)
	if len(extra) > 0 {
		t.Errorf("documented but not registered: %v", extra)
	}
}

func fetch(t *testing.T, mount func(m interface{ Handle(string, http.Handler) })) (int, []byte) {
	mux := http.NewServeMux()
	mount(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/openapi.json", nil))
	return rec.Code, rec.Body.Bytes()
}

func TestRepositoryLifecycle(t *testing.T) {
	e, _ := setup(t)
	storePath, _ := json.Marshal(filepath.Join(e.dir, "s1"))
	code, out := e.admin("POST", "/api/v1/blob-stores", `{"name":"s1","type":"file","config":{"path":`+string(storePath)+`}}`)
	expect(t, code, 201, "create blob store", out)
	code, out = e.admin("POST", "/api/v1/blob-stores", `{"name":"S1","type":"tape"}`)
	expect(t, code, 422, "invalid blob store", out)
	if f := out["error"].(map[string]any)["fields"].(map[string]any); f["name"] == nil || f["type"] == nil || f["config"] == nil {
		t.Fatalf("fields: %v", f)
	}

	code, out = e.admin("POST", "/api/v1/repositories", `{"name":"maven-internal","format":"maven","type":"hosted","blob_store":"s1"}`)
	expect(t, code, 201, "create hosted", out)
	if out["hosted"].(map[string]any)["write_policy"] != "allow_once" {
		t.Errorf("defaults not filled: %v", out)
	}
	code, out = e.admin("POST", "/api/v1/repositories", `{"name":"maven-central","format":"maven","type":"proxy","blob_store":"s1",
		"proxy":{"url":"https://repo.example.test/maven2","username":"u","password":"upstream-secret"}}`)
	expect(t, code, 201, "create proxy", out)
	p := out["proxy"].(map[string]any)
	if p["password_set"] != true || p["password"] != nil {
		t.Fatalf("proxy secret leaked or unset: %v", p)
	}
	code, out = e.admin("POST", "/api/v1/repositories", `{"name":"maven-group","format":"maven","type":"group","members":["maven-internal","maven-central"]}`)
	expect(t, code, 201, "create group", out)
	code, out = e.admin("POST", "/api/v1/repositories", `{"name":"maven-group","format":"maven","type":"group"}`)
	expect(t, code, 409, "duplicate", out)
	code, out = e.admin("POST", "/api/v1/repositories", `{"name":"x","format":"go","type":"hosted","blob_store":"s1","bogus":1}`)
	expect(t, code, 400, "unknown field", out)
	code, out = e.admin("POST", "/api/v1/repositories", `{"name":"go-hosted","format":"go","type":"hosted","blob_store":"s1"}`)
	expect(t, code, 422, "go hosted", out)

	code, out = e.admin("PUT", "/api/v1/repositories/maven-central", `{"name":"maven-central","format":"maven","type":"proxy","blob_store":"s1",
		"proxy":{"url":"https://repo.example.test/maven2","username":"u","metadata_ttl_minutes":5}}`)
	expect(t, code, 200, "update proxy", out)
	p = out["proxy"].(map[string]any)
	if p["metadata_ttl_minutes"] != 5.0 || p["password_set"] != true {
		t.Fatalf("update: %v", p)
	}
	code, out = e.admin("GET", "/api/v1/repositories", "")
	expect(t, code, 200, "list", out)
	if len(out["list"].([]any)) != 3 {
		t.Fatalf("list: %v", out)
	}

	code, out = e.admin("DELETE", "/api/v1/repositories/maven-internal", "")
	expect(t, code, 409, "delete group member", out)
	code, out = e.admin("DELETE", "/api/v1/blob-stores/s1", "")
	expect(t, code, 409, "delete used blob store", out)
	code, _ = e.admin("DELETE", "/api/v1/repositories/maven-group", "")
	expect(t, code, 204, "delete group", nil)
	code, _ = e.admin("DELETE", "/api/v1/repositories/maven-internal", "")
	expect(t, code, 204, "delete hosted", nil)
	code, _ = e.admin("DELETE", "/api/v1/repositories/maven-internal", "")
	expect(t, code, 404, "delete twice", nil)

	var n int
	e.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action LIKE 'repository.%' OR action LIKE 'blobstore.%'`).Scan(&n)
	if n != 7 { // 1 store + 3 creates + 1 update + 2 deletes
		t.Errorf("audit rows: %d", n)
	}
	var raw string
	e.pool.QueryRow(context.Background(), `SELECT config::text FROM repository WHERE name = 'maven-central'`).Scan(&raw)
	if strings.Contains(raw, "upstream-secret") || !strings.Contains(raw, "sealed:") {
		t.Errorf("proxy password not sealed: %s", raw)
	}
}

func TestPermissionsAndContentRouting(t *testing.T) {
	e, _ := setup(t)
	ctx := context.Background()
	e.admin("POST", "/api/v1/repositories", `{"name":"npm-internal","format":"npm","type":"hosted","blob_store":"file-default"}`)
	e.pool.Exec(ctx, `INSERT INTO users (username, password_hash) VALUES ('dev', $1)`, auth.HashPassword("dev-password-123"))

	code, out, _ := e.do("GET", "/api/v1/repositories", "dev", "dev-password-123", "")
	expect(t, code, 200, "list as dev", out)
	if len(out["list"].([]any)) != 0 {
		t.Fatalf("dev sees repos without privileges: %v", out)
	}
	code, out, _ = e.do("GET", "/api/v1/repositories/npm-internal", "dev", "dev-password-123", "")
	expect(t, code, 404, "hidden repo", out)
	code, out, _ = e.do("POST", "/api/v1/repositories", "dev", "dev-password-123", `{"name":"y","format":"npm","type":"group"}`)
	expect(t, code, 403, "create as dev", out)
	if out["error"].(map[string]any)["code"] != "forbidden" {
		t.Fatalf("error model: %v", out)
	}
	code, out, _ = e.do("GET", "/api/v1/blob-stores", "", "", "")
	expect(t, code, 401, "no credentials", out)

	// Content routes.
	code, _, h := e.do("GET", "/repo/npm-internal/pkg", "", "", "")
	expect(t, code, 401, "content without credentials", nil)
	if h.Get("WWW-Authenticate") == "" {
		t.Error("content routes must challenge")
	}
	code, _, h = e.do("GET", "/repo/nope/pkg", "", "", "")
	expect(t, code, 401, "unknown repo without credentials", nil)
	code, _, _ = e.do("GET", "/repo/npm-internal/pkg", "dev", "dev-password-123", "")
	expect(t, code, 403, "content without privilege", nil)
	code, out, _ = e.do("GET", "/repo/npm-internal/pkg", "admin", e.pw, "")
	expect(t, code, 501, "no module yet", out)
	code, _, _ = e.do("GET", "/repo/nope/pkg", "admin", e.pw, "")
	expect(t, code, 404, "unknown repo", nil)
}

func TestOutboundSettings(t *testing.T) {
	e, _ := setup(t)
	code, out := e.admin("GET", "/api/v1/settings/outbound", "")
	expect(t, code, 200, "get empty", out)
	code, out = e.admin("PUT", "/api/v1/settings/outbound", `{"proxy_url":"socks://x","ca_pem":"junk"}`)
	expect(t, code, 422, "invalid", out)
	code, out = e.admin("PUT", "/api/v1/settings/outbound", `{"proxy_url":"http://proxy.example.test:3128","no_proxy":[".internal.test"],"username":"u","password":"proxy-secret"}`)
	expect(t, code, 200, "save", out)
	if out["password_set"] != true || out["password"] != nil {
		t.Fatalf("secret handling: %v", out)
	}
	code, out = e.admin("GET", "/api/v1/settings/outbound", "")
	expect(t, code, 200, "get", out)
	if out["proxy_url"] != "http://proxy.example.test:3128" || out["password_set"] != true {
		t.Fatalf("stored: %v", out)
	}
	code, out, _ = e.do("PUT", "/api/v1/settings/outbound", "", "", `{}`)
	expect(t, code, 401, "anonymous put", out)
}

// A route answers nobody without a sign-in unless it is listed here: a new
// route is closed before anyone has written its permission test.
func TestEveryRouteNeedsSignIn(t *testing.T) {
	open := map[string]bool{ // signing in and out, and what a client reads before it
		"DELETE /api/v1/session":                true,
		"GET /api/v1/openapi.json":              true,
		"GET /api/v1/auth/methods":              true,
		"GET /api/v1/auth/oidc/{name}/start":    true,
		"GET /api/v1/auth/oidc/{name}/callback": true,
		"GET /api/v1/auth/saml/{name}/start":    true,
		"POST /api/v1/auth/saml/{name}/acs":     true,
		"GET /api/v1/auth/saml/{name}/metadata": true,
	}
	e, mount := setup(t)
	rec := &recorder{}
	mount(rec)
	params := regexp.MustCompile(`\{[^}]*\}`)
	for _, p := range rec.patterns {
		method, path, ok := strings.Cut(p, " ")
		if !ok || !strings.HasPrefix(path, "/api/v1/") || open[p] {
			continue
		}
		body := ""
		if method == "POST" || method == "PUT" {
			body = "{}"
		}
		if code, out, _ := e.do(method, params.ReplaceAllString(path, "x"), "", "", body); code != 401 {
			t.Errorf("%s answers %d to nobody (%v)", p, code, out)
		}
	}
}
