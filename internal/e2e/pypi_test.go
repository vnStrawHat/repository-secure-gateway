//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rsg/internal/e2e/harness"
)

// upload writes a wheel and an sdist of name@version and uploads them with
// twine to repo.
func (e *env) twineUpload(t *testing.T, c *harness.Clients, repo, name, version string) harness.Result {
	t.Helper()
	dir := filepath.Join(c.Dir, "dist", repo, name+"-"+version)
	os.MkdirAll(dir, 0o750)
	var files []string
	for _, build := range []func(string, string) (string, []byte){harness.Wheel, harness.Sdist} {
		f, b := build(name, version)
		p := filepath.Join(dir, f)
		os.WriteFile(p, b, 0o640)
		files = append(files, p)
	}
	args := append([]string{"upload", "--non-interactive", "--disable-progress-bar", "--repository-url", c.RepoURL(repo), "-u", c.User, "-p", c.Pass}, files...)
	return c.Run(c.Dir, harness.PipEnv(), harness.Twine(t), args...)
}

// pipInstall installs packages into a fresh venv through the group and
// returns the result and the venv's python.
func (e *env) pipInstall(t *testing.T, c *harness.Clients, venv string, args ...string) (harness.Result, string) {
	t.Helper()
	py := c.Venv(venv)
	all := append([]string{"-m", "pip", "install", "--no-cache-dir", "--index-url", c.AuthURL("pypi-group") + "simple/"}, args...)
	return c.Run(c.Dir, harness.PipEnv(), py, all...), py
}

// version imports a module in the venv and prints its VERSION.
func version(c *harness.Clients, py, module string) string {
	r := c.Run(c.Dir, harness.PipEnv(), py, "-c", "import "+module+"; print("+module+".VERSION)")
	return strings.TrimSpace(r.Output)
}

