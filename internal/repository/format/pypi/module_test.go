package pypi_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"

	"rsg/internal/repository/format/formattest"
	"rsg/internal/repository/format/pypi"
	"rsg/internal/repository/repo"
)

func sum(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

// The upstream index lists 1.0 (absolute URL), 1.1 (relative URL) and 2.0
// (blocked by the test policy); 1.2 is listed with a wrong hash.
func setup(t *testing.T) *formattest.Env {
	up := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host
		switch r.URL.Path {
		case "/simple/":
			io.WriteString(w, `<html><body><a href="/simple/demo-lib/">Demo_Lib</a>
<a href="/simple/other-pkg/">other.pkg</a></body></html>`)
		case "/simple/demo-lib/":
			fmt.Fprintf(w, `<html><body>
<a href="%s/files/aa/demo_lib-1.0-py3-none-any.whl#sha256=%s" data-requires-python="&gt;=3.8" data-dist-info-metadata="sha256=x">demo_lib-1.0-py3-none-any.whl</a>
<a href="../../files/bb/demo-lib-1.1.tar.gz#sha256=%s">demo-lib-1.1.tar.gz</a>
<a href="%s/files/cc/demo_lib-2.0-py3-none-any.whl#sha256=%s">demo_lib-2.0-py3-none-any.whl</a>
<a href="%s/files/dd/demo_lib-1.2-py3-none-any.whl#sha256=%s">demo_lib-1.2-py3-none-any.whl</a>
</body></html>`, base, sum("whl 1.0"), sum("sdist 1.1"), base, sum("whl 2.0"), base, sum("not this"))
		case "/files/aa/demo_lib-1.0-py3-none-any.whl":
			io.WriteString(w, "whl 1.0")
		case "/files/bb/demo-lib-1.1.tar.gz":
			io.WriteString(w, "sdist 1.1")
		case "/files/cc/demo_lib-2.0-py3-none-any.whl":
			io.WriteString(w, "whl 2.0")
		case "/files/dd/demo_lib-1.2-py3-none-any.whl":
			io.WriteString(w, "tampered")
		default:
			http.NotFound(w, r)
		}
	})
	return formattest.New(t, pypi.New(), "2.0", up,
		&repo.Repository{Name: "pypi-hosted", Format: "pypi", Type: "hosted"},
		&repo.Repository{Name: "pypi-proxy", Format: "pypi", Type: "proxy", Proxy: &repo.Proxy{URL: formattest.Upstream}},
		&repo.Repository{Name: "pypi-public", Format: "pypi", Type: "group", Members: []string{"pypi-hosted", "pypi-proxy"}},
	)
}

// upload posts a file the way twine does.
func upload(e *formattest.Env, repoName, name, version, filename, content string, extra map[string]string, hdr ...string) (int, string) {
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	fields := map[string]string{":action": "file_upload", "name": name, "version": version, "sha256_digest": sum(content), "requires_python": ">=3.9"}
	for k, v := range extra {
		fields[k] = v
	}
	for k, v := range fields {
		mw.WriteField(k, v)
	}
	fw, _ := mw.CreateFormFile("content", filename)
	io.WriteString(fw, content)
	mw.Close()
	code, body, _ := e.Do("POST", "/repo/"+repoName+"/", b.String(), append([]string{"Content-Type", mw.FormDataContentType()}, hdr...)...)
	return code, body
}

