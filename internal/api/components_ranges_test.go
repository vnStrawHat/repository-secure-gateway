package api_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// The component view gives each advisory the version ranges it affects (spec 070).
func TestComponentAdvisoryRanges(t *testing.T) {
	e, _ := setup(t)
	ctx := context.Background()
	code, out := e.admin("POST", "/api/v1/repositories", `{"name":"npm-a","format":"npm","type":"hosted","blob_store":"file-default"}`)
	expect(t, code, 201, "create repo", out)
	sha := strings.Repeat("ef", 32)
	if _, err := e.pool.Exec(ctx, `WITH b AS (INSERT INTO blob (store_id, sha256, size) SELECT id, $1, 42 FROM blob_store WHERE name = 'file-default' RETURNING store_id),
		c AS (INSERT INTO component (repo_id, namespace, name, version) SELECT id, '', 'is-odd', '3.0.1' FROM repository WHERE name = 'npm-a' RETURNING id, repo_id)
		INSERT INTO asset (repo_id, path, component_id, kind, store_id, sha256, size) SELECT c.repo_id, '/is-odd/-/is-odd-3.0.1.tgz', c.id, 'artifact', b.store_id, $1, 42 FROM c, b`, sha); err != nil {
		t.Fatal(err)
	}

	// Two stretches in one range, its events out of order as a source may give them, the second repeated by another entry that comes first with an open one, and two versions named one by one.
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("GHSA-test-0001.json")
	io.WriteString(w, `{"id":"GHSA-test-0001","modified":"2024-02-01T00:00:00Z","published":"2024-01-01T00:00:00Z","summary":"odd",
		"affected":[{"package":{"ecosystem":"npm","name":"is-odd"},
			"ranges":[{"type":"SEMVER","events":[{"introduced":"4.0.0"}]},{"type":"SEMVER","events":[{"introduced":"3.0.0"},{"fixed":"3.0.2"}]}]},
		{"package":{"ecosystem":"npm","name":"is-odd"},"versions":["3.0.0","3.0.1"],
			"ranges":[{"type":"SEMVER","events":[{"introduced":"3.0.0"},{"fixed":"2.0.1"},{"introduced":"0"},{"fixed":"3.0.2"}]}]}]}`)
	zw.Close()
	req, _ := http.NewRequest("POST", e.url+"/api/v1/intel/sources/osv/import?ecosystem=npm", &buf)
	req.SetBasicAuth("admin", e.pw)
	req.Header.Set("Content-Type", "application/zip")
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("import: %v %v", res.Status, err)
	}
	res.Body.Close()

	code, out = e.admin("GET", "/api/v1/repositories/npm-a/components?name=is-odd", "")
	expect(t, code, 200, "component", out)
	advs := out["advisories"].([]any)
	if len(advs) != 1 {
		t.Fatalf("advisories: %v", out)
	}
	a := advs[0].(map[string]any)
	got, _ := json.Marshal(a["ranges"])
	want := `[{"fixed":"2.0.1","introduced":"0"},{"fixed":"3.0.2","introduced":"3.0.0"},{"introduced":"4.0.0"}]`
	if string(got) != want || a["listed"] != 2.0 || len(a["versions"].([]any)) != 1 {
		t.Fatalf("ranges %s, want %s; listed %v, versions %v", got, want, a["listed"], a["versions"])
	}
}
