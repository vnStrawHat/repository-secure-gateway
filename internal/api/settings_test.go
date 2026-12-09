package api_test

import "testing"

// TestRetentionSettings (spec 053): read, save, validate, permission.
func TestRetentionSettings(t *testing.T) {
	e, _ := setup(t)
	code, out := e.admin("GET", "/api/v1/settings/retention", "")
	expect(t, code, 200, "get", out)
	if out["download_log_months"] != float64(6) {
		t.Fatalf("default: %v", out)
	}
	code, out = e.admin("PUT", "/api/v1/settings/retention", `{"download_log_months":3}`)
	expect(t, code, 200, "put", out)
	code, out = e.admin("PUT", "/api/v1/settings/retention", `{"download_log_months":121}`)
	expect(t, code, 422, "too many months", out)
	code, out = e.admin("GET", "/api/v1/settings/retention", "")
	if code != 200 || out["download_log_months"] != float64(3) {
		t.Fatalf("after save: %d %v", code, out)
	}
	if code, _, _ := e.do("GET", "/api/v1/settings/retention", "", "", ""); code != 401 {
		t.Fatalf("anonymous: %d", code)
	}
}
