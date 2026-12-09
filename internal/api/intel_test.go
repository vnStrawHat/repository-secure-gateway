package api_test

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"testing"
)

func TestIntelAPI(t *testing.T) {
	e, _ := setup(t)
	code, out := e.admin("GET", "/api/v1/intel/sources", "")
	expect(t, code, 200, "list", out)
	src := out["list"].([]any)[0].(map[string]any)
	if src["name"] != "osv" || src["mode"] != "online" || src["schedule"] != "0 4 * * *" || len(src["ecosystems"].([]any)) != 10 {
		t.Fatalf("source: %v", src)
	}
	code, out = e.admin("PUT", "/api/v1/intel/sources/osv", `{"mode":"sometimes","schedule":"x","base_url":"ftp://x"}`)
	expect(t, code, 422, "bad update", out)
	if f, _ := out["error"].(map[string]any)["fields"].(map[string]any); len(f) != 3 {
		t.Fatalf("fields: %v", f)
	}
	code, out = e.admin("PUT", "/api/v1/intel/sources/osv", `{"mode":"import","schedule":"0 5 * * *","base_url":"https://mirror.example/osv"}`)
	expect(t, code, 200, "update", out)
	if out["mode"] != "import" || out["schedule"] != "0 5 * * *" {
		t.Fatalf("updated: %v", out)
	}
	code, out = e.admin("PUT", "/api/v1/intel/sources/nope", `{"mode":"import","schedule":"0 5 * * *","base_url":"https://x"}`)
	expect(t, code, 404, "update missing", out)
	code, out = e.admin("POST", "/api/v1/intel/sources/osv/sync", `{"ecosystem":"npm"}`)
	expect(t, code, 202, "sync", out)
	code, out = e.admin("POST", "/api/v1/intel/sources/osv/sync", `{"ecosystem":"Cargo"}`)
	expect(t, code, 422, "sync unknown ecosystem", out)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("MAL-2024-1.json")
	io.WriteString(w, `{"id":"MAL-2024-1","modified":"2024-02-01T00:00:00Z","summary":"malicious code",
		"affected":[{"package":{"ecosystem":"npm","name":"@evil/pkg"},"versions":["1.0.0"]}]}`)
	zw.Close()
	req, _ := http.NewRequest("POST", e.url+"/api/v1/intel/sources/osv/import?ecosystem=npm", &buf)
	req.SetBasicAuth("admin", e.pw)
	req.Header.Set("Content-Type", "application/zip")
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("import: %v %v", res.Status, err)
	}
	res.Body.Close()
	code, out = e.admin("POST", "/api/v1/intel/sources/osv/import?ecosystem=npm", "not a zip")
	expect(t, code, 422, "bad import", out)

	code, out = e.admin("GET", "/api/v1/intel/lookup?format=npm&namespace=@evil&name=pkg&version=1.0.0", "")
	expect(t, code, 200, "lookup", out)
	if adv := out["advisories"].([]any); len(adv) != 1 || adv[0].(map[string]any)["kind"] != "malicious" {
		t.Fatalf("lookup: %v", out)
	}
	code, out = e.admin("GET", "/api/v1/intel/lookup?format=docker&name=x&version=1", "")
	expect(t, code, 422, "lookup without ecosystem", out)

	// Switches (spec 047): off, data deleted only while off, back on.
	code, out = e.admin("DELETE", "/api/v1/intel/ecosystems/npm/data", "")
	expect(t, code, 409, "purge while on", out)
	code, out = e.admin("PUT", "/api/v1/intel/ecosystems/npm", `{}`)
	expect(t, code, 422, "switch without enabled", out)
	code, out = e.admin("PUT", "/api/v1/intel/ecosystems/Cargo", `{"enabled":false}`)
	expect(t, code, 422, "switch unknown", out)
	code, out = e.admin("PUT", "/api/v1/intel/ecosystems/npm", `{"enabled":false}`)
	expect(t, code, 200, "switch off", out)
	code, out = e.admin("GET", "/api/v1/intel/lookup?format=npm&namespace=@evil&name=pkg&version=1.0.0", "")
	if adv := out["advisories"].([]any); code != 200 || len(adv) != 1 { // rules keep the loaded data
		t.Fatalf("lookup while off: %d %v", code, out)
	}
	code, out = e.admin("POST", "/api/v1/intel/sources/osv/sync", `{"ecosystem":"npm"}`)
	expect(t, code, 409, "sync while off", out)
	code, out = e.admin("GET", "/api/v1/intel/sources", "")
	for _, eco := range out["list"].([]any)[0].(map[string]any)["ecosystems"].([]any) {
		if m := eco.(map[string]any); m["ecosystem"] == "npm" && (m["status"] != "disabled" || m["enabled"] != false) {
			t.Fatalf("npm while off: %v", m)
		}
	}
	code, out = e.admin("DELETE", "/api/v1/intel/ecosystems/npm/data", "")
	expect(t, code, 204, "purge", out)
	code, out = e.admin("GET", "/api/v1/intel/lookup?format=npm&namespace=@evil&name=pkg&version=1.0.0", "")
	if adv := out["advisories"].([]any); code != 200 || len(adv) != 0 {
		t.Fatalf("lookup after purge: %d %v", code, out)
	}
	code, out = e.admin("PUT", "/api/v1/intel/ecosystems/npm", `{"enabled":true}`)
	expect(t, code, 200, "switch on", out)
	if code, _, _ := e.do("GET", "/api/v1/intel/sources", "", "", ""); code != 401 {
		t.Fatalf("anonymous: %d", code)
	}
}
