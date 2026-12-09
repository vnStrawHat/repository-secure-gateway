//go:build e2e

package e2e

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rsg/internal/e2e/harness"
)

// wslc runs the container client with the user's own environment: its
// state lives in its own storage, outside the project.
func wslc(t *testing.T, dir string, args ...string) harness.Result {
	t.Helper()
	cmd := exec.Command("wslc", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if ee, ok := err.(*exec.ExitError); ok {
		out = append(out, ee.Stderr...)
		return harness.Result{Code: ee.ExitCode(), Output: string(out)}
	}
	if err != nil {
		return harness.Result{Code: -1, Output: err.Error()}
	}
	return harness.Result{Output: string(out)}
}

// image builds a one-file image from scratch tagged ref.
func image(t *testing.T, dir, ref, content string) {
	t.Helper()
	os.MkdirAll(dir, 0o750)
	os.WriteFile(filepath.Join(dir, "hello.txt"), []byte(content), 0o640)
	os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM scratch\nCOPY hello.txt /hello.txt\n"), 0o640)
	if r := wslc(t, dir, "build", "-t", ref, "."); !r.OK() {
		t.Fatalf("wslc build:\n%s", tail(r.Output))
	}
}

// digest is the manifest digest the gateway serves for repo/name:tag.
func (e *env) digest(t *testing.T, repo, name, tag string) string {
	t.Helper()
	_, b := e.Get(t, "/auth/token?service=rsg&scope=repository:"+repo+"/"+name+":pull")
	var tok struct{ Token string }
	json.Unmarshal(b, &tok)
	res, _ := e.As("", "").Do(t, "HEAD", "/v2/"+repo+"/"+name+"/manifests/"+tag, nil, "Authorization", "Bearer "+tok.Token,
		"Accept", "application/vnd.docker.distribution.manifest.v2+json, application/vnd.oci.image.manifest.v1+json")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("HEAD %s/%s:%s: %d", repo, name, tag, res.StatusCode)
	}
	return res.Header.Get("Docker-Content-Digest")
}

