package maven_test

import (
	"crypto/sha1"
	"encoding/hex"
	"io"
	"net/http"
	"strings"
	"testing"

	"rsg/internal/repository/format/formattest"
	"rsg/internal/repository/format/maven"
	"rsg/internal/repository/repo"
)

const upstreamMeta = `<?xml version="1.0" encoding="UTF-8"?>
<metadata><groupId>org.example</groupId><artifactId>lib</artifactId><versioning><latest>2.0</latest><release>2.0</release>
<versions><version>1.0</version><version>2.0</version></versions><lastUpdated>20261201000000</lastUpdated></versioning></metadata>`

func setup(t *testing.T) *formattest.Env {
	up := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/org/example/lib/maven-metadata.xml":
			io.WriteString(w, upstreamMeta)
		case "/org/example/lib/1.0/lib-1.0.jar", "/org/example/lib/2.0/lib-2.0.jar":
			io.WriteString(w, "jar from upstream "+r.URL.Path)
		default:
			http.NotFound(w, r)
		}
	})
	return formattest.New(t, maven.New(), "2.0", up,
		&repo.Repository{Name: "maven-hosted", Format: "maven", Type: "hosted", Hosted: &repo.Hosted{VersionPolicy: "mixed"}},
		&repo.Repository{Name: "maven-releases", Format: "maven", Type: "hosted"},
		&repo.Repository{Name: "maven-frozen", Format: "maven", Type: "hosted", Hosted: &repo.Hosted{WritePolicy: "deny"}},
		&repo.Repository{Name: "maven-proxy", Format: "maven", Type: "proxy", Proxy: &repo.Proxy{URL: formattest.Upstream}},
		&repo.Repository{Name: "maven-public", Format: "maven", Type: "group", Members: []string{"maven-hosted", "maven-proxy"}},
	)
}

const jar = "/org/example/lib/0.9/lib-0.9.jar"

func TestDeployPolicies(t *testing.T) {
	e := setup(t)
	e.Want("PUT", "/repo/maven-hosted"+jar, "jar 0.9", 201)
	e.Want("PUT", "/repo/maven-hosted"+jar, "jar 0.9 again", 409) // allow_once
	snap := "/org/example/lib/1.1-SNAPSHOT/lib-1.1-20261202.101500-1.jar"
	e.Want("PUT", "/repo/maven-hosted"+snap, "s1", 201)
	e.Want("PUT", "/repo/maven-hosted"+snap, "s2", 409)                                         // the same snapshot path too (spec 034)
	e.Want("PUT", "/repo/maven-hosted"+strings.Replace(snap, "-1.jar", "-2.jar", 1), "s2", 201) // the next unique snapshot
	meta := "/org/example/lib/maven-metadata.xml"
	hostedMeta := strings.ReplaceAll(strings.ReplaceAll(upstreamMeta, "<version>1.0</version><version>2.0</version>", "<version>0.9</version>"), "2.0", "0.9")
	e.Want("PUT", "/repo/maven-hosted"+meta, hostedMeta, 201)
	e.Want("PUT", "/repo/maven-hosted"+meta, hostedMeta, 201) // metadata always writable
	e.Want("PUT", "/repo/maven-releases"+snap, "s", 400)      // release-only repo
	e.Want("PUT", "/repo/maven-frozen"+jar, "x", 403)         // deny
	e.Want("PUT", "/repo/maven-public"+jar, "x", 405)         // groups are read-only
	e.Want("PUT", "/repo/maven-hosted/not-a-maven-path", "x", 404)

	if got := e.Want("GET", "/repo/maven-hosted"+jar, "", 200); got != "jar 0.9" {
		t.Fatalf("content: %q", got)
	}
	if code, body, _ := e.Do("GET", "/repo/maven-hosted"+jar, "", "Range", "bytes=4-6"); code != 206 || body != "0.9" {
		t.Fatalf("range: %d %q", code, body)
	}
	if code, body, _ := e.Do("HEAD", "/repo/maven-hosted"+jar, ""); code != 200 || body != "" {
		t.Fatalf("head: %d %q", code, body)
	}
	if n := e.Count(`SELECT count(*) FROM audit_log WHERE action = 'content.upload'`); n != 3 { // jar + 2 snapshot uploads; metadata is not audited
		t.Fatalf("upload audit rows: %d", n)
	}
	// Anonymous deploy is challenged.
	if code, _, h := e.Do("PUT", "/repo/maven-hosted/org/example/lib/0.8/lib-0.8.jar", "x", "Authorization", ""); code != 401 || h.Get("WWW-Authenticate") == "" {
		t.Fatalf("anonymous deploy: %d", code)
	}
}

func TestProxyAndGroup(t *testing.T) {
	e := setup(t)
	e.Want("PUT", "/repo/maven-hosted"+jar, "jar 0.9", 201)
	hostedMeta := strings.NewReplacer("<version>1.0</version><version>2.0</version>", "<version>0.9</version>", "<latest>2.0</latest>", "<latest>0.9</latest>", "<release>2.0</release>", "<release>0.9</release>").Replace(upstreamMeta)
	e.Want("PUT", "/repo/maven-hosted/org/example/lib/maven-metadata.xml", hostedMeta, 201)

	// Proxy: fetched once, then cached.
	j := "/org/example/lib/1.0/lib-1.0.jar"
	e.Want("GET", "/repo/maven-proxy"+j, "", 200)
	before := e.Hits.Load()
	e.Want("GET", "/repo/maven-proxy"+j, "", 200)
	if e.Hits.Load() != before {
		t.Fatal("second proxy download went upstream")
	}
	// Policy: payload of a blocked version → 403; its metadata entry is filtered.
	e.Want("GET", "/repo/maven-proxy/org/example/lib/2.0/lib-2.0.jar", "", 403)
	pm := e.Want("GET", "/repo/maven-proxy/org/example/lib/maven-metadata.xml", "", 200)
	if strings.Contains(pm, "<version>2.0</version>") || !strings.Contains(pm, "<latest>1.0</latest>") {
		t.Fatalf("proxy metadata not filtered: %s", pm)
	}

	// Group: artifacts from either member, merged + filtered metadata.
	if got := e.Want("GET", "/repo/maven-public"+jar, "", 200); got != "jar 0.9" {
		t.Fatalf("group hosted artifact: %q", got)
	}
	e.Want("GET", "/repo/maven-public"+j, "", 200)
	e.Want("GET", "/repo/maven-public/org/example/none/1/none-1.jar", "", 404)
	gm := e.Want("GET", "/repo/maven-public/org/example/lib/maven-metadata.xml", "", 200)
	for _, v := range []string{"0.9", "1.0"} {
		if !strings.Contains(gm, "<version>"+v+"</version>") {
			t.Fatalf("merged metadata misses %s: %s", v, gm)
		}
	}
	if strings.Contains(gm, "<version>2.0</version>") || !strings.Contains(gm, "<latest>1.0</latest>") {
		t.Fatalf("merged metadata not filtered: %s", gm)
	}
	sum := sha1.Sum([]byte(gm))
	if got := e.Want("GET", "/repo/maven-public/org/example/lib/maven-metadata.xml.sha1", "", 200); got != hex.EncodeToString(sum[:]) {
		t.Fatalf("metadata checksum %q does not match the served document", got)
	}

	// Downloads are logged (asynchronously) for artifacts only.
	e.Eventually(`SELECT count(*) FROM download_log`, 4)
}
