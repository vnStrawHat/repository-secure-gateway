package npm_test

import (
	"crypto/sha1"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"rsg/internal/repository/format/formattest"
	"rsg/internal/repository/format/npm"
	"rsg/internal/repository/repo"
)

// upstreamDoc is a registry packument with 1.0.0 and 2.0.0 (2.0.0 is blocked).
func upstreamDoc(name, base string) string {
	v := func(ver string) map[string]any {
		return map[string]any{"name": name, "version": ver, "dist": map[string]any{
			"tarball": base + "/" + name + "/-/" + name + "-" + ver + ".tgz", "shasum": "x"}}
	}
	b, _ := json.Marshal(map[string]any{
		"name": name, "description": "kept as is",
		"dist-tags": map[string]string{"latest": "2.0.0"},
		"versions":  map[string]any{"1.0.0": v("1.0.0"), "2.0.0": v("2.0.0")},
		"time":      map[string]string{"1.0.0": "2026-01-01T00:00:00.000Z", "2.0.0": "2026-02-01T00:00:00.000Z"},
	})
	return string(b)
}

func setup(t *testing.T) *formattest.Env {
	up := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host
		switch r.URL.EscapedPath() {
		case "/is-thing":
			io.WriteString(w, upstreamDoc("is-thing", base))
		case "/@up%2fscoped":
			io.WriteString(w, upstreamDoc("@up/scoped", base))
		case "/flaky":
			w.WriteHeader(503)
		case "/is-thing/-/is-thing-1.0.0.tgz", "/is-thing/-/is-thing-2.0.0.tgz":
			io.WriteString(w, "tgz "+r.URL.Path)
		default:
			http.NotFound(w, r)
		}
	})
	return formattest.New(t, npm.New(), "2.0.0", up,
		&repo.Repository{Name: "npm-hosted", Format: "npm", Type: "hosted"},
		&repo.Repository{Name: "npm-open", Format: "npm", Type: "hosted", Hosted: &repo.Hosted{WritePolicy: "allow"}},
		&repo.Repository{Name: "npm-proxy", Format: "npm", Type: "proxy", Proxy: &repo.Proxy{URL: formattest.Upstream}},
		&repo.Repository{Name: "npm-public", Format: "npm", Type: "group", Members: []string{"npm-hosted", "npm-proxy"}},
	)
}

// publishBody is what `npm publish` sends for one version.
func publishBody(name, version, tgz string) string {
	file := name[strings.LastIndex(name, "/")+1:] + "-" + version + ".tgz"
	sha := sha1.Sum([]byte(tgz))
	sri := sha512.Sum512([]byte(tgz))
	b, _ := json.Marshal(map[string]any{
		"_id": name, "name": name,
		"dist-tags": map[string]string{"latest": version},
		"versions": map[string]any{version: map[string]any{
			"name": name, "version": version,
			"dist": map[string]any{"shasum": hex.EncodeToString(sha[:]),
				"integrity": "sha512-" + base64.StdEncoding.EncodeToString(sri[:]),
				"tarball":   "http://elsewhere/" + name + "/-/" + file},
		}},
		"_attachments": map[string]any{file: map[string]any{
			"content_type": "application/octet-stream", "length": len(tgz),
			"data": base64.StdEncoding.EncodeToString([]byte(tgz))}},
	})
	return string(b)
}

type doc struct {
	DistTags map[string]string `json:"dist-tags"`
	Versions map[string]struct {
		Dist struct{ Tarball string } `json:"dist"`
	} `json:"versions"`
	Description string `json:"description"`
}

func parse(t *testing.T, s string) doc {
	t.Helper()
	var d doc
	if err := json.Unmarshal([]byte(s), &d); err != nil {
		t.Fatalf("%v: %s", err, s)
	}
	return d
}

