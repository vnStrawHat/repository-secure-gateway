//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"rsg/internal/e2e/harness"
)

// npmc is an npm client with its own userconfig, global config and cache.
type npmc struct {
	*harness.Clients
	env []string
}

func (e *env) npm(t *testing.T, name, user, token string) *npmc {
	t.Helper()
	harness.Need(t, "npm", "node")
	c := e.Clients(t, name, user, token)
	var rc strings.Builder
	fmt.Fprintf(&rc, "registry=%s\n", c.RepoURL("npm-group"))
	for _, r := range []string{"npm-group", "npm-hosted", "npm-origin", "npm-proxy"} {
		fmt.Fprintf(&rc, "//%s/repo/%s/:_authToken=%s\n", e.Host, r, token)
	}
	userrc := c.WriteFile(".npmrc", rc.String())
	global := c.WriteFile("global-npmrc", "")
	return &npmc{Clients: c, env: []string{"npm_config_userconfig=" + userrc, "npm_config_globalconfig=" + global,
		"npm_config_cache=" + filepath.Join(c.Dir, "npm-cache"), "npm_config_update_notifier=false",
		"npm_config_audit=false", "npm_config_fund=false", "npm_config_loglevel=warn", "npm_config_fetch_retries=0"}}
}

func (n *npmc) run(dir string, args ...string) harness.Result {
	return n.Run(dir, n.env, "npm", args...)
}

// pkg writes a package.json (and an index.js) into dir.
func (n *npmc) pkg(dir, name, version string, deps map[string]string) {
	b, _ := json.Marshal(map[string]any{"name": name, "version": version, "main": "index.js", "license": "MIT", "dependencies": deps})
	n.WriteFile(filepath.Join("work", dir, "package.json"), string(b))
	n.WriteFile(filepath.Join("work", dir, "index.js"), "module.exports = "+fmt.Sprintf("%q", name+"@"+version)+";\n")
}

// installed is the version npm put in node_modules for name (or "").
func (n *npmc) installed(dir, name string) string {
	b, err := os.ReadFile(filepath.Join(n.Dir, "work", dir, "node_modules", name, "package.json"))
	if err != nil {
		return ""
	}
	var p struct{ Version string }
	json.Unmarshal(b, &p)
	return p.Version
}

func (n *npmc) clean(dir string) {
	os.RemoveAll(filepath.Join(n.Dir, "work", dir, "node_modules"))
	os.Remove(filepath.Join(n.Dir, "work", dir, "package-lock.json"))
	os.RemoveAll(filepath.Join(n.Dir, "npm-cache"))
}

