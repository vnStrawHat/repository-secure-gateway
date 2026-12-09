package harness

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// Wheel builds a pure-Python wheel of project name at version (no build
// backend needed) and returns its file name and content.
func Wheel(name, version string) (string, []byte) {
	mod := strings.ReplaceAll(strings.ToLower(name), "-", "_")
	dist := mod + "-" + version + ".dist-info"
	files := []struct{ name, body string }{
		{mod + "/__init__.py", fmt.Sprintf("VERSION = %q\n", version)},
		{dist + "/METADATA", fmt.Sprintf("Metadata-Version: 2.1\nName: %s\nVersion: %s\nSummary: e2e fixture\n", name, version)},
		{dist + "/WHEEL", "Wheel-Version: 1.0\nGenerator: rsg-e2e\nRoot-Is-Purelib: true\nTag: py3-none-any\n"},
	}
	var record strings.Builder
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		w, _ := zw.Create(f.name)
		w.Write([]byte(f.body))
		sum := sha256.Sum256([]byte(f.body))
		fmt.Fprintf(&record, "%s,sha256=%s,%d\n", f.name, base64.RawURLEncoding.EncodeToString(sum[:]), len(f.body))
	}
	fmt.Fprintf(&record, "%s/RECORD,,\n", dist)
	w, _ := zw.Create(dist + "/RECORD")
	w.Write([]byte(record.String()))
	zw.Close()
	return fmt.Sprintf("%s-%s-py3-none-any.whl", mod, version), buf.Bytes()
}

// Sdist builds a source distribution with its PKG-INFO.
func Sdist(name, version string) (string, []byte) {
	mod := strings.ReplaceAll(strings.ToLower(name), "-", "_")
	base := mod + "-" + version
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range []struct{ name, body string }{
		{base + "/PKG-INFO", fmt.Sprintf("Metadata-Version: 2.1\nName: %s\nVersion: %s\nSummary: e2e fixture\n", name, version)},
		{base + "/" + mod + "/__init__.py", fmt.Sprintf("VERSION = %q\n", version)},
	} {
		tw.WriteHeader(&tar.Header{Name: f.name, Mode: 0o644, Size: int64(len(f.body)), ModTime: time.Unix(1700000000, 0)})
		tw.Write([]byte(f.body))
	}
	tw.Close()
	gz.Close()
	return base + ".tar.gz", buf.Bytes()
}

var (
	twineOnce sync.Once
	twinePath string
	twineErr  error
)

// Twine returns the twine executable of .cache/e2e/venv, creating the venv
// and installing twine with the developer's own pip configuration the first
// time. It fails the test when that is not possible.
func Twine(t testing.TB) string {
	t.Helper()
	Need(t, "python")
	twineOnce.Do(func() {
		venv := filepath.Join(Root, ".cache", "e2e", "venv")
		bin := filepath.Join(venv, "bin")
		if runtime.GOOS == "windows" {
			bin = filepath.Join(venv, "Scripts")
		}
		twinePath = filepath.Join(bin, "twine"+exeSuffix())
		if _, err := os.Stat(twinePath); err == nil {
			return
		}
		for _, args := range [][]string{{"python", "-m", "venv", venv}, {filepath.Join(bin, "python"+exeSuffix()), "-m", "pip", "install", "-q", "twine"}} {
			cmd := exec.Command(args[0], args[1:]...)
			cmd.Env = append(os.Environ(), "PIP_CACHE_DIR="+filepath.Join(Root, ".cache", "e2e", "pip"))
			var out bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &out
			if err := cmd.Run(); err != nil {
				twineErr = fmt.Errorf("installing twine (%s): %v\n%s", strings.Join(args, " "), err, out.String())
				return
			}
		}
	})
	if twineErr != nil {
		t.Fatal(twineErr)
	}
	return twinePath
}

// Venv creates a fresh virtual environment under the client directory and
// returns its python executable.
func (c *Clients) Venv(name string) string {
	c.t.Helper()
	venv := filepath.Join(c.Dir, name)
	if r := c.Run(c.Dir, nil, "python", "-m", "venv", venv); !r.OK() {
		c.t.Fatalf("venv:\n%s", r.Output)
	}
	if runtime.GOOS == "windows" {
		return filepath.Join(venv, "Scripts", "python.exe")
	}
	return filepath.Join(venv, "bin", "python")
}

// PipEnv is the environment of pip commands: no configuration file at all.
func PipEnv() []string {
	return []string{"PIP_CONFIG_FILE=" + os.DevNull, "PIP_DISABLE_PIP_VERSION_CHECK=1", "PIP_NO_CACHE_DIR=1", "PYTHONNOUSERSITE=1"}
}
