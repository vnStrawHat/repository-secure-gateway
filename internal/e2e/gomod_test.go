//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsg/internal/e2e/harness"
)

func TestGoModules(t *testing.T) {
	harness.Need(t, "go")
	e := newEnv(t)
	src := harness.NewGoProxyDir(t, filepath.Join(e.Dir, "goproxy"))
	for _, m := range [][2]string{
		{"example.com/e2e/lib", "v1.0.0"}, {"example.com/e2e/lib", "v1.1.0"},
		{"example.com/e2e/evil", "v1.0.0"}, {"example.com/e2e/evil", "v1.0.1"},
		{"example.com/e2e/Upper", "v1.0.0"},
	} {
		src.Add(t, m[0], m[1])
	}
	up := harness.NewUpstream(t, src.URL)
	e.Repo(t, map[string]any{"name": "go-proxy", "format": "go", "type": "proxy", "proxy": map[string]any{"url": up.URL + "/"}})
	// go refuses to send credentials over plain http (the harness has no
	// TLS), so the group allows anonymous reads (spec 049).
	e.Repo(t, map[string]any{"name": "go-group", "format": "go", "type": "group", "members": []string{"go-proxy"}, "anonymous": true})
	c := e.Clients(t, "dev", "", "")
	goenv := c.GoEnv(strings.TrimSuffix(c.RepoURL("go-group"), "/"))
	gorun := func(dir string, args ...string) harness.Result { return c.Run(dir, goenv, "go", args...) }
	fresh := func() { gorun("", "clean", "-modcache") }

	app := func(dir string, requires ...string) {
		mod := "module app\n\ngo 1.21\n"
		if len(requires) > 0 {
			mod += "\nrequire (\n\t" + strings.Join(requires, "\n\t") + "\n)\n"
		}
		c.WriteFile(filepath.Join("work", dir, "go.mod"), mod)
		imports := ""
		for _, r := range requires {
			imports += "\t_ \"" + strings.Fields(r)[0] + "\"\n"
		}
		c.WriteFile(filepath.Join("work", dir, "main.go"), "package main\n\nimport (\n"+imports+")\n\nfunc main() {}\n")
	}

	t.Run("D5 download and build", func(t *testing.T) {
		app("app", "example.com/e2e/lib v1.1.0", "example.com/e2e/Upper v1.0.0")
		if r := gorun("app", "build", "./..."); !r.OK() {
			t.Fatalf("go build:\n%s", tail(r.Output))
		}
		sum, _ := os.ReadFile(filepath.Join(c.Dir, "work", "app", "go.sum"))
		if !strings.Contains(string(sum), "example.com/e2e/lib v1.1.0 h1:") {
			t.Fatalf("go.sum:\n%s", sum)
		}
		zip := "/example.com/e2e/lib/@v/v1.1.0.zip"
		if n := up.Hits(zip); n != 1 {
			t.Errorf("upstream zip requests: %d, want 1", n)
		}
		// A new machine: empty module cache, go.sum verifies what the gateway serves.
		fresh()
		if r := gorun("app", "mod", "download", "-x"); !r.OK() {
			t.Fatalf("download with go.sum:\n%s", tail(r.Output))
		}
		if r := gorun("app", "mod", "verify"); !r.OK() {
			t.Errorf("go mod verify:\n%s", tail(r.Output))
		}
		if n := up.Hits(zip); n != 1 {
			t.Errorf("the second download went upstream: %d", n)
		}
		if n := up.Hits("/example.com/e2e/!upper/@v/v1.0.0.zip"); n != 1 {
			t.Errorf("escaped upper-case module path: %d upstream requests", n)
		}
	})

	t.Run("D5 @latest skips a malicious version", func(t *testing.T) {
		r := gorun("", "list", "-m", "-json", "example.com/e2e/evil@latest")
		if !r.OK() || !strings.Contains(r.Output, `"Version": "v1.0.0"`) {
			t.Errorf("evil@latest:\n%s", tail(r.Output))
		}
		r = gorun("", "list", "-m", "-versions", "example.com/e2e/evil")
		if strings.Contains(r.Output, "v1.0.1") {
			t.Errorf("the version list shows the malicious version:\n%s", r.Output)
		}
		app("evil", "example.com/e2e/evil v1.0.1")
		if r := gorun("evil", "build", "./..."); r.OK() {
			t.Error("a build with the malicious version passed")
		}
	})

	t.Run("D5 missing version", func(t *testing.T) {
		r := gorun("", "mod", "download", "-json", "example.com/e2e/lib@v9.9.9")
		if r.OK() || !(strings.Contains(r.Output, "404") || strings.Contains(r.Output, "410") || strings.Contains(r.Output, "unknown revision") || strings.Contains(r.Output, "not found")) {
			t.Errorf("missing version:\n%s", tail(r.Output))
		}
	})
}
