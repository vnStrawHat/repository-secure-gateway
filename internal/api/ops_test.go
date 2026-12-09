package api_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestOperationsAPI(t *testing.T) {
	e, _ := setup(t)
	ctx := context.Background()
	if _, err := e.pool.Exec(ctx, `INSERT INTO task (type, name, schedule) VALUES ('noop', 'ops-test', '0 0 * * *')`); err != nil {
		t.Fatal(err)
	}

	code, out := e.admin("GET", "/api/v1/tasks", "")
	expect(t, code, 200, "list tasks", out)
	found := false
	for _, it := range out["list"].([]any) {
		if m := it.(map[string]any); m["name"] == "ops-test" {
			found = m["last"] == nil && m["schedule"] == "0 0 * * *"
		}
	}
	if !found {
		t.Fatalf("tasks: %v", out)
	}

	code, out = e.admin("POST", "/api/v1/tasks/ops-test/run", "")
	expect(t, code, 202, "run now", out)
	id := int64(out["id"].(float64))
	code, out = e.admin("POST", "/api/v1/tasks/ops-test/run", "")
	expect(t, code, 409, "second run while queued", out)
	code, out = e.admin("POST", "/api/v1/tasks/nope/run", "")
	expect(t, code, 404, "unknown task", out)

	code, out = e.admin("GET", "/api/v1/jobs?task=ops-test", "")
	expect(t, code, 200, "jobs", out)
	if l := out["list"].([]any); len(l) != 1 || l[0].(map[string]any)["status"] != "queued" {
		t.Fatalf("jobs: %v", out)
	}
	code, out = e.admin("GET", fmt.Sprintf("/api/v1/jobs/%d", id), "")
	expect(t, code, 200, "job", out)
	if out["task"] != "ops-test" || out["log"] != "" {
		t.Fatalf("job: %v", out)
	}
	code, out = e.admin("GET", fmt.Sprintf("/api/v1/jobs?before=%d", id), "")
	expect(t, code, 200, "jobs before cursor", out)
	if len(out["list"].([]any)) != 0 {
		t.Fatalf("cursor: %v", out)
	}

	code, out = e.admin("GET", "/api/v1/audit?action=task.", "")
	expect(t, code, 200, "audit", out)
	if l := out["list"].([]any); len(l) != 1 || l[0].(map[string]any)["target_id"] != "ops-test" {
		t.Fatalf("audit: %v", out)
	}

	// Schedules are editable; jobs can be cancelled (spec 034).
	code, out = e.admin("PUT", "/api/v1/tasks/ops-test", `{"schedule":"15 2 * * *","enabled":false}`)
	expect(t, code, 204, "update task", out)
	code, out = e.admin("PUT", "/api/v1/tasks/ops-test", `{"schedule":"every day","enabled":true}`)
	expect(t, code, 422, "bad cron", out)
	code, out = e.admin("PUT", "/api/v1/tasks/nope", `{"schedule":"15 2 * * *","enabled":true}`)
	expect(t, code, 404, "unknown task", out)
	code, out = e.admin("PUT", "/api/v1/tasks/intel-sync:osv", `{"schedule":"15 2 * * *","enabled":true}`)
	expect(t, code, 409, "intel task", out)
	code, out = e.admin("POST", fmt.Sprintf("/api/v1/jobs/%d/cancel", id), "")
	expect(t, code, 202, "cancel queued job", out)
	code, out = e.admin("POST", fmt.Sprintf("/api/v1/jobs/%d/cancel", id), "")
	expect(t, code, 409, "cancel finished job", out)
	code, out = e.admin("GET", "/api/v1/jobs?status=cancelled", "")
	expect(t, code, 200, "cancelled jobs", out)
	if l := out["list"].([]any); len(l) != 1 {
		t.Fatalf("cancelled jobs: %v", out)
	}
	var moveJob int64
	if err := e.pool.QueryRow(ctx, `INSERT INTO job (type, status) VALUES ('repo-move-blobstore', 'queued') RETURNING id`).Scan(&moveJob); err != nil {
		t.Fatal(err)
	}
	code, out = e.admin("POST", fmt.Sprintf("/api/v1/jobs/%d/cancel", moveJob), "")
	expect(t, code, 409, "cancel a move", out)
	code, out = e.admin("GET", "/api/v1/audit?action=job.cancel", "")
	expect(t, code, 200, "cancel audit", out)
	if l := out["list"].([]any); len(l) != 1 {
		t.Fatalf("cancel audit: %v", out)
	}
	code, out = e.admin("GET", "/api/v1/audit?from=yesterday", "")
	expect(t, code, 422, "bad from", out)
	// Each action once, sorted, however many entries carry it.
	code, out = e.admin("GET", "/api/v1/audit/actions", "")
	expect(t, code, 200, "audit actions", out)
	actions := out["list"].([]any)
	if !slices.Contains(actions, any("job.cancel")) || !slices.IsSortedFunc(actions, func(a, b any) int { return strings.Compare(a.(string), b.(string)) }) ||
		len(slices.Compact(slices.Clone(actions))) != len(actions) {
		t.Fatalf("audit actions: %v", actions)
	}

	code, out = e.admin("GET", "/api/v1/blob-stores", "")
	expect(t, code, 200, "blob stores", out)
	u := out["list"].([]any)[0].(map[string]any)["usage"].(map[string]any)
	if u["blobs"] != 0.0 || u["repositories"] != 0.0 {
		t.Fatalf("usage: %v", u)
	}

	code, _, _ = e.do("GET", "/api/v1/audit", "", "", "")
	expect(t, code, 401, "audit anonymous", nil)
}
