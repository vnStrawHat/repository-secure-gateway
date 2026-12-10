package goproxy_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"rsg/internal/repository/format/formattest"
	"rsg/internal/repository/format/goproxy"
	"rsg/internal/repository/repo"
)

// upstream serves example.com/!lib (example.com/Lib) at v1.0.0, v1.1.0-rc.1
// and v2.0.0 (blocked by the test policy), example.com/pseudo with only a
// pseudo-version, and a checksum database.
func upstream() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.EscapedPath()
		known := false
		for _, v := range []string{"v1.0.0", "v1.1.0-rc.1", "v2.0.0"} {
			known = known || strings.HasPrefix(p, "/example.com/!lib/@v/"+v+".")
		}
		switch {
		case p == "/example.com/!lib/@v/list":
			io.WriteString(w, "v1.0.0\nv2.0.0\nv1.1.0-rc.1\n")
		case known && strings.HasSuffix(p, ".info"):
			v := strings.TrimSuffix(strings.TrimPrefix(p, "/example.com/!lib/@v/"), ".info")
			io.WriteString(w, `{"Version":"`+v+`","Time":"2026-01-01T00:00:00Z"}`)
		case known && strings.HasSuffix(p, ".mod"):
			io.WriteString(w, "module example.com/Lib\n")
		case known && strings.HasSuffix(p, ".zip"):
			io.WriteString(w, "zip "+p)
		case p == "/example.com/!lib/@latest":
			io.WriteString(w, `{"Version":"v2.0.0"}`)
		case p == "/example.com/pseudo/@v/list":
		case p == "/example.com/pseudo/@latest":
			io.WriteString(w, `{"Version":"v0.0.0-20260101000000-abcdefabcdef"}`)
		case p == "/sumdb/sum.example.test/supported", p == "/sumdb/sum.golang.org/supported":
		case strings.HasPrefix(p, "/sumdb/sum.example.test/lookup/"):
			io.WriteString(w, "123\nexample.com/Lib v1.0.0 h1:x=\n")
		default:
			http.NotFound(w, r)
		}
	})
}

func setup(t *testing.T) *formattest.Env {
	return formattest.New(t, goproxy.New(), "v2.0.0", upstream(),
		&repo.Repository{Name: "go-proxy", Format: "go", Type: "proxy", Proxy: &repo.Proxy{URL: formattest.Upstream}},
		&repo.Repository{Name: "go-public", Format: "go", Type: "group", Members: []string{"go-proxy"}},
	)
}

func TestProxy(t *testing.T) {
	e := setup(t)
	for _, r := range []string{"go-proxy", "go-public"} {
		base := "/repo/" + r + "/example.com/!lib"
		if got := e.Want("GET", base+"/@v/list", "", 200); got != "v1.0.0\nv1.1.0-rc.1\n" {
			t.Fatalf("%s list: %q", r, got)
		}
		if got := e.Want("GET", base+"/@latest", "", 200); !strings.Contains(got, `"v1.0.0"`) {
			t.Fatalf("%s latest: %s", r, got)
		}
		e.Want("GET", base+"/@v/v1.0.0.mod", "", 200)
		if got := e.Want("GET", base+"/@v/v1.0.0.zip", "", 200); got != "zip /example.com/!lib/@v/v1.0.0.zip" {
			t.Fatalf("%s zip: %q", r, got)
		}
		e.Want("GET", base+"/@v/v2.0.0.zip", "", 403)
		e.Want("GET", base+"/@v/v2.0.0.mod", "", 200) // graph resolution still works
		e.Want("GET", base+"/@v/v9.0.0.zip", "", 404)
		if got := e.Want("GET", "/repo/"+r+"/example.com/pseudo/@latest", "", 200); !strings.Contains(got, "v0.0.0-2026") {
			t.Fatalf("%s pseudo latest: %s", r, got)
		}
		e.Want("GET", "/repo/"+r+"/sumdb/sum.example.test/supported", "", 200)
		e.Want("GET", "/repo/"+r+"/sumdb/sum.golang.org/supported", "", 200) // forwarded by the gateway itself
		if got := e.Want("GET", "/repo/"+r+"/sumdb/sum.example.test/lookup/example.com/!lib@v1.0.0", "", 200); !strings.Contains(got, "h1:x=") {
			t.Fatalf("%s sumdb lookup: %q", r, got)
		}
	}
	before := e.Hits.Load()
	e.Want("GET", "/repo/go-public/example.com/!lib/@v/v1.0.0.zip", "", 200)
	if e.Hits.Load() != before {
		t.Fatal("cached zip went upstream")
	}
	e.Want("PUT", "/repo/go-proxy/example.com/!lib/@v/v3.0.0.zip", "x", 405)
	e.Want("GET", "/repo/go-proxy/not-a-module", "", 404)
	// Only the zips are component downloads: one per repo, and the cached one.
	// The rows are written after the response: wait for all three.
	e.Eventually(`SELECT count(*) FROM download_log`, 3)
	if n := e.Count(`SELECT count(*) FROM download_log`); n != 3 {
		t.Fatalf("download rows: %d", n)
	}
}
