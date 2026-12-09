//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsg/internal/e2e/harness"
)

// TestRaw drives raw repositories with curl (spec 039).
func TestRaw(t *testing.T) {
	harness.Need(t, "curl")
	e := newEnv(t, "raw")
	c := e.Clients(t, "curl", "admin", e.Password)
	cred := "admin:" + e.Password
	curl := func(args ...string) (string, bool) {
		t.Helper()
		r := c.Run("", nil, "curl", append([]string{"-sS", "-u", cred, "-w", "%{http_code}"}, args...)...)
		return strings.TrimSpace(r.Output), r.OK()
	}
	file := c.WriteFile("work/app-1.0.bin", "raw e2e payload")
	url := func(repo, p string) string { return c.RepoURL(repo) + p }

	t.Run("D9 upload, download, delete", func(t *testing.T) {
		if out, _ := curl("-T", file, url("raw-hosted", "tools/app-1.0.bin")); !strings.HasSuffix(out, "201") {
			t.Fatalf("upload: %s", out)
		}
		if out, _ := curl("-T", file, url("raw-hosted", "tools/app-1.0.bin")); !strings.HasSuffix(out, "409") {
			t.Errorf("second upload under allow_once: %s", out)
		}
		got := filepath.Join(c.Dir, "work", "got.bin")
		for _, repo := range []string{"raw-hosted", "raw-group"} {
			os.Remove(got)
			if out, _ := curl("-o", got, url(repo, "tools/app-1.0.bin")); out != "200" {
				t.Fatalf("download from %s: %s", repo, out)
			}
			if b, _ := os.ReadFile(got); string(b) != "raw e2e payload" {
				t.Fatalf("content from %s: %q", repo, b)
			}
		}
		if out, _ := curl("-X", "DELETE", url("raw-hosted", "tools/app-1.0.bin")); out != "204" {
			t.Fatalf("delete: %s", out)
		}
		if out, _ := curl("-o", got, url("raw-group", "tools/app-1.0.bin")); out != "404" {
			t.Errorf("after the delete: %s", out)
		}
	})

	t.Run("D9 proxy", func(t *testing.T) {
		if code := e.Put(t, "/repo/raw-origin/dist/tool-2.0.tar.gz", []byte("from upstream")); code != 201 {
			t.Fatalf("origin: %d", code)
		}
		got := filepath.Join(c.Dir, "work", "tool.tgz")
		for _, repo := range []string{"raw-proxy", "raw-group", "raw-proxy"} {
			os.Remove(got)
			if out, _ := curl("-o", got, url(repo, "dist/tool-2.0.tar.gz")); out != "200" {
				t.Fatalf("download from %s: %s", repo, out)
			}
			if b, _ := os.ReadFile(got); string(b) != "from upstream" {
				t.Fatalf("content from %s: %q", repo, b)
			}
		}
		if n := e.up["raw"].Hits("/dist/tool-2.0.tar.gz"); n != 1 {
			t.Errorf("upstream requests: %d, want 1 (cached)", n)
		}
		if out, _ := curl("-T", file, url("raw-proxy", "x.bin")); !strings.HasSuffix(out, "405") {
			t.Errorf("upload to a proxy: %s", out)
		}
	})
}