func TestNpm(t *testing.T) {
	harness.Need(t, "npm", "node")
	e := newEnv(t, "npm")
	e.rebuildChangesNothing(t, "npm-origin", "npm-hosted")
	_, tok := e.Token(t, "ci")
	n := e.npm(t, "dev", "admin", tok)
	up := e.up["npm"]

	// Upstream content: lib 1.0.0 (critical CVE) and 1.1.0; evil 1.0.0 and
	// 1.0.1 (malicious, and latest); a scoped package.
	for _, p := range []struct{ name, version string }{
		{"e2e-lib", "1.0.0"}, {"e2e-lib", "1.1.0"}, {"e2e-evil", "1.0.0"}, {"e2e-evil", "1.0.1"}, {"@e2e/util", "1.0.0"},
	} {
		dir := "origin-" + strings.NewReplacer("@", "", "/", "-").Replace(p.name) + "-" + p.version
		n.pkg(dir, p.name, p.version, nil)
		if r := n.run(dir, "publish", "--registry", n.RepoURL("npm-origin"), "--access", "public"); !r.OK() {
			t.Fatalf("publish %s@%s to the origin:\n%s", p.name, p.version, tail(r.Output))
		}
	}

	t.Run("D3 publish to hosted", func(t *testing.T) {
		n.pkg("mine", "e2e-mine", "1.0.0", nil)
		if r := n.run("mine", "publish", "--registry", n.RepoURL("npm-hosted")); !r.OK() {
			t.Fatalf("publish:\n%s", tail(r.Output))
		}
		if r := n.run("mine", "publish", "--registry", n.RepoURL("npm-hosted")); r.OK() {
			t.Error("the same version was published twice under allow_once")
		}
		n.pkg("scoped", "@e2e/mine", "1.0.0", nil)
		if r := n.run("scoped", "publish", "--registry", n.RepoURL("npm-hosted"), "--access", "public"); !r.OK() {
			t.Fatalf("scoped publish:\n%s", tail(r.Output))
		}
	})

	t.Run("D3 install through the group", func(t *testing.T) {
		n.pkg("app", "app", "1.0.0", map[string]string{"e2e-lib": "^1.0.0", "@e2e/util": "1.0.0", "e2e-mine": "1.0.0", "@e2e/mine": "1.0.0"})
		n.clean("app")
		if r := n.run("app", "install"); !r.OK() {
			t.Fatalf("install:\n%s", tail(r.Output))
		}
		for name, want := range map[string]string{"e2e-lib": "1.1.0", "@e2e/util": "1.0.0", "e2e-mine": "1.0.0", "@e2e/mine": "1.0.0"} {
			if got := n.installed("app", name); got != want {
				t.Errorf("%s: installed %q, want %s", name, got, want)
			}
		}
		lock, _ := os.ReadFile(filepath.Join(n.Dir, "work", "app", "package-lock.json"))
		if !strings.Contains(string(lock), e.Host+"/repo/npm-group/") {
			t.Errorf("the lockfile does not resolve through the gateway:\n%.600s", lock)
		}
		tarball := "/e2e-lib/-/e2e-lib-1.1.0.tgz"
		if n := up.Hits(tarball); n != 1 {
			t.Errorf("upstream tarball requests: %d, want 1", n)
		}
		n.clean("app")
		if r := n.run("app", "install"); !r.OK() {
			t.Fatalf("second install:\n%s", tail(r.Output))
		}
		if n := up.Hits(tarball); n != 1 {
			t.Errorf("a second install went upstream: %d", n)
		}
	})

	t.Run("D3 a malicious latest is skipped", func(t *testing.T) {
		n.pkg("ranged", "ranged", "1.0.0", map[string]string{"e2e-evil": "^1.0.0"})
		n.clean("ranged")
		if r := n.run("ranged", "install"); !r.OK() || n.installed("ranged", "e2e-evil") != "1.0.0" {
			t.Errorf("^1.0.0 with a malicious 1.0.1: installed %q\n%s", n.installed("ranged", "e2e-evil"), tail(r.Output))
		}
		n.pkg("bare", "bare", "1.0.0", nil)
		n.clean("bare")
		if r := n.run("bare", "install", "e2e-evil"); !r.OK() || n.installed("bare", "e2e-evil") != "1.0.0" {
			t.Errorf("npm install e2e-evil (latest is malicious): installed %q\n%s", n.installed("bare", "e2e-evil"), tail(r.Output))
		}
		_, pk := e.Get(t, "/repo/npm-group/e2e-evil")
		if strings.Contains(string(pk), `"1.0.1"`) {
			t.Errorf("the packument still lists the malicious version:\n%.400s", pk)
		}
	})

	t.Run("D3 npm ci with a lockfile pinned to a blocked version", func(t *testing.T) {
		// The gateway filters the blocked version out of every packument, so
		// the integrity comes from packing the published sources again.
		r := n.run("origin-e2e-evil-1.0.1", "pack", "--dry-run", "--json")
		var packed []struct{ Integrity string }
		json.Unmarshal([]byte(r.Output[strings.Index(r.Output, "["):]), &packed)
		if len(packed) != 1 || packed[0].Integrity == "" {
			t.Fatalf("npm pack:\n%s", tail(r.Output))
		}
		integrity := packed[0].Integrity
		n.pkg("pinned", "pinned", "1.0.0", map[string]string{"e2e-evil": "1.0.1"})
		lock := fmt.Sprintf(`{"name":"pinned","version":"1.0.0","lockfileVersion":3,"requires":true,"packages":{
 "":{"name":"pinned","version":"1.0.0","dependencies":{"e2e-evil":"1.0.1"}},
 "node_modules/e2e-evil":{"version":"1.0.1","resolved":"%se2e-evil/-/e2e-evil-1.0.1.tgz","integrity":%q,"license":"MIT"}}}`,
			n.RepoURL("npm-group"), integrity)
		n.clean("pinned")
		n.WriteFile("work/pinned/package-lock.json", lock)
		r = n.run("pinned", "ci")
		if r.OK() || n.installed("pinned", "e2e-evil") != "" {
			t.Errorf("npm ci installed a blocked version:\n%s", tail(r.Output))
		}
		if !strings.Contains(r.Output, "403") {
			t.Errorf("npm ci did not report the 403 (exit %d):\n%s", r.Code, tail(r.Output))
		}
	})

	t.Run("D3 a corrupted upstream tarball is not cached", func(t *testing.T) {
		n.pkg("origin-fresh", "e2e-fresh", "1.0.0", nil)
		if r := n.run("origin-fresh", "publish", "--registry", n.RepoURL("npm-origin")); !r.OK() {
			t.Fatalf("publish:\n%s", tail(r.Output))
		}
		up.Set("/e2e-fresh/-/", harness.Fault{Corrupt: true})
		n.pkg("fresh", "fresh", "1.0.0", map[string]string{"e2e-fresh": "1.0.0"})
		n.clean("fresh")
		first := n.run("fresh", "install")
		up.Clear()
		n.clean("fresh")
		if r := n.run("fresh", "install"); !r.OK() || n.installed("fresh", "e2e-fresh") != "1.0.0" {
			t.Errorf("after a corrupted upstream tarball (first install ok=%v), the next install fails: the cache is poisoned\n%s", first.OK(), tail(r.Output))
		}
	})

	t.Run("D3 registry commands", func(t *testing.T) { // spec 035
		hosted := n.RepoURL("npm-hosted")
		ok := func(dir string, args ...string) string {
			t.Helper()
			r := n.run(dir, append(args, "--registry", hosted)...)
			if !r.OK() {
				t.Fatalf("npm %s:\n%s", strings.Join(args, " "), tail(r.Output))
			}
			return r.Output
		}
		for _, v := range []string{"1.0.0", "1.1.0", "1.2.0"} {
			n.pkg("cmd-"+v, "e2e-cmd", v, nil)
			ok("cmd-"+v, "publish")
		}
		ok("", "dist-tag", "add", "e2e-cmd@1.0.0", "stable")
		if out := ok("", "dist-tag", "ls", "e2e-cmd"); !strings.Contains(out, "stable: 1.0.0") || !strings.Contains(out, "latest: 1.2.0") {
			t.Errorf("dist-tag ls:\n%s", out)
		}
		ok("", "dist-tag", "rm", "e2e-cmd", "stable")
		ok("", "deprecate", "e2e-cmd@1.0.0", "use-1.1") // no space: npm.cmd goes through cmd.exe
		if out := ok("", "view", "e2e-cmd@1.0.0", "deprecated"); !strings.Contains(out, "use-1.1") {
			t.Errorf("deprecated: %q", out)
		}
		ok("", "unpublish", "e2e-cmd@1.2.0")
		if out := ok("", "view", "e2e-cmd", "versions", "--json"); !strings.Contains(out, "1.1.0") || strings.Contains(out, "1.2.0") {
			t.Errorf("versions after unpublish: %s", out)
		}
		if out := ok("", "view", "e2e-cmd", "dist-tags.latest"); strings.TrimSpace(out) != "1.1.0" {
			t.Errorf("latest after unpublishing it: %q", out)
		}
		ok("", "unpublish", "e2e-cmd", "--force")
		if r := n.run("", "view", "e2e-cmd", "--registry", hosted); r.OK() {
			t.Errorf("the package is still there after unpublish --force:\n%s", tail(r.Output))
		}
		if out := ok("", "search", "e2e-mine"); !strings.Contains(out, "e2e-mine") {
			t.Errorf("search:\n%s", out)
		}
		ok("", "ping")

		// login: the client's prompts cannot be fed from a pipe on Windows, so
		// the request npm sends is made here; the real client then uses the
		// token and logs out with it.
		body := `{"_id":"org.couchdb.user:admin","name":"admin","password":` + strconv.Quote(e.Password) + `,"type":"user","roles":[]}`
		req, _ := http.NewRequest("PUT", hosted+"-/user/org.couchdb.user:admin", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil || res.StatusCode != 201 {
			t.Fatalf("login request: %v %v", err, res)
		}
		var login struct{ Token string }
		json.NewDecoder(res.Body).Decode(&login)
		res.Body.Close()
		fresh := e.npm(t, "login", "admin", login.Token)
		if r := fresh.run("", "whoami", "--registry", hosted); !r.OK() || !strings.Contains(r.Output, "admin") {
			t.Fatalf("whoami with the login token:\n%s", tail(r.Output))
		}
		if r := fresh.run("", "logout", "--registry", hosted); !r.OK() {
			t.Fatalf("logout:\n%s", tail(r.Output))
		}
		if r := fresh.run("", "whoami", "--registry", hosted); r.OK() {
			t.Errorf("the token still works after logout:\n%s", tail(r.Output))
		}

		// audit from the gateway's intel: a lockfile with a version under CVE-E2E-NPM.
		lock := `{"name":"aud","version":"1.0.0","lockfileVersion":3,"requires":true,"packages":{"":{"name":"aud","version":"1.0.0","dependencies":{"e2e-lib":"1.0.0"}},` +
			`"node_modules/e2e-lib":{"version":"1.0.0","resolved":"` + n.RepoURL("npm-group") + `e2e-lib/-/e2e-lib-1.0.0.tgz"}}}`
		n.pkg("aud", "aud", "1.0.0", map[string]string{"e2e-lib": "1.0.0"})
		n.WriteFile(filepath.Join("work", "aud", "package-lock.json"), lock)
		r := n.run("aud", "audit", "--package-lock-only", "--json", "--audit-level=none")
		if !strings.Contains(r.Output, "CVE-E2E-NPM") || !strings.Contains(r.Output, `"critical"`) {
			t.Errorf("audit:\n%s", tail(r.Output))
		}
	})
}
