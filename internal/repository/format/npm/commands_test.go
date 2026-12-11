package npm_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"rsg/internal/repository/format/formattest"
	"rsg/internal/repository/format/npm"
	"rsg/internal/supplychain/intel"
)

// packumentOf GETs a packument the way the client does before a write.
func packumentOf(t *testing.T, e *formattest.Env, repoPkg string) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal([]byte(e.Want("GET", repoPkg+"?write=true", "", 200)), &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func put(t *testing.T, e *formattest.Env, path string, doc any, code int, hdr ...string) string {
	t.Helper()
	b, _ := json.Marshal(doc)
	got, body, _ := e.Do("PUT", path, string(b), hdr...)
	if got != code {
		t.Fatalf("PUT %s: %d, want %d (%s)", path, got, code, body)
	}
	return body
}

// TestUnpublishDeprecateDistTag follows the requests the npm client sends
// (spec 035).
func TestUnpublishDeprecateDistTag(t *testing.T) {
	e := setup(t)
	base := "/repo/npm-hosted/@acme%2fui"
	for _, v := range []string{"1.0.0", "1.1.0", "2.0.0", "2.1.0"} { // 2.0.0 is blocked by the test policy
		e.Want("PUT", base, publishBody("@acme/ui", v, "ui "+v), 201)
	}
	doc := packumentOf(t, e, base)
	rev, _ := doc["_rev"].(string)
	if !strings.HasPrefix(rev, "1-") || doc["versions"].(map[string]any)["2.0.0"] != nil {
		t.Fatalf("packument: rev %q, versions %v", rev, doc["versions"])
	}

	// deprecate: PUT of the whole packument with a message on 1.0.0.
	doc["versions"].(map[string]any)["1.0.0"].(map[string]any)["deprecated"] = "use 1.1"
	readOnly := formattest.Basic("viewer", "Viewer-pass-1")
	e.ScopedUser("viewer", "Viewer-pass-1", "npm-*", "npm", []string{"read", "browse"}, nil)
	put(t, e, base, doc, 403, "Authorization", readOnly)
	put(t, e, base, doc, 200)
	if v := packumentOf(t, e, base)["versions"].(map[string]any)["1.0.0"].(map[string]any); v["deprecated"] != "use 1.1" {
		t.Fatalf("deprecated: %v", v)
	}

	// dist-tag add, ls, rm.
	e.Want("PUT", "/repo/npm-hosted/-/package/@acme%2fui/dist-tags/beta", `"1.1.0"`, 200)
	e.Want("PUT", "/repo/npm-hosted/-/package/@acme%2fui/dist-tags/beta", `"9.9.9"`, 400)
	if got := strings.TrimSpace(e.Want("GET", "/repo/npm-public/-/package/@acme%2fui/dist-tags", "", 200)); got != `{"beta":"1.1.0","latest":"2.1.0"}` {
		t.Fatalf("dist-tags: %s", got)
	}
	e.Want("DELETE", "/repo/npm-hosted/-/package/@acme%2fui/dist-tags/latest", "", 400)
	e.Want("DELETE", "/repo/npm-hosted/-/package/@acme%2fui/dist-tags/beta", "", 200)

	// unpublish one version: PUT without it, then DELETE of its tarball by
	// the URL path (the repository prefix included).
	doc = packumentOf(t, e, base)
	delete(doc["versions"].(map[string]any), "2.1.0")
	doc["dist-tags"] = map[string]string{"latest": "1.1.0"}
	put(t, e, base+"/-rev/"+doc["_rev"].(string), doc, 403, "Authorization", readOnly)
	put(t, e, base+"/-rev/"+doc["_rev"].(string), doc, 200)
	e.Want("DELETE", "/repo/npm-hosted/repo/npm-hosted/@acme/ui/-/ui-2.1.0.tgz/-rev/1-x", "", 200)
	e.Want("GET", "/repo/npm-hosted/@acme/ui/-/ui-2.1.0.tgz", "", 404)
	if n := e.Count(`SELECT count(*) FROM component WHERE name = 'ui'`); n != 3 { // 1.0.0, 1.1.0 and the blocked 2.0.0
		t.Fatalf("components: %d", n)
	}
	// Adding a version through an update is refused.
	doc = packumentOf(t, e, base)
	doc["versions"].(map[string]any)["3.0.0"] = map[string]any{"name": "@acme/ui", "version": "3.0.0"}
	put(t, e, base, doc, 400)

	// unpublish --force: everything the client sees goes; the blocked
	// version stays as evidence.
	e.Want("DELETE", base+"/-rev/1-x", "", 200)
	if n := e.Count(`SELECT count(*) FROM component WHERE name = 'ui'`); n != 1 {
		t.Fatalf("components after unpublish --force: %d", n)
	}
	if e.Want("GET", base, "", 200); e.Count(`SELECT count(*) FROM audit_log WHERE action = 'content.delete'`) != 2 {
		t.Fatal("unpublish not audited")
	}

}

// TestRegistryEndpoints: ping, search, login and logout, audit.
func TestRegistryEndpoints(t *testing.T) {
	e := setup(t)
	e.Want("PUT", "/repo/npm-hosted/is-local", publishBody("is-local", "1.0.0", "x"), 201)
	e.Want("PUT", "/repo/npm-hosted/is-local", publishBody("is-local", "1.2.0", "y"), 201)
	e.Want("GET", "/repo/npm-public/is-thing/-/is-thing-1.0.0.tgz", "", 200) // cached through the proxy

	if got := strings.TrimSpace(e.Want("GET", "/repo/npm-public/-/ping?write=true", "", 200)); got != "{}" {
		t.Fatalf("ping: %s", got)
	}
	var res struct {
		Objects []struct {
			Package struct{ Name, Version string }
		}
		Total int
	}
	json.Unmarshal([]byte(e.Want("GET", "/repo/npm-public/-/v1/search?text=is-&size=20&from=0", "", 200)), &res)
	if res.Total != 2 || res.Objects[0].Package.Name != "is-local" || res.Objects[0].Package.Version != "1.2.0" || res.Objects[1].Package.Name != "is-thing" {
		t.Fatalf("search: %+v", res)
	}
	json.Unmarshal([]byte(e.Want("GET", "/repo/npm-public/-/v1/search?text=%25", "", 200)), &res)
	if res.Total != 0 {
		t.Fatalf("a LIKE wildcard matched: %+v", res)
	}

	// login needs no credentials; the token works, then logout revokes it.
	body := `{"_id":"org.couchdb.user:admin","name":"admin","password":"` + formattest.AdminPassword + `","type":"user"}`
	code, out, _ := e.Do("PUT", "/repo/npm-hosted/-/user/org.couchdb.user:admin", body, "Authorization", "")
	var tok struct{ Token string }
	if json.Unmarshal([]byte(out), &tok); code != 201 || tok.Token == "" {
		t.Fatalf("login: %d %s", code, out)
	}
	if code, _, _ := e.Do("PUT", "/repo/npm-hosted/-/user/org.couchdb.user:admin", strings.Replace(body, formattest.AdminPassword, "wrong", 1), "Authorization", ""); code != 401 {
		t.Fatalf("login with a wrong password: %d", code)
	}
	bearer := "Bearer " + tok.Token
	if code, out, _ := e.Do("GET", "/repo/npm-hosted/-/whoami", "", "Authorization", bearer); code != 200 || !strings.Contains(out, "admin") {
		t.Fatalf("whoami with the new token: %d %s", code, out)
	}
	if code, _, _ := e.Do("DELETE", "/repo/npm-hosted/-/user/token/"+tok.Token, "", "Authorization", bearer); code != 200 {
		t.Fatalf("logout: %d", code)
	}
	if code, _, _ := e.Do("GET", "/repo/npm-hosted/-/whoami", "", "Authorization", bearer); code != 401 {
		t.Fatalf("whoami after logout: %d", code)
	}

	// audit, from the gateway's intel; the body may be gzipped.
	e.Svc.Advisories = func(_ context.Context, eco, key string) ([]intel.PackageAdvisory, error) {
		if eco != "npm" || key != "is-thing" {
			return nil, nil
		}
		return []intel.PackageAdvisory{{
			Match:    intel.Match{ID: "GHSA-test", Kind: "vulnerability", Severity: "HIGH", Summary: "bad thing"},
			Affected: intel.Affected{Ranges: []intel.Range{{Type: "SEMVER", Events: []intel.Event{{Introduced: "0"}, {Fixed: "1.5.0"}}}}},
		}}, nil
	}
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	zw.Write([]byte(`{"is-thing":["1.0.0"],"is-local":["1.0.0"]}`))
	zw.Close()
	code, out, _ = e.Do("POST", "/repo/npm-public/-/npm/v1/security/advisories/bulk", gz.String(), "Content-Encoding", "gzip")
	var adv map[string][]map[string]any
	if json.Unmarshal([]byte(out), &adv); code != 200 || len(adv) != 1 || adv["is-thing"][0]["vulnerable_versions"] != ">=0.0.0 <1.5.0" ||
		adv["is-thing"][0]["severity"] != "high" {
		t.Fatalf("audit: %d %s", code, out)
	}
	if out := strings.TrimSpace(e.Want("POST", "/repo/npm-public/-/npm/v1/security/advisories/bulk", `{"is-thing":["2.0.0"]}`, 200)); out != "{}" {
		t.Fatalf("audit of a fixed version: %s", out)
	}
}

func TestVulnerableRange(t *testing.T) {
	for want, a := range map[string]intel.Affected{
		">=1.0.0 <1.2.0 || >=2.0.0 <=2.3.1": {Ranges: []intel.Range{{Events: []intel.Event{{Introduced: "1.0.0"}, {Fixed: "1.2.0"}, {Introduced: "2.0.0"}, {LastAffected: "2.3.1"}}}}},
		">=0.0.0":                           {Ranges: []intel.Range{{Events: []intel.Event{{Introduced: "0"}}}}},
		"1.0.1 || 1.0.2":                    {Versions: []string{"1.0.1", "1.0.2"}},
		"*":                                 {},
	} {
		if got := npm.VulnerableRange(a); got != want {
			t.Errorf("%+v: %q, want %q", a, got, want)
		}
	}
}

// TestUnavailableReason: a proxy whose upstream fails says why (spec 035).
func TestUnavailableReason(t *testing.T) {
	e := setup(t)
	code, out, _ := e.Do("GET", "/repo/npm-public/flaky", "")
	if code != 502 || !strings.Contains(out, "npm-proxy: upstream answered 503 Service Unavailable") || strings.Contains(out, "127.0.0.1") {
		t.Fatalf("502: %d %s", code, out)
	}
}
