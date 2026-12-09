//go:build e2e

package e2e

import (
	"fmt"
	"testing"

	"rsg/internal/e2e/harness"
)

// env is one gateway with, per format, an origin (hosted, the upstream's
// content), a proxy of it behind a fault upstream, a hosted repository and a
// group of hosted + proxy.
type env struct {
	*harness.Gateway
	up map[string]*harness.Upstream // format → fault upstream in front of <fmt>-origin
}

// Intel: one record per ecosystem; the fixture
// packages get a malicious version and two CVEs.
var intel = map[string]map[string]string{
	"Maven": {
		"MAL-E2E-MVN": osv("MAL-E2E-MVN", "Maven", "com.example.e2e:evil", `"versions":["1.0"]`, ""),
		"CVE-E2E-MVN": osv("CVE-E2E-MVN", "Maven", "com.example.e2e:lib", `"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"1.1"}]}]`, critical),
	},
	"npm": {
		"MAL-E2E-NPM": osv("MAL-E2E-NPM", "npm", "e2e-evil", `"versions":["1.0.1"]`, ""),
		"CVE-E2E-NPM": osv("CVE-E2E-NPM", "npm", "e2e-lib", `"ranges":[{"type":"SEMVER","events":[{"introduced":"0"},{"fixed":"1.1.0"}]}]`, critical),
	},
	"PyPI": {
		"MAL-E2E-PY": osv("MAL-E2E-PY", "PyPI", "e2e-evil", `"versions":["1.0.1"]`, ""),
		"CVE-E2E-PY": osv("CVE-E2E-PY", "PyPI", "e2e-lib", `"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"1.1.0"}]}]`, critical),
	},
	"Go": {
		"MAL-E2E-GO": osv("MAL-E2E-GO", "Go", "example.com/e2e/evil", `"versions":["v1.0.1"]`, ""),
		"CVE-E2E-GO": osv("CVE-E2E-GO", "Go", "example.com/e2e/lib", `"ranges":[{"type":"SEMVER","events":[{"introduced":"0"},{"fixed":"1.1.0"}]}]`, critical),
	},
}

const critical = `,"severity":[{"type":"CVSS_V3","score":"CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H"}]`

func osv(id, eco, name, affected, extra string) string {
	return fmt.Sprintf(`{"id":%q,"modified":"2026-01-01T00:00:00Z","summary":"e2e fixture"%s,"affected":[{"package":{"ecosystem":%q,"name":%q},%s}]}`,
		id, extra, eco, name, affected)
}

// newEnv starts a gateway and creates the repositories of the given formats
// (maven, npm, pypi, docker). Go is set up by its own tests (no hosted repos).
func newEnv(t *testing.T, formats ...string) *env {
	t.Helper()
	g := harness.Start(t, harness.Options{})
	e := &env{Gateway: g, up: map[string]*harness.Upstream{}}
	// Every test ends with no temp file and no blob file without its row.
	t.Cleanup(func() {
		if f := g.TmpFiles(); len(f) > 0 {
			t.Errorf("temp files left: %v", f)
		}
		if f := g.OrphanBlobs(); len(f) > 0 {
			t.Errorf("blob files without a blob row: %v", f)
		}
	})
	for eco, recs := range intel {
		g.ImportOSV(t, eco, recs)
	}
	for _, f := range formats {
		g.Repo(t, map[string]any{"name": f + "-origin", "format": f, "type": "hosted", "hosted": hosted(f)})
		// The origin plays a public registry: it serves everything, so the
		// gateway under test has to block on its own.
		if f != "raw" { // raw has no policy (spec 039)
			g.Must(t, 201, "POST", "/api/v1/policy/exceptions", map[string]any{"format": f, "package": "*", "repository": f + "-origin", "reason": "e2e upstream"})
		}
		// The fault proxy fronts the whole gateway, so absolute links the
		// origin writes (PyPI file URLs) also go through it.
		up := harness.NewUpstream(t, g.URL)
		up.Prefix = "/repo/" + f + "-origin"
		if f == "docker" { // a registry is served at the root: /v2/<repository>/<image>/...
			up.Prefix = ""
		}
		e.up[f] = up
		g.Repo(t, map[string]any{"name": f + "-proxy", "format": f, "type": "proxy",
			"proxy": map[string]any{"url": up.URL + up.Prefix + "/", "username": "admin", "password": g.Password}})
		g.Repo(t, map[string]any{"name": f + "-hosted", "format": f, "type": "hosted", "hosted": hosted(f)})
		g.Repo(t, map[string]any{"name": f + "-group", "format": f, "type": "group", "members": []string{f + "-hosted", f + "-proxy"}})
	}
	return e
}

func hosted(format string) map[string]any {
	h := map[string]any{"write_policy": "allow_once"}
	if format == "maven" {
		h["version_policy"] = "mixed"
	}
	return h
}

// downloads counts the download-log rows of a repository.
func (e *env) downloads(t *testing.T, repo string) int {
	t.Helper()
	return e.QueryInt(`SELECT count(*) FROM download_log d JOIN repository r ON r.id = d.repo_id WHERE r.name = $1`, repo)
}
