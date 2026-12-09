package api_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

// TestInvalidateCache (spec 050): after an invalidation a proxy fetches
// metadata and not-found paths again, under a long TTL, also through a group.
func TestInvalidateCache(t *testing.T) {
	e, _ := setup(t)
	for _, body := range []string{
		`{"name":"mvn-origin","format":"maven","type":"hosted","blob_store":"file-default","hosted":{"write_policy":"allow","version_policy":"mixed"}}`,
		`{"name":"mvn-proxy","format":"maven","type":"proxy","blob_store":"file-default","proxy":{"url":"` + e.url + `/repo/mvn-origin/","username":"admin","password":"` + e.pw +
			`","content_ttl_minutes":1440,"metadata_ttl_minutes":1440,"negative_ttl_minutes":1440}}`,
		`{"name":"mvn-group","format":"maven","type":"group","members":["mvn-proxy"]}`,
	} {
		code, out := e.admin("POST", "/api/v1/repositories", body)
		expect(t, code, 201, "create", out)
	}
	raw := func(method, path, body string) (int, string) {
		req, _ := http.NewRequest(method, e.url+path, strings.NewReader(body))
		req.SetBasicAuth("admin", e.pw)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	md := "/com/example/x/maven-metadata.xml"
	meta := func(v string) string {
		return "<metadata><groupId>com.example</groupId><artifactId>x</artifactId><versioning><latest>" + v + "</latest><versions><version>" + v + "</version></versions></versioning></metadata>"
	}
	if c, _ := raw("PUT", "/repo/mvn-origin"+md, meta("1.0")); c != 201 {
		t.Fatalf("origin metadata: %d", c)
	}
	jar := "/com/example/x/2.0/x-2.0.jar"
	if c, _ := raw("GET", "/repo/mvn-group"+md, ""); c != 200 {
		t.Fatalf("first read: %d", c)
	}
	if c, _ := raw("GET", "/repo/mvn-group"+jar, ""); c != 404 {
		t.Fatalf("missing jar: %d", c)
	}
	raw("PUT", "/repo/mvn-origin"+md, meta("2.0"))
	raw("PUT", "/repo/mvn-origin"+jar, "jar")
	if _, b := raw("GET", "/repo/mvn-group"+md, ""); !strings.Contains(b, "1.0") {
		t.Fatalf("cached metadata before invalidation: %s", b)
	}
	if c, _ := raw("GET", "/repo/mvn-group"+jar, ""); c != 404 {
		t.Fatalf("cached not-found before invalidation: %d", c)
	}

	code, out := e.admin("POST", "/api/v1/repositories/mvn-origin/invalidate-cache", "")
	expect(t, code, 409, "hosted", out)
	code, out = e.admin("POST", "/api/v1/repositories/mvn-group/invalidate-cache", "")
	expect(t, code, 200, "group", out)
	if ps := out["proxies"].([]any); len(ps) != 1 || ps[0] != "mvn-proxy" {
		t.Fatalf("proxies: %v", out)
	}
	if _, b := raw("GET", "/repo/mvn-group"+md, ""); !strings.Contains(b, "2.0") {
		t.Fatalf("metadata after invalidation: %s", b)
	}
	if c, _ := raw("GET", "/repo/mvn-group"+jar, ""); c != 200 {
		t.Fatalf("jar after invalidation: %d", c)
	}
	var audits int
	e.pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_log WHERE action = 'repository.invalidate-cache' AND target_id = 'mvn-group'`).Scan(&audits)
	if audits != 1 {
		t.Fatalf("audit: %d", audits)
	}

	// Rebuild metadata: queued once per repository; groups have none.
	code, out = e.admin("POST", "/api/v1/repositories/mvn-group/rebuild-metadata", "")
	expect(t, code, 409, "rebuild group", out)
	// The content check is for hosted repositories (spec 052).
	code, out = e.admin("POST", "/api/v1/repositories/mvn-proxy/rebuild-metadata", `{"check_content":true}`)
	expect(t, code, 409, "content check on a proxy", out)
	var first any
	for i, body := range []string{`{"check_content":true}`, ""} {
		code, out = e.admin("POST", "/api/v1/repositories/mvn-origin/rebuild-metadata", body)
		expect(t, code, 202, "rebuild hosted", out)
		if out["check_content"] != true { // the second request gets the queued job, which checks content
			t.Fatalf("request %d: %v", i, out)
		}
		if i == 0 {
			first = out["id"]
		} else if out["id"] != first {
			t.Fatalf("second request: job %v, want %v", out["id"], first)
		}
	}
	var jobs int
	e.pool.QueryRow(t.Context(), `SELECT count(*) FROM job WHERE type = 'repo-rebuild-metadata' AND payload->>'repository' = 'mvn-origin'`).Scan(&jobs)
	if jobs != 1 {
		t.Fatalf("jobs: %d", jobs)
	}
}
