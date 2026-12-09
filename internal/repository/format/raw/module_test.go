package raw_test

import (
	"context"
	"io"
	"net/http"
	"testing"

	"rsg/internal/repository/cleanup"
	"rsg/internal/repository/format/formattest"
	"rsg/internal/repository/format/raw"
	"rsg/internal/repository/repo"
	"rsg/internal/security/audit"
)

func setup(t *testing.T) *formattest.Env {
	up := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/dist/tool-1.0.tar.gz" {
			io.WriteString(w, "upstream tool")
			return
		}
		http.NotFound(w, r)
	})
	return formattest.New(t, raw.New(), "", up,
		&repo.Repository{Name: "raw-hosted", Format: "raw", Type: "hosted", Hosted: &repo.Hosted{WritePolicy: "allow_once"}},
		&repo.Repository{Name: "raw-open", Format: "raw", Type: "hosted", Hosted: &repo.Hosted{WritePolicy: "allow"}},
		&repo.Repository{Name: "raw-proxy", Format: "raw", Type: "proxy", Proxy: &repo.Proxy{URL: formattest.Upstream}},
		&repo.Repository{Name: "raw-all", Format: "raw", Type: "group", Members: []string{"raw-hosted", "raw-proxy"}},
	)
}

func TestHosted(t *testing.T) {
	e := setup(t)
	f := "/repo/raw-hosted/tools/linux/app.txt"
	e.Want("PUT", f, "hello raw", 201)
	e.Want("PUT", f, "again", 409) // allow_once
	if got := e.Want("GET", f, "", 200); got != "hello raw" {
		t.Fatalf("get: %q", got)
	}
	if code, body, h := e.Do("GET", f, "", "Range", "bytes=6-"); code != 206 || body != "raw" || h.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("range: %d %q %v", code, body, h)
	}
	e.Want("HEAD", f, "", 200)
	e.Want("PUT", "/repo/raw-hosted/page.html", "<script>alert(1)</script>", 201)
	if _, _, h := e.Do("GET", "/repo/raw-hosted/page.html", ""); h.Get("Content-Security-Policy") != "sandbox" || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("served html is not inert: %v", h)
	}
	if n := e.Count(`SELECT count(*) FROM component WHERE namespace = 'tools/linux' AND name = 'app.txt' AND version = '-'`); n != 1 {
		t.Fatalf("component: %d", n)
	}
	e.Want("PUT", "/repo/raw-open/a.bin", "1", 201)
	e.Want("PUT", "/repo/raw-open/a.bin", "2", 201)
	if got := e.Want("GET", "/repo/raw-open/a.bin", "", 200); got != "2" {
		t.Fatalf("overwrite: %q", got)
	}
	for _, bad := range []string{"/repo/raw-hosted/dir/", "/repo/raw-hosted/"} { // the mux redirects a//b and ..
		e.Want("PUT", bad, "x", 404)
	}
	e.Want("DELETE", f, "", 204)
	e.Want("DELETE", f, "", 404)
	e.Want("GET", f, "", 404)
	if n := e.Count(`SELECT count(*) FROM audit_log WHERE action IN ('content.upload', 'content.delete') AND target_id LIKE 'raw-hosted/tools/%'`); n != 2 {
		t.Fatalf("audit rows: %d", n)
	}
	e.Want("PUT", "/repo/raw-proxy/x", "x", 405)
	e.Want("DELETE", "/repo/raw-all/x", "", 405)

	// Content scopes see the request path.
	e.ScopedUser("dev", "dev-password-1", "raw-*", "raw", []string{"browse", "read", "add"}, []string{"/team/**"})
	auth := formattest.Basic("dev", "dev-password-1")
	if code, _, _ := e.Do("PUT", "/repo/raw-hosted/team/a.txt", "a", "Authorization", auth); code != 201 {
		t.Fatalf("scoped upload: %d", code)
	}
	if code, _, _ := e.Do("PUT", "/repo/raw-hosted/other/a.txt", "a", "Authorization", auth); code != 403 {
		t.Fatalf("upload out of scope: %d", code)
	}
}

func TestProxyGroup(t *testing.T) {
	e := setup(t)
	e.Want("PUT", "/repo/raw-hosted/dist/tool-1.0.tar.gz", "hosted tool", 201)
	if got := e.Want("GET", "/repo/raw-proxy/dist/tool-1.0.tar.gz", "", 200); got != "upstream tool" {
		t.Fatalf("proxy: %q", got)
	}
	hits := e.Hits.Load()
	e.Want("GET", "/repo/raw-proxy/dist/tool-1.0.tar.gz", "", 200)
	if e.Hits.Load() != hits {
		t.Fatal("second download went upstream")
	}
	if got := e.Want("GET", "/repo/raw-all/dist/tool-1.0.tar.gz", "", 200); got != "hosted tool" {
		t.Fatalf("group takes the first member: %q", got)
	}
	e.Want("GET", "/repo/raw-all/dist/missing.zip", "", 404)
}

func TestCleanup(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.Want("PUT", "/repo/raw-hosted/tmp/build-1.log", "1", 201)
	e.Want("PUT", "/repo/raw-hosted/keep/build-1.log", "1", 201)
	store := cleanup.New(e.Pool)
	re, rt := "^/tmp/", "release"
	if err := store.Save(ctx, cleanup.Policy{Name: "bad", Format: "raw", ReleaseType: &rt, Repositories: []string{"raw-hosted"}}, true, audit.Entry{Actor: "t"}); err == nil {
		t.Fatal("release_type accepted for raw")
	}
	if err := store.Save(ctx, cleanup.Policy{Name: "tmp", Format: "raw", PathRegex: &re, Repositories: []string{"raw-hosted"}}, true, audit.Entry{Actor: "t"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Run(ctx, func(string, ...any) {}); err != nil {
		t.Fatal(err)
	}
	e.Want("GET", "/repo/raw-hosted/tmp/build-1.log", "", 404)
	e.Want("GET", "/repo/raw-hosted/keep/build-1.log", "", 200)
}

func TestCoord(t *testing.T) {
	for p, ok := range map[string]bool{"/a": true, "/a/b/c.txt": true, "/": false, "/a/": false, "/a//b": false, "/a/../b": false, "/./a": false, "a": false} {
		if _, err := raw.Coord(p); (err == nil) != ok {
			t.Errorf("%q: %v", p, err)
		}
	}
	if c, _ := raw.Coord("/x.bin"); c.Namespace != "" || c.Name != "x.bin" || c.Version != "-" {
		t.Errorf("root file: %+v", c)
	}
}
