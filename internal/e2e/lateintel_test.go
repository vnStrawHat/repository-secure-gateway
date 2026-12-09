//go:build e2e

package e2e

import (
	"testing"

	"rsg/internal/e2e/harness"
)

// TestServeWithoutIntel (spec 048): a new proxy serves before any intel is
// loaded, and the next download after an import is checked against it.
func TestServeWithoutIntel(t *testing.T) {
	g := harness.Start(t, harness.Options{})
	g.Must(t, 200, "PUT", "/api/v1/intel/sources/osv", map[string]any{"mode": "import", "schedule": "0 4 * * *", "base_url": "https://storage.googleapis.com/osv-vulnerabilities"})
	g.Repo(t, map[string]any{"name": "maven-origin", "format": "maven", "type": "hosted", "hosted": hosted("maven")})
	g.Must(t, 201, "POST", "/api/v1/policy/exceptions", map[string]any{"format": "maven", "package": "*", "repository": "maven-origin", "reason": "e2e upstream"})
	up := harness.NewUpstream(t, g.URL)
	up.Prefix = "/repo/maven-origin"
	g.Repo(t, map[string]any{"name": "maven-proxy", "format": "maven", "type": "proxy",
		"proxy": map[string]any{"url": up.URL + up.Prefix + "/", "username": "admin", "password": g.Password}})
	jar := "/com/example/e2e/late/1.0/late-1.0.jar"
	if c := g.Put(t, "/repo/maven-origin"+jar, []byte("late")); c != 201 {
		t.Fatalf("upload: %d", c)
	}
	if c, b := g.Get(t, "/repo/maven-proxy"+jar); c != 200 {
		t.Fatalf("download before any intel: %d %s", c, b)
	}
	g.ImportOSV(t, "Maven", map[string]string{"MAL-E2E-LATE": osv("MAL-E2E-LATE", "Maven", "com.example.e2e:late", `"versions":["1.0"]`, "")})
	if c, b := g.Get(t, "/repo/maven-proxy"+jar); c != 403 {
		t.Fatalf("download after the import: %d %s", c, b)
	}
}