func TestUpload(t *testing.T) {
	e := setup(t)
	if code, body := upload(e, "pypi-hosted", "Demo_Lib", "0.9", "demo_lib-0.9-py3-none-any.whl", "whl 0.9", nil); code != 200 {
		t.Fatalf("upload: %d %s", code, body)
	}
	if code, _ := upload(e, "pypi-hosted", "demo-lib", "0.9", "demo_lib-0.9-py3-none-any.whl", "again", nil); code != 409 {
		t.Fatalf("allow_once: %d", code)
	}
	if code, _ := upload(e, "pypi-hosted", "demo-lib", "0.8", "demo_lib-0.8.tar.gz", "sdist", map[string]string{"sha256_digest": sum("other")}); code != 400 {
		t.Fatalf("digest mismatch: %d", code)
	}
	e.Want("GET", "/repo/pypi-hosted/packages/demo-lib/demo_lib-0.8.tar.gz", "", 404) // discarded
	if code, _ := upload(e, "pypi-hosted", "other", "0.9", "demo_lib-0.9.tar.gz", "x", nil); code != 400 {
		t.Fatalf("name mismatch: %d", code)
	}
	if code, _ := upload(e, "pypi-proxy", "demo-lib", "0.7", "demo_lib-0.7.tar.gz", "x", nil); code != 405 {
		t.Fatalf("proxy upload: %d", code)
	}
	page := e.Want("GET", "/repo/pypi-hosted/simple/demo-lib/", "", 200)
	want := `/repo/pypi-hosted/packages/demo-lib/demo_lib-0.9-py3-none-any.whl#sha256=` + sum("whl 0.9")
	if !strings.Contains(page, want) || !strings.Contains(page, "&gt;=3.9") {
		t.Fatalf("hosted page: %s", page)
	}
	if got := e.Want("GET", "/repo/pypi-hosted/packages/demo-lib/demo_lib-0.9-py3-none-any.whl", "", 200); got != "whl 0.9" {
		t.Fatalf("file: %q", got)
	}
	if n := e.Count(`SELECT count(*) FROM audit_log WHERE action = 'content.upload'`); n != 1 {
		t.Fatalf("upload audit rows: %d", n)
	}
}

func TestProxyAndGroup(t *testing.T) {
	e := setup(t)
	upload(e, "pypi-hosted", "demo-lib", "0.9", "demo_lib-0.9-py3-none-any.whl", "whl 0.9", nil)

	// Name normalization and trailing slash redirect.
	if code, _, h := e.Do("GET", "/repo/pypi-proxy/simple/Demo_Lib", ""); code != 301 || h.Get("Location") != "/repo/pypi-proxy/simple/demo-lib/" {
		t.Fatalf("redirect: %d %q", code, h.Get("Location"))
	}
	page := e.Want("GET", "/repo/pypi-proxy/simple/demo-lib/", "", 200)
	if strings.Contains(page, "2.0") || strings.Contains(page, "metadata") || !strings.Contains(page, "/repo/pypi-proxy/packages/demo-lib/demo-lib-1.1.tar.gz") {
		t.Fatalf("proxy page: %s", page)
	}
	if got := e.Want("GET", "/repo/pypi-proxy/packages/demo-lib/demo-lib-1.1.tar.gz", "", 200); got != "sdist 1.1" {
		t.Fatalf("relative file: %q", got)
	}
	before := e.Hits.Load()
	e.Want("GET", "/repo/pypi-proxy/packages/demo-lib/demo-lib-1.1.tar.gz", "", 200)
	if e.Hits.Load() != before {
		t.Fatal("second download went upstream")
	}
	e.Want("GET", "/repo/pypi-proxy/packages/demo-lib/demo_lib-2.0-py3-none-any.whl", "", 403)
	e.Want("GET", "/repo/pypi-proxy/packages/demo-lib/demo_lib-1.2-py3-none-any.whl", "", 502) // hash mismatch
	e.Want("GET", "/repo/pypi-proxy/packages/demo-lib/demo_lib-9.9-py3-none-any.whl", "", 404)

	// JSON by Accept.
	code, body, h := e.Do("GET", "/repo/pypi-public/simple/demo-lib/", "", "Accept", "application/vnd.pypi.simple.v1+json")
	if code != 200 || h.Get("Content-Type") != "application/vnd.pypi.simple.v1+json" || !strings.Contains(body, `"demo_lib-0.9-py3-none-any.whl"`) || !strings.Contains(body, `"demo_lib-1.0-py3-none-any.whl"`) || strings.Contains(body, "2.0-py3") {
		t.Fatalf("group json: %d %s %s", code, h.Get("Content-Type"), body)
	}
	if got := e.Want("GET", "/repo/pypi-public/packages/demo-lib/demo_lib-1.0-py3-none-any.whl", "", 200); got != "whl 1.0" {
		t.Fatalf("group proxied file: %q", got)
	}
	e.Want("GET", "/repo/pypi-public/packages/demo-lib/demo_lib-0.9-py3-none-any.whl", "", 200)
	e.Want("GET", "/repo/pypi-public/simple/no-such/", "", 404)
	e.Eventually(`SELECT count(*) FROM download_log`, 4)
}
