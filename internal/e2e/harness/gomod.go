package harness

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"golang.org/x/mod/module"
	modzip "golang.org/x/mod/zip"
)

// GoProxyDir is a static GOPROXY tree (list, .info, .mod, .zip) served over
// HTTP, standing in for a public module proxy.
type GoProxyDir struct {
	Root string
	URL  string
}

// NewGoProxyDir serves an empty tree under dir.
func NewGoProxyDir(t testing.TB, dir string) *GoProxyDir {
	t.Helper()
	os.MkdirAll(dir, 0o750)
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	t.Cleanup(srv.Close)
	return &GoProxyDir{Root: dir, URL: srv.URL}
}

// Add writes module path@version with one package file, and updates the
// version list.
func (g *GoProxyDir) Add(t testing.TB, path, version string) {
	t.Helper()
	esc, err := module.EscapePath(path)
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(g.Root, "..", "gosrc", esc, version)
	pkg := path[strings.LastIndex(path, "/")+1:]
	gomod := fmt.Sprintf("module %s\n\ngo 1.21\n", path)
	files := map[string]string{
		"go.mod":  gomod,
		"lib.go":  fmt.Sprintf("package %s\n\n// Version is the module version.\nconst Version = %q\n", strings.ToLower(pkg), version),
		"LICENSE": "MIT\n",
	}
	for name, body := range files {
		p := filepath.Join(src, name)
		os.MkdirAll(filepath.Dir(p), 0o750)
		os.WriteFile(p, []byte(body), 0o640)
	}
	dir := filepath.Join(g.Root, esc, "@v")
	os.MkdirAll(dir, 0o750)
	z, err := os.Create(filepath.Join(dir, version+".zip"))
	if err != nil {
		t.Fatal(err)
	}
	if err := modzip.CreateFromDir(z, module.Version{Path: path, Version: version}, src); err != nil {
		t.Fatal(err)
	}
	z.Close()
	os.WriteFile(filepath.Join(dir, version+".mod"), []byte(gomod), 0o640)
	os.WriteFile(filepath.Join(dir, version+".info"), []byte(fmt.Sprintf(`{"Version":%q,"Time":"2026-01-01T00:00:00Z"}`, version)), 0o640)
	list, _ := os.ReadFile(filepath.Join(dir, "list"))
	vs := strings.Fields(string(list))
	vs = append(vs, version)
	sort.Strings(vs)
	os.WriteFile(filepath.Join(dir, "list"), []byte(strings.Join(vs, "\n")+"\n"), 0o640)
}

// GoEnv is the environment of go commands for a client: its own module and
// build caches, the given GOPROXY, no checksum database (the test modules
// are not in the public one; go.sum still verifies) and no toolchain download.
func (c *Clients) GoEnv(goproxy string) []string {
	return []string{"GOPROXY=" + goproxy, "GOSUMDB=off", "GOTOOLCHAIN=local",
		"GOFLAGS=-modcacherw -mod=mod", "GOPATH=" + filepath.Join(c.Dir, "gopath"), "GOMODCACHE=" + filepath.Join(c.Dir, "gopath", "pkg", "mod"),
		"GOCACHE=" + filepath.Join(c.Dir, "gocache"), "GOENV=off", "GOTELEMETRY=off", "CGO_ENABLED=0"}
}
