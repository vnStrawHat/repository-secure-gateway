package api_test

import "testing"

func TestFindingsAPI(t *testing.T) {
	e, _ := setup(t)
	code, out := e.admin("GET", "/api/v1/overview", "")
	expect(t, code, 200, "overview", out)
	if len(out["intel"].([]any)) != 10 || len(out["alerts"].([]any)) != 4 { // every package ecosystem waiting for data; distributions are optional
		t.Fatalf("overview: %v", out)
	}
	code, out = e.admin("GET", "/api/v1/risk", "")
	expect(t, code, 200, "risk", out)
	code, out = e.admin("GET", "/api/v1/malware-exposure", "")
	expect(t, code, 200, "exposure", out)
	code, out = e.admin("POST", "/api/v1/alerts/999/ack", "")
	expect(t, code, 404, "ack unknown", out)
	if code, _, _ := e.do("GET", "/api/v1/overview", "", "", ""); code != 401 {
		t.Fatalf("anonymous: %d", code)
	}
}