func TestPyPI(t *testing.T) {
	harness.Need(t, "python")
	harness.Twine(t)
	e := newEnv(t, "pypi")
	e.rebuildChangesNothing(t, "pypi-origin", "pypi-hosted")
	_, tok := e.Token(t, "ci")
	c := e.Clients(t, "dev", "admin", tok)
	up := e.up["pypi"]
	for _, p := range [][2]string{{"e2e-lib", "1.0.0"}, {"e2e-lib", "1.1.0"}, {"e2e-evil", "1.0.0"}, {"e2e-evil", "1.0.1"}} {
		if r := e.twineUpload(t, c, "pypi-origin", p[0], p[1]); !r.OK() {
			t.Fatalf("upload %s %s to the origin:\n%s", p[0], p[1], tail(r.Output))
		}
	}

	t.Run("D4 upload to hosted", func(t *testing.T) {
		if r := e.twineUpload(t, c, "pypi-hosted", "e2e-mine", "1.0.0"); !r.OK() {
			t.Fatalf("upload:\n%s", tail(r.Output))
		}
		if r := e.twineUpload(t, c, "pypi-hosted", "e2e-mine", "1.0.0"); r.OK() {
			t.Error("the same files were uploaded twice under allow_once")
		}
	})

	t.Run("D4 install through the group", func(t *testing.T) {
		r, py := e.pipInstall(t, c, "v1", "e2e-lib", "e2e-mine")
		if !r.OK() {
			t.Fatalf("pip install:\n%s", tail(r.Output))
		}
		if v := version(c, py, "e2e_lib"); v != "1.1.0" {
			t.Errorf("e2e-lib: %q, want 1.1.0", v)
		}
		wheel, _ := harness.Wheel("e2e-lib", "1.1.0")
		if n := up.Count(wheel); n != 1 {
			t.Errorf("upstream wheel requests: %d, want 1", n)
		}
		// Names are normalized: these are all the same project.
		for i, name := range []string{"E2E_Lib", "e2e.lib", "e2e--lib"} {
			if r, _ := e.pipInstall(t, c, "norm"+string(rune('a'+i)), name); !r.OK() {
				t.Errorf("pip install %s:\n%s", name, tail(r.Output))
			}
		}
		if n := up.Count(wheel); n != 1 {
			t.Errorf("installs went upstream again: %d", n)
		}
	})

	t.Run("D4 a malicious newest version is skipped", func(t *testing.T) {
		r, py := e.pipInstall(t, c, "v2", "e2e-evil")
		if !r.OK() || version(c, py, "e2e_evil") != "1.0.0" {
			t.Errorf("pip install e2e-evil: %q\n%s", version(c, py, "e2e_evil"), tail(r.Output))
		}
		_, page := e.Get(t, "/repo/pypi-group/simple/e2e-evil/")
		if strings.Contains(string(page), "1.0.1") {
			t.Errorf("the simple page lists the malicious version:\n%s", page)
		}
		if r, _ := e.pipInstall(t, c, "v3", "e2e-evil==1.0.1"); r.OK() {
			t.Error("pip installed the malicious version")
		}
	})

	t.Run("D4 --require-hashes", func(t *testing.T) {
		_, good := harness.Wheel("e2e-lib", "1.1.0")
		req := c.WriteFile("req-good.txt", "e2e-lib==1.1.0 --hash=sha256:"+harness.SHA256(good)+"\n")
		if r, _ := e.pipInstall(t, c, "h1", "--require-hashes", "--only-binary", ":all:", "-r", req); !r.OK() {
			t.Errorf("the right hash failed:\n%s", tail(r.Output))
		}
		bad := c.WriteFile("req-bad.txt", "e2e-lib==1.1.0 --hash=sha256:"+strings.Repeat("0", 64)+"\n")
		if r, _ := e.pipInstall(t, c, "h2", "--require-hashes", "--only-binary", ":all:", "-r", bad); r.OK() {
			t.Error("a wrong hash installed")
		}
	})

	t.Run("D4 a slow cold file: pip's retries join the same download", func(t *testing.T) {
		// A miss is answered only once the whole file is fetched and
		// verified (033). pip gives up a read after --timeout and retries.
		if r := e.twineUpload(t, c, "pypi-origin", "e2e-slow", "1.0.0"); !r.OK() {
			t.Fatalf("upload:\n%s", tail(r.Output))
		}
		wheel, _ := harness.Wheel("e2e-slow", "1.0.0")
		up.Set(wheel, harness.Fault{Delay: 6 * time.Second})
		defer up.Clear()
		if r, _ := e.pipInstall(t, c, "s0", "--only-binary", ":all:", "--timeout", "2", "--retries", "0", "e2e-slow"); r.OK() {
			t.Error("pip without retries waited past its timeout")
		}
		r, py := e.pipInstall(t, c, "s1", "--only-binary", ":all:", "--timeout", "2", "e2e-slow")
		if !r.OK() || version(c, py, "e2e_slow") != "1.0.0" {
			t.Errorf("pip with its default retries:\n%s", tail(r.Output))
		}
		if n := up.Count(wheel); n != 1 {
			t.Errorf("upstream wheel requests: %d, want 1 (the retries join the first download)", n)
		}
	})

	t.Run("D4 a corrupted upstream file is not cached", func(t *testing.T) {
		if r := e.twineUpload(t, c, "pypi-origin", "e2e-fresh", "1.0.0"); !r.OK() {
			t.Fatalf("upload:\n%s", tail(r.Output))
		}
		wheel, body := harness.Wheel("e2e-fresh", "1.0.0")
		up.Set(wheel, harness.Fault{Corrupt: true})
		first, _ := e.pipInstall(t, c, "c1", "--only-binary", ":all:", "e2e-fresh")
		up.Clear()
		r, py := e.pipInstall(t, c, "c2", "--only-binary", ":all:", "e2e-fresh")
		if !r.OK() || version(c, py, "e2e_fresh") != "1.0.0" {
			t.Errorf("after a corrupted upstream wheel (first ok=%v), the next install fails:\n%s", first.OK(), tail(r.Output))
		}
		if c, b := e.Get(t, "/repo/pypi-proxy/packages/e2e-fresh/"+wheel); c != 200 || harness.SHA256(b) != harness.SHA256(body) {
			t.Errorf("the proxy serves %d with sha256 %s, want the original", c, harness.SHA256(b))
		}
	})
}
