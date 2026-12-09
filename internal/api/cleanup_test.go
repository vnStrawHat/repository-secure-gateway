package api_test

import (
	"context"
	"strings"
	"testing"

	"rsg/internal/repository/cleanup"
)

func TestCleanupPolicies(t *testing.T) {
	e, _ := setup(t)
	ctx := context.Background()
	for _, body := range []string{
		`{"name":"npm-a","format":"npm","type":"hosted","blob_store":"file-default"}`,
		`{"name":"npm-g","format":"npm","type":"group","members":["npm-a"]}`,
		`{"name":"mvn-a","format":"maven","type":"hosted","blob_store":"file-default"}`,
	} {
		code, out := e.admin("POST", "/api/v1/repositories", body)
		expect(t, code, 201, "create repo", out)
	}
	sha := strings.Repeat("cd", 32)
	e.pool.Exec(ctx, `INSERT INTO blob (store_id, sha256, size) SELECT id, $1, 10 FROM blob_store WHERE name = 'file-default'`, sha)
	// is-odd: old and never downloaded; is-even: old but downloaded today; left-pad: new.
	for _, s := range []struct{ name, age string }{{"is-odd", "100 days"}, {"is-even", "100 days"}, {"left-pad", "0 days"}} {
		_, err := e.pool.Exec(ctx, `WITH c AS (INSERT INTO component (repo_id, name, version, created_at)
			SELECT id, $1, '1.0.0', now() - $2::interval FROM repository WHERE name = 'npm-a' RETURNING id, repo_id)
			INSERT INTO asset (repo_id, path, component_id, kind, store_id, sha256, size, last_downloaded)
			SELECT c.repo_id, '/' || $1 || '/-/' || $1 || '-1.0.0.tgz', c.id, 'artifact', s.id, $3, 10,
			       CASE WHEN $1 = 'is-even' THEN now() END
			FROM c, blob_store s WHERE s.name = 'file-default'`, s.name, s.age, sha)
		if err != nil {
			t.Fatal(err)
		}
	}

	for _, c := range []struct {
		body string
		want int
	}{
		{`{"name":"x","format":"npm"}`, 422},                                             // no criterion
		{`{"name":"x","format":"npm","path_regex":"("}`, 422},                            // bad regex
		{`{"name":"x","format":"npm","published_days":0}`, 422},                          // out of range
		{`{"name":"x","format":"npm","published_days":5,"repositories":["mvn-a"]}`, 422}, // wrong format
		{`{"name":"x","format":"npm","published_days":5,"repositories":["npm-g"]}`, 422}, // group
		{`{"name":"x","format":"docker","release_type":"prerelease"}`, 422},              // no pre-releases for Docker
		{`{"name":"x","format":"npm","retain":0}`, 422},
		{`{"name":"x","format":"npm","retain":2,"keep_regex":"["}`, 422},
	} {
		code, out := e.admin("POST", "/api/v1/cleanup-policies", c.body)
		expect(t, code, c.want, c.body, out)
	}
	code, out := e.admin("POST", "/api/v1/cleanup-policies", `{"name":"stale","format":"npm","last_downloaded_days":30,"repositories":["npm-a"]}`)
	expect(t, code, 201, "create", out)
	code, out = e.admin("POST", "/api/v1/cleanup-policies", `{"name":"stale","format":"npm","published_days":1}`)
	expect(t, code, 409, "duplicate", out)

	code, out = e.admin("GET", "/api/v1/cleanup-policies/stale/preview?repository=npm-a", "")
	expect(t, code, 200, "preview", out)
	if out["components"] != 1.0 || out["bytes"] != 10.0 || out["sample"].([]any)[0].(map[string]any)["name"] != "is-odd" {
		t.Fatalf("preview: %v", out)
	}
	code, out = e.admin("GET", "/api/v1/cleanup-policies/stale/preview?repository=mvn-a", "")
	expect(t, code, 404, "preview other format", out)

	code, out = e.admin("PUT", "/api/v1/cleanup-policies/stale", `{"format":"maven","path_regex":"^/is-","repositories":["npm-a"]}`)
	expect(t, code, 200, "update", out)
	if out["format"] != "npm" || out["last_downloaded_days"] != nil {
		t.Fatalf("update keeps format, replaces criteria: %v", out)
	}
	code, out = e.admin("GET", "/api/v1/cleanup-policies/stale/preview?repository=npm-a", "")
	expect(t, code, 200, "preview regex", out)
	if out["components"] != 2.0 {
		t.Fatalf("regex preview: %v", out)
	}
	// A malicious finding keeps the component (Malware exposure evidence).
	e.pool.Exec(ctx, `INSERT INTO finding (repo_id, component_id, advisory_id, kind, severity, has_fix, first_seen)
		SELECT repo_id, id, 'MAL-TEST', 'malicious', 'CRITICAL', false, now() FROM component WHERE name = 'is-even'`)
	code, out = e.admin("GET", "/api/v1/cleanup-policies/stale/preview?repository=npm-a", "")
	expect(t, code, 200, "preview with malicious", out)
	if out["components"] != 1.0 {
		t.Fatalf("malicious kept: %v", out)
	}

	var logs []string
	var reindexed []string
	c := cleanup.New(e.pool)
	c.Reindex = map[string]func(context.Context, string, cleanup.Removed) error{"npm": func(_ context.Context, repo string, removed cleanup.Removed) error {
		for _, n := range removed.Names {
			reindexed = append(reindexed, repo+":"+n[0]+"/"+n[1])
		}
		return nil
	}}
	if err := c.Run(ctx, func(f string, a ...any) { logs = append(logs, f) }); err != nil {
		t.Fatal(err)
	}
	if strings.Join(reindexed, ",") != "npm-a:/is-odd" { // hosted indexes are rewritten (spec 034)
		t.Fatalf("reindexed: %v", reindexed)
	}
	var left []string
	rows, _ := e.pool.Query(ctx, `SELECT name FROM component ORDER BY name`)
	for rows.Next() {
		var n string
		rows.Scan(&n)
		left = append(left, n)
	}
	if strings.Join(left, ",") != "is-even,left-pad" || len(logs) != 1 {
		t.Fatalf("after run: %v %v", left, logs)
	}
	var audits int
	e.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'cleanup.run' AND target_id = 'npm-a'`).Scan(&audits)
	if audits != 1 {
		t.Fatalf("cleanup.run audits: %d", audits)
	}

	code, out = e.admin("DELETE", "/api/v1/cleanup-policies/stale", "")
	expect(t, code, 204, "delete", out)
	code, out = e.admin("GET", "/api/v1/cleanup-policies/stale", "")
	expect(t, code, 404, "deleted", out)
}

// TestCleanupCriteria: release type per format, retain N, keep regex (spec 036).
func TestCleanupCriteria(t *testing.T) {
	e, _ := setup(t)
	ctx := context.Background()
	sha := strings.Repeat("ef", 32)
	e.pool.Exec(ctx, `INSERT INTO blob (store_id, sha256, size) SELECT id, $1, 1 FROM blob_store WHERE name = 'file-default'`, sha)
	versions := map[string][]string{
		"maven": {"1.0", "1.1-SNAPSHOT", "2.0"},
		"npm":   {"1.0.0", "1.1.0-rc.1", "2.0.0"},
		"pypi":  {"1.0", "1.1rc1", "1.2.dev3", "2.0"},
		"go":    {"v1.0.0", "v1.1.0-0.20260101000000-abcdefabcdef", "v2.0.0"},
	}
	for f, vs := range versions {
		kind := `"type":"hosted"`
		if f == "go" { // proxy only
			kind = `"type":"proxy","proxy":{"url":"http://127.0.0.1:1"}`
		}
		code, out := e.admin("POST", "/api/v1/repositories", `{"name":"`+f+`-c","format":"`+f+`",`+kind+`,"blob_store":"file-default"}`)
		expect(t, code, 201, "repo "+f, out)
		for i, v := range vs { // stored in order, one day apart
			if _, err := e.pool.Exec(ctx, `WITH c AS (INSERT INTO component (repo_id, name, version, created_at)
				SELECT id, 'lib', $2, now() - make_interval(days => 10 - $3) FROM repository WHERE name = $1 RETURNING id, repo_id)
				INSERT INTO asset (repo_id, path, component_id, kind, store_id, sha256, size)
				SELECT c.repo_id, '/lib/' || $2 || '/file', c.id, 'artifact', s.id, $4, 1 FROM c, blob_store s WHERE s.name = 'file-default'`,
				f+"-c", v, i, sha); err != nil {
				t.Fatal(err)
			}
		}
	}
	preview := func(policy, repo string) []string {
		t.Helper()
		code, out := e.admin("GET", "/api/v1/cleanup-policies/"+policy+"/preview?repository="+repo, "")
		expect(t, code, 200, "preview "+policy, out)
		var got []string
		for _, x := range out["sample"].([]any) {
			got = append(got, x.(map[string]any)["version"].(string))
		}
		return got
	}
	want := map[string]string{"maven": "1.1-SNAPSHOT", "npm": "1.1.0-rc.1", "pypi": "1.1rc1 1.2.dev3", "go": "v1.1.0-0.20260101000000-abcdefabcdef"}
	for f := range versions {
		code, out := e.admin("POST", "/api/v1/cleanup-policies", `{"name":"pre-`+f+`","format":"`+f+`","release_type":"prerelease"}`)
		expect(t, code, 201, "pre "+f, out)
		if got := strings.Join(preview("pre-"+f, f+"-c"), " "); got != want[f] {
			t.Errorf("%s pre-releases: %q, want %q", f, got, want[f])
		}
	}
	code, out := e.admin("POST", "/api/v1/cleanup-policies", `{"name":"rel","format":"npm","release_type":"release"}`)
	expect(t, code, 201, "rel", out)
	if got := strings.Join(preview("rel", "npm-c"), " "); got != "1.0.0 2.0.0" {
		t.Errorf("releases: %q", got)
	}
	code, out = e.admin("POST", "/api/v1/cleanup-policies", `{"name":"keep2","format":"pypi","retain":2,"keep_regex":"^/lib/1[.]0/"}`)
	expect(t, code, 201, "keep2", out)
	if got := strings.Join(preview("keep2", "pypi-c"), " "); got != "1.1rc1" { // 1.2.dev3 and 2.0 are newest; 1.0 is kept by path
		t.Errorf("retain and keep: %q", got)
	}
}