func TestDocker(t *testing.T) {
	harness.Need(t, "wslc")
	e := newEnv(t, "docker")
	_, tok := e.Token(t, "ci")
	if r := wslc(t, e.Dir, "login", e.Host, "-u", "admin", "-p", tok); !r.OK() {
		t.Fatalf("wslc login:\n%s", r.Output)
	}
	t.Cleanup(func() { wslc(t, e.Dir, "logout", e.Host) })
	up := e.up["docker"]
	ref := func(repo, name string) string { return e.Host + "/" + repo + "/" + name }
	rmi := func(refs ...string) { wslc(t, e.Dir, append([]string{"rmi", "-f"}, refs...)...) }
	// Every image of this gateway goes, digest pulls (untagged) included:
	// the client's store is outside the project.
	t.Cleanup(func() {
		var ids []string
		for _, l := range strings.Split(wslc(t, e.Dir, "images").Output, "\n") {
			if f := strings.Fields(l); len(f) >= 3 && strings.HasPrefix(f[0], e.Host+"/") {
				ids = append(ids, f[2])
			}
		}
		if len(ids) > 0 {
			rmi(ids...)
		}
	})

	t.Run("D6 push, then pull through the group", func(t *testing.T) {
		app := ref("docker-hosted", "e2e/app:1")
		image(t, filepath.Join(e.Dir, "img-app"), app, "app v1\n")
		if r := wslc(t, e.Dir, "push", app); !r.OK() {
			t.Fatalf("push:\n%s", tail(r.Output))
		}
		first := e.digest(t, "docker-hosted", "e2e/app", "1")
		rmi(app)
		pulled := ref("docker-group", "e2e/app:1")
		if r := wslc(t, e.Dir, "pull", pulled); !r.OK() {
			t.Fatalf("pull through the group:\n%s", tail(r.Output))
		}
		// The same digest again is accepted; another digest under the tag is not.
		image(t, filepath.Join(e.Dir, "img-app"), app, "app v1\n")
		if r := wslc(t, e.Dir, "push", app); !r.OK() {
			t.Errorf("re-push of the same image:\n%s", tail(r.Output))
		}
		image(t, filepath.Join(e.Dir, "img-app2"), app, "app v2\n")
		if r := wslc(t, e.Dir, "push", app); r.OK() {
			t.Error("a tag was moved to another digest under allow_once")
		}
		if now := e.digest(t, "docker-hosted", "e2e/app", "1"); now != first {
			t.Errorf("the tag moved: %s → %s", first, now)
		}
		if r := wslc(t, e.Dir, "pull", e.Host+"/docker-group/e2e/app@"+first); !r.OK() {
			t.Errorf("pull by digest:\n%s", tail(r.Output))
		}
	})

	t.Run("D6 pull through the proxy", func(t *testing.T) {
		base := ref("docker-origin", "e2e/base:1")
		image(t, filepath.Join(e.Dir, "img-base"), base, "base\n")
		if r := wslc(t, e.Dir, "push", base); !r.OK() {
			t.Fatalf("push to the origin:\n%s", tail(r.Output))
		}
		// The proxy's upstream is a registry root, so the origin's
		// repository name is part of the image name.
		for _, via := range []string{"docker-proxy", "docker-group"} {
			p := ref(via, "docker-origin/e2e/base:1")
			if r := wslc(t, e.Dir, "pull", p); !r.OK() {
				t.Fatalf("pull %s:\n%s", p, tail(r.Output))
			}
			rmi(p)
		}
		if n := up.Count("/manifests/1"); n < 1 || n > 2 {
			t.Errorf("upstream manifest requests: %d", n)
		}
	})

	t.Run("D6 a corrupted upstream layer is not cached", func(t *testing.T) {
		base := ref("docker-origin", "e2e/base:2")
		image(t, filepath.Join(e.Dir, "img-base2"), base, "base two\n")
		if r := wslc(t, e.Dir, "push", base); !r.OK() {
			t.Fatalf("push to the origin:\n%s", tail(r.Output))
		}
		p := ref("docker-proxy", "docker-origin/e2e/base:2")
		rmi(base) // the layers must come from the gateway, not the local store
		t.Cleanup(func() { rmi(p) })
		up.Set("/blobs/", harness.Fault{Corrupt: true})
		if r := wslc(t, e.Dir, "pull", p); r.OK() {
			t.Error("a pull with a corrupted upstream layer passed")
		}
		if up.Count("/blobs/") == 0 {
			t.Fatal("no layer was fetched from the upstream")
		}
		up.Clear()
		rmi(p)
		if r := wslc(t, e.Dir, "pull", p); !r.OK() {
			t.Errorf("after a corrupted upstream layer, the next pull fails:\n%s", tail(r.Output))
		}
	})

	t.Run("D6 a whitelist also holds for pulls by digest", func(t *testing.T) {
		other := ref("docker-hosted", "e2e/other:1")
		image(t, filepath.Join(e.Dir, "img-other"), other, "other\n")
		if r := wslc(t, e.Dir, "push", other); !r.OK() {
			t.Fatalf("push:\n%s", tail(r.Output))
		}
		otherDigest, appDigest := e.digest(t, "docker-hosted", "e2e/other", "1"), e.digest(t, "docker-hosted", "e2e/app", "1")
		rmi(other)
		e.Must(t, 200, "PUT", "/api/v1/repositories/docker-hosted/whitelist", map[string]any{"enabled": true,
			"entries": []map[string]string{{"package": "e2e/app", "versions": "1"}}})
		t.Cleanup(func() {
			e.Must(t, 200, "PUT", "/api/v1/repositories/docker-hosted/whitelist", map[string]any{"enabled": false, "entries": []any{}})
		})
		if r := wslc(t, e.Dir, "pull", e.Host+"/docker-hosted/e2e/app@"+appDigest); !r.OK() {
			t.Errorf("pull of a listed tag by digest:\n%s", tail(r.Output))
		}
		if r := wslc(t, e.Dir, "pull", other); r.OK() {
			t.Error("a tag outside the whitelist was pulled")
		}
		if r := wslc(t, e.Dir, "pull", e.Host+"/docker-hosted/e2e/other@"+otherDigest); r.OK() {
			t.Error("an image outside the whitelist was pulled by digest (spec 034)")
		}
	})

	t.Run("D6 scan state without a scanner database", func(t *testing.T) {
		m := e.Must(t, 200, "GET", "/api/v1/repositories/docker-hosted/image-scans?image=e2e/app&ref=1", nil)
		imgs, _ := m["images"].([]any)
		if len(imgs) != 1 {
			t.Fatalf("scan report: %v", m)
		}
		st := imgs[0].(map[string]any)["status"]
		if os.Getenv("E2E_TRIVY") == "" {
			if st != "pending" && st != "failed" && st != "no-data" {
				t.Errorf("scan status without a scanner: %v", st)
			}
			t.Log("SKIP: a real image scan needs E2E_TRIVY and a scanner database")
		}
		if strings.Contains(e.Log(), "panic") {
			t.Error("the gateway log has a panic")
		}
	})

	t.Run("O6 cleanup of old tags", func(t *testing.T) { // spec 036
		for _, tag := range []string{"1", "2", "latest"} {
			r := ref("docker-hosted", "e2e/clean:"+tag)
			image(t, filepath.Join(e.Dir, "img-clean-"+tag), r, "clean "+tag+"\n")
			if res := wslc(t, e.Dir, "push", r); !res.OK() {
				t.Fatalf("push %s:\n%s", tag, tail(res.Output))
			}
			rmi(r)
			time.Sleep(10 * time.Millisecond) // distinct stored times: retain counts by them
		}
		e.Must(t, 201, "POST", "/api/v1/cleanup-policies", map[string]any{"name": "e2e-tags", "format": "docker",
			"retain": 1, "keep_regex": "/manifests/latest$", "path_regex": "^/e2e/clean/", "repositories": []string{"docker-hosted"}})
		e.runTask(t, "cleanup")
		for _, tag := range []string{"1", "2"} {
			if r := wslc(t, e.Dir, "pull", ref("docker-group", "e2e/clean:"+tag)); r.OK() {
				t.Errorf("tag %s was pulled after cleanup", tag)
			}
		}
		if r := wslc(t, e.Dir, "pull", ref("docker-group", "e2e/clean:latest")); !r.OK() {
			t.Errorf("the kept tag:\n%s", tail(r.Output))
		}
		if r := wslc(t, e.Dir, "pull", ref("docker-group", "e2e/app:1")); !r.OK() {
			t.Errorf("another image:\n%s", tail(r.Output))
		}
	})
}
