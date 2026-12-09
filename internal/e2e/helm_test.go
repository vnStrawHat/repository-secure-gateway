//go:build e2e

package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"rsg/internal/e2e/harness"
)

// helmPath is the helm client: the project's copy in .cache/bin, else PATH.
func helmPath(t *testing.T) string {
	t.Helper()
	for _, name := range []string{"helm.exe", "helm"} {
		if p := filepath.Join(harness.Root, ".cache", "bin", name); fileExists(p) {
			return p
		}
	}
	p, err := exec.LookPath("helm")
	if err != nil {
		t.Skip("SKIP: helm is not installed (.cache/bin or PATH)")
	}
	return p
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// TestHelm drives helm repositories with the real helm client (spec 040).
func TestHelm(t *testing.T) {
	bin := helmPath(t)
	e := newEnv(t, "helm", "docker")
	e.rebuildChangesNothing(t, "helm-origin", "helm-hosted")
	c := e.Clients(t, "helm", "admin", e.Password)
	home := filepath.Join(c.Dir, "home")
	env := []string{"HELM_CACHE_HOME=" + filepath.Join(home, "helm-cache"), "HELM_CONFIG_HOME=" + filepath.Join(home, "helm-config"),
		"HELM_DATA_HOME=" + filepath.Join(home, "helm-data"), "HELM_REGISTRY_CONFIG=" + filepath.Join(home, "helm-registry.json")}
	helm := func(args ...string) harness.Result { return c.Run("", env, bin, args...) }
	must := func(args ...string) string {
		t.Helper()
		r := helm(args...)
		if !r.OK() {
			t.Fatalf("helm %s:\n%s", strings.Join(args, " "), tail(r.Output))
		}
		return r.Output
	}
	pkg := func(name, version string) []byte {
		t.Helper()
		must("create", name)
		must("package", name, "--version", version, "--destination", "pkgs")
		b, err := os.ReadFile(filepath.Join(c.Dir, "work", "pkgs", name+"-"+version+".tgz"))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	put := func(repo string, chart []byte) {
		t.Helper()
		if code := e.Put(t, "/repo/"+repo+"/upload.tgz", chart); code != 201 {
			t.Fatalf("upload to %s: %d", repo, code)
		}
	}
	put("helm-hosted", pkg("e2e-app", "1.0.0"))
	up1, up2 := pkg("e2e-up", "1.0.0"), pkg("e2e-up", "2.0.0")
	put("helm-origin", up1)
	put("helm-origin", up2)
	// The proxy only lets e2e-up below 2.0.0 through.
	e.Must(t, 200, "PUT", "/api/v1/repositories/helm-proxy/whitelist", map[string]any{"enabled": true,
		"entries": []map[string]string{{"package": "e2e-up", "versions": "<2.0.0"}}})

	for _, repo := range []string{"helm-hosted", "helm-proxy", "helm-group"} {
		must("repo", "add", repo, c.RepoURL(repo), "--username", "admin", "--password", e.Password)
	}
	must("repo", "update")

	t.Run("D10 pull and template through hosted, proxy and group", func(t *testing.T) {
		for _, p := range [][3]string{{"helm-hosted", "e2e-app", "1.0.0"}, {"helm-proxy", "e2e-up", "1.0.0"}, {"helm-group", "e2e-app", "1.0.0"}, {"helm-group", "e2e-up", "1.0.0"}} {
			os.MkdirAll(filepath.Join(c.Dir, "work", "pulled", p[0]), 0o750) // helm does not create it
			must("pull", p[0]+"/"+p[1], "--version", p[2], "--destination", filepath.Join("pulled", p[0]))
			if !fileExists(filepath.Join(c.Dir, "work", "pulled", p[0], p[1]+"-"+p[2]+".tgz")) {
				t.Errorf("%s/%s %s not downloaded", p[0], p[1], p[2])
			}
		}
		if out := must("template", "demo", "helm-group/e2e-app", "--version", "1.0.0"); !strings.Contains(out, "kind: Deployment") {
			t.Errorf("template:\n%s", tail(out))
		}
		if out := must("search", "repo", "helm-group/", "--versions"); !strings.Contains(out, "helm-group/e2e-up") || !strings.Contains(out, "helm-group/e2e-app") {
			t.Errorf("search:\n%s", out)
		}
	})

	t.Run("D10 a version outside the whitelist is not offered", func(t *testing.T) {
		os.MkdirAll(filepath.Join(c.Dir, "work", "blocked"), 0o750)
		for _, repo := range []string{"helm-proxy", "helm-group"} {
			if r := helm("pull", repo+"/e2e-up", "--version", "2.0.0", "--destination", "blocked"); r.OK() {
				t.Errorf("%s pulled e2e-up 2.0.0", repo)
			}
		}
		if code, _ := e.Get(t, "/repo/helm-proxy/charts/e2e-up/e2e-up-2.0.0.tgz"); code != 403 {
			t.Errorf("direct download of the blocked version: %d, want 403", code)
		}
	})

	// helm push targets OCI registries only: charts go to a Docker repository (spec 040).
	t.Run("D10 helm push and pull through a Docker repository", func(t *testing.T) {
		host := e.Host
		must("registry", "login", host, "--username", "admin", "--password", e.Password, "--plain-http")
		must("push", filepath.Join("pkgs", "e2e-app-1.0.0.tgz"), "oci://"+host+"/docker-hosted/charts", "--plain-http")
		os.MkdirAll(filepath.Join(c.Dir, "work", "oci"), 0o750)
		must("pull", "oci://"+host+"/docker-hosted/charts/e2e-app", "--version", "1.0.0", "--plain-http", "--destination", "oci")
	})
}
