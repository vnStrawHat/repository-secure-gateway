package api_test

import (
	"context"
	"testing"

	"rsg/internal/security/auth"
)

// TestUIAdditions covers the API fields the UI relies on (spec 013).
func TestUIAdditions(t *testing.T) {
	e, _ := setup(t)
	ctx := context.Background()

	code, out := e.admin("GET", "/api/v1/me", "")
	expect(t, code, 200, "me", out)
	if sys := out["system"].([]any); len(sys) != 18 {
		t.Fatalf("admin system grants: %v", sys)
	}
	e.pool.Exec(ctx, `INSERT INTO users (username, password_hash) VALUES ('dev', $1)`, auth.HashPassword("dev-password-123"))
	code, out, _ = e.do("GET", "/api/v1/me", "dev", "dev-password-123", "")
	expect(t, code, 200, "me as dev", out)
	if sys := out["system"].([]any); len(sys) != 0 {
		t.Fatalf("dev system grants: %v", sys)
	}

	code, out = e.admin("POST", "/api/v1/repositories", `{"name":"npm-p","format":"npm","type":"proxy","blob_store":"file-default","proxy":{"url":"https://registry.example.test"}}`)
	expect(t, code, 201, "create", out)
	if out["can_edit"] != true {
		t.Fatalf("can_edit: %v", out)
	}
	code, out = e.admin("PUT", "/api/v1/repositories/npm-p/status", `{"status":"offline"}`)
	expect(t, code, 200, "offline", out)
	if out["status"] != "offline" {
		t.Fatalf("status: %v", out)
	}
	// The upstream breaker never brings an offline repository back.
	if err := e.repos.SetStatus(ctx, "npm-p", "active"); err != nil {
		t.Fatal(err)
	}
	_, out = e.admin("GET", "/api/v1/repositories/npm-p", "")
	if out["status"] != "offline" {
		t.Fatalf("breaker overrode offline: %v", out)
	}
	code, out = e.admin("PUT", "/api/v1/repositories/npm-p/status", `{"status":"moving"}`)
	expect(t, code, 422, "invalid status", out)
	e.pool.Exec(ctx, `UPDATE repository SET status = 'moving' WHERE name = 'npm-p'`)
	e.repos.SetStatus(ctx, "npm-p", "circuit_open") // drops the cache; status stays moving
	code, out = e.admin("PUT", "/api/v1/repositories/npm-p/status", `{"status":"active"}`)
	expect(t, code, 409, "while moving", out)
	e.pool.Exec(ctx, `UPDATE repository SET status = 'circuit_open' WHERE name = 'npm-p'`)
	code, out = e.admin("PUT", "/api/v1/repositories/npm-p/status", `{"status":"active"}`)
	expect(t, code, 200, "online", out)
	code, out = e.admin("PUT", "/api/v1/repositories/nope/status", `{"status":"active"}`)
	expect(t, code, 404, "unknown", out)

	var n int
	e.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'repository.status'`).Scan(&n)
	if n != 2 {
		t.Fatalf("status audit rows: %d", n)
	}
}
