package pypi_test

import (
	"bytes"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"testing"
	"time"

	"rsg/internal/repository/format/formattest"
	"rsg/internal/repository/format/pypi"
	"rsg/internal/repository/repo"
)

// TestRootIndex: /simple/ lists the projects of hosted, proxy and group
// repositories, in HTML and JSON (spec 034).
func TestRootIndex(t *testing.T) {
	e := setup(t)
	if got := e.Want("GET", "/repo/pypi-hosted/simple/", "", 200); strings.Contains(got, "<a ") {
		t.Fatalf("empty hosted index: %s", got)
	}
	if code, _ := upload(e, "pypi-hosted", "My.Pkg", "1.0", "my_pkg-1.0-py3-none-any.whl", "whl", nil); code != 200 {
		t.Fatalf("upload: %d", code)
	}
	if got := e.Want("GET", "/repo/pypi-hosted/simple/", "", 200); !strings.Contains(got, `<a href="my-pkg/">my-pkg</a>`) {
		t.Fatalf("hosted index: %s", got)
	}
	if got := e.Want("GET", "/repo/pypi-proxy/simple/", "", 200); !strings.Contains(got, `<a href="demo-lib/">Demo_Lib</a>`) ||
		!strings.Contains(got, `<a href="other-pkg/">other.pkg</a>`) {
		t.Fatalf("proxy index: %s", got)
	}
	hits := e.Hits.Load()
	code, body, h := e.Do("GET", "/repo/pypi-public/simple/", "", "Accept", "application/vnd.pypi.simple.v1+json")
	want := `{"meta":{"api-version":"1.0"},"projects":[{"name":"Demo_Lib"},{"name":"my-pkg"},{"name":"other.pkg"}]}`
	if code != 200 || strings.TrimSpace(body) != want || h.Get("Content-Type") != "application/vnd.pypi.simple.v1+json" {
		t.Fatalf("group index: %d %s %v", code, body, h)
	}
	if e.Hits.Load() != hits {
		t.Fatal("the group refetched the cached upstream index")
	}
	if code, _, h := e.Do("GET", "/repo/pypi-public/simple", ""); code != 301 || !strings.HasSuffix(h.Get("Location"), "/simple/") {
		t.Fatalf("redirect: %d %v", code, h)
	}
}

// TestRootIndexLarge: an upstream root of the public index's size (500,000
// names) is served through the proxy and the group; it is parsed once.
func TestRootIndexLarge(t *testing.T) {
	if testing.Short() {
		t.Skip("large root index")
	}
	const n = 500_000
	var page bytes.Buffer
	page.WriteString("<html><body>\n")
	for i := range n {
		fmt.Fprintf(&page, "<a href=\"/simple/project-%07d/\">Project_%07d</a>\n", i, i)
	}
	page.WriteString("</body></html>\n")
	up := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/simple/" {
			w.Write(page.Bytes())
			return
		}
		http.NotFound(w, r)
	})
	e := formattest.New(t, pypi.New(), "", up,
		&repo.Repository{Name: "pypi-hosted", Format: "pypi", Type: "hosted"},
		&repo.Repository{Name: "pypi-proxy", Format: "pypi", Type: "proxy", Proxy: &repo.Proxy{URL: formattest.Upstream}},
		&repo.Repository{Name: "pypi-public", Format: "pypi", Type: "group", Members: []string{"pypi-hosted", "pypi-proxy"}},
	)
	for i, path := range []string{"/repo/pypi-proxy/simple/", "/repo/pypi-public/simple/", "/repo/pypi-public/simple/"} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		start := time.Now()
		code, body, _ := e.Do("GET", path, "", "Accept", "application/vnd.pypi.simple.v1+json")
		runtime.ReadMemStats(&after)
		if code != 200 || strings.Count(body, `"name"`) != n {
			t.Fatalf("%s: %d, %d names", path, code, strings.Count(body, `"name"`))
		}
		t.Logf("request %d %s: %v, %d MB allocated, %d MB body", i+1, path, time.Since(start).Round(time.Millisecond),
			(after.TotalAlloc-before.TotalAlloc)>>20, len(body)>>20)
	}
	if hits := e.Hits.Load(); hits != 1 {
		t.Fatalf("upstream requests: %d, want 1", hits)
	}
}