func TestPublish(t *testing.T) {
	e := setup(t)
	e.Want("PUT", "/repo/npm-hosted/@demo%2flib-a", publishBody("@demo/lib-a", "1.0.0", "tgz one"), 201)
	e.Want("PUT", "/repo/npm-hosted/@demo%2flib-a", publishBody("@demo/lib-a", "1.1.0", "tgz two"), 201)
	e.Want("PUT", "/repo/npm-hosted/@demo%2flib-a", publishBody("@demo/lib-a", "1.0.0", "again"), 403) // allow_once
	e.Want("PUT", "/repo/npm-open/@demo%2flib-a", publishBody("@demo/lib-a", "1.0.0", "a"), 201)
	e.Want("PUT", "/repo/npm-open/@demo%2flib-a", publishBody("@demo/lib-a", "1.0.0", "b"), 201) // allow replaces
	e.Want("PUT", "/repo/npm-proxy/@demo%2flib-a", publishBody("@demo/lib-a", "1.0.0", "a"), 405)
	e.Want("PUT", "/repo/npm-hosted/@demo%2flib-a", publishBody("@demo/other", "1.0.0", "a"), 400)
	bad := strings.Replace(publishBody("@demo/lib-a", "3.0.0", "x"), `"shasum":"`, `"shasum":"00`, 1)
	e.Want("PUT", "/repo/npm-hosted/@demo%2flib-a", bad, 400)
	if code, _, _ := e.Do("PUT", "/repo/npm-hosted/@demo%2flib-a", publishBody("@demo/lib-a", "4.0.0", "x"), "Authorization", ""); code != 401 {
		t.Fatalf("anonymous publish: %d", code)
	}

	d := parse(t, e.Want("GET", "/repo/npm-hosted/@demo%2flib-a", "", 200))
	if len(d.Versions) != 2 || d.DistTags["latest"] != "1.1.0" {
		t.Fatalf("packument: %+v", d)
	}
	tb := d.Versions["1.0.0"].Dist.Tarball
	if tb != e.URL+"/repo/npm-hosted/@demo/lib-a/-/lib-a-1.0.0.tgz" {
		t.Fatalf("tarball url: %s", tb)
	}
	if got := e.Want("GET", strings.TrimPrefix(tb, e.URL), "", 200); got != "tgz one" {
		t.Fatalf("tarball: %q", got)
	}
	if n := e.Count(`SELECT count(*) FROM audit_log WHERE action = 'content.upload'`); n != 4 {
		t.Fatalf("upload audit rows: %d", n)
	}
	if got := e.Want("GET", "/repo/npm-hosted/-/whoami", "", 200); !strings.Contains(got, `"admin"`) {
		t.Fatalf("whoami: %s", got)
	}
	if code, _, _ := e.Do("GET", "/repo/npm-hosted/-/whoami", "", "Authorization", ""); code != 401 {
		t.Fatalf("anonymous whoami: %d", code)
	}
}

func TestProxyAndGroup(t *testing.T) {
	e := setup(t)
	e.Want("PUT", "/repo/npm-hosted/is-thing", publishBody("is-thing", "0.9.0", "hosted tgz"), 201)

	// Proxy: filtered (2.0.0 blocked → latest repaired), unknown fields kept,
	// tarballs point at the gateway.
	d := parse(t, e.Want("GET", "/repo/npm-proxy/is-thing", "", 200))
	if _, ok := d.Versions["2.0.0"]; ok || d.DistTags["latest"] != "1.0.0" || d.Description != "kept as is" {
		t.Fatalf("proxy packument: %+v", d)
	}
	if tb := d.Versions["1.0.0"].Dist.Tarball; tb != e.URL+"/repo/npm-proxy/is-thing/-/is-thing-1.0.0.tgz" {
		t.Fatalf("proxy tarball url: %s", tb)
	}
	e.Want("GET", "/repo/npm-proxy/is-thing/-/is-thing-1.0.0.tgz", "", 200)
	before := e.Hits.Load()
	e.Want("GET", "/repo/npm-proxy/is-thing/-/is-thing-1.0.0.tgz", "", 200)
	if e.Hits.Load() != before {
		t.Fatal("second tarball download went upstream")
	}
	e.Want("GET", "/repo/npm-proxy/is-thing/-/is-thing-2.0.0.tgz", "", 403)
	// Scoped names reach the upstream as @scope%2fname.
	if d := parse(t, e.Want("GET", "/repo/npm-proxy/@up%2fscoped", "", 200)); len(d.Versions) != 1 {
		t.Fatalf("scoped proxy packument: %+v", d)
	}

	// Group: merged versions from both members, tarball URLs on the group.
	g := parse(t, e.Want("GET", "/repo/npm-public/is-thing", "", 200))
	if len(g.Versions) != 2 || g.DistTags["latest"] == "2.0.0" {
		t.Fatalf("group packument: %+v", g)
	}
	for v, m := range g.Versions {
		if !strings.HasPrefix(m.Dist.Tarball, e.URL+"/repo/npm-public/is-thing/-/") {
			t.Fatalf("group tarball url of %s: %s", v, m.Dist.Tarball)
		}
		e.Want("GET", strings.TrimPrefix(m.Dist.Tarball, e.URL), "", 200)
	}
	e.Want("GET", "/repo/npm-public/no-such-package", "", 404)
	e.Want("GET", "/repo/npm-public/-/npm/v1/security/advisories/bulk", "", 405) // POST only (spec 035)
	e.Eventually(`SELECT count(*) FROM download_log`, 4)
}

func TestBlockedPayloadAudited(t *testing.T) {
	e := setup(t)
	if code, body, _ := e.Do("GET", "/repo/npm-public/is-thing/-/is-thing-2.0.0.tgz", ""); code != 403 || !strings.Contains(body, "blocked") {
		t.Fatalf("blocked tarball: %d %s", code, body)
	}
	if n := e.Count(`SELECT count(*) FROM audit_log WHERE action = 'policy.block' AND details->>'repository' = 'npm-proxy' AND details->>'requested' = 'npm-public'`); n != 1 {
		t.Fatalf("policy.block audit rows: %d", n)
	}
}
