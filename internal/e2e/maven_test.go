//go:build e2e

package e2e

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsg/internal/e2e/harness"
)

// outbound points the gateway's outbound settings at the developer's proxy
// (HTTPS_PROXY / NO_PROXY), keeping loopback direct.
func (e *env) outbound(t *testing.T) {
	t.Helper()
	noProxy := []string{"127.0.0.1", "localhost"}
	for _, h := range strings.Split(os.Getenv("NO_PROXY"), ",") {
		if h = strings.TrimSpace(h); h != "" && h != "*" {
			noProxy = append(noProxy, h)
		}
	}
	e.Must(t, 200, "PUT", "/api/v1/settings/outbound", map[string]any{"proxy_url": os.Getenv("HTTPS_PROXY"), "no_proxy": noProxy})
}

// mavenTools adds maven-tools (a proxy of the public Maven Central, for
// mvn's own plugins) as the last member of maven-group.
func (e *env) mavenTools(t *testing.T) {
	t.Helper()
	e.outbound(t)
	e.Repo(t, map[string]any{"name": "maven-tools", "format": "maven", "type": "proxy",
		"proxy": map[string]any{"url": "https://repo.maven.apache.org/maven2/"}})
	e.Must(t, 200, "PUT", "/api/v1/repositories/maven-group", map[string]any{"name": "maven-group", "format": "maven", "type": "group",
		"members": []string{"maven-hosted", "maven-proxy", "maven-tools"}})
}

// mvn is a Maven client: settings.xml with the group as the mirror of
// everything, and its own local repository.
type mvn struct {
	*harness.Clients
	settings string
}

func (e *env) mvn(t *testing.T, name, user, pass string) *mvn {
	t.Helper()
	harness.Need(t, "mvn", "java")
	c := e.Clients(t, name, user, pass)
	s := c.WriteFile("settings.xml", fmt.Sprintf(`<settings>
  <localRepository>%s</localRepository>
  <mirrors><mirror><id>rsg</id><mirrorOf>*</mirrorOf><url>%s</url></mirror></mirrors>
  <servers><server><id>rsg</id><username>%s</username><password>%s</password></server></servers>
</settings>`, filepath.Join(c.Dir, "m2"), c.RepoURL("maven-group"), user, pass))
	return &mvn{Clients: c, settings: s}
}

// project writes a one-class project (or a consumer with deps) to dir.
func (m *mvn) project(dir, artifact, version, deployTo string, deps ...string) {
	var d strings.Builder
	for _, dep := range deps {
		p := strings.Split(dep, ":")
		fmt.Fprintf(&d, "<dependency><groupId>%s</groupId><artifactId>%s</artifactId><version>%s</version></dependency>", p[0], p[1], p[2])
	}
	m.WriteFile(filepath.Join("work", dir, "pom.xml"), fmt.Sprintf(`<project xmlns="http://maven.apache.org/POM/4.0.0">
  <modelVersion>4.0.0</modelVersion>
  <groupId>com.example.e2e</groupId><artifactId>%s</artifactId><version>%s</version>
  <properties><maven.compiler.release>17</maven.compiler.release><project.build.sourceEncoding>UTF-8</project.build.sourceEncoding></properties>
  <dependencies>%s</dependencies>
  <distributionManagement><repository><id>rsg</id><url>%s</url></repository><snapshotRepository><id>rsg</id><url>%s</url></snapshotRepository></distributionManagement>
</project>`, artifact, version, d.String(), m.RepoURL(deployTo), m.RepoURL(deployTo)))
	m.WriteFile(filepath.Join("work", dir, "src/main/java/e2e/Lib.java"), "package e2e;\npublic class Lib { public static String v() { return \""+version+"\"; } }\n")
}

func (m *mvn) run(dir string, args ...string) harness.Result {
	return m.Run(dir, nil, "mvn", append([]string{"-B", "-ntp", "-s", m.settings, "-Dmaven.test.skip=true"}, args...)...)
}

// freshLocal empties the local repository (a new build agent).
func (m *mvn) freshLocal() { os.RemoveAll(filepath.Join(m.Dir, "m2")) }

func TestMaven(t *testing.T) {
	harness.Need(t, "mvn", "java")
	e := newEnv(t, "maven")
	e.rebuildChangesNothing(t, "maven-origin", "maven-hosted", "maven-snap")
	e.mavenTools(t)
	e.Repo(t, map[string]any{"name": "maven-snap", "format": "maven", "type": "hosted", "hosted": map[string]any{"write_policy": "allow_once", "version_policy": "snapshot"}})
	_, tok := e.Token(t, "ci")
	m := e.mvn(t, "dev", "admin", tok)
	up := e.up["maven"]

	// The upstream (maven-origin) gets lib 1.0 (critical CVE), lib 1.1 and evil 1.0 (malicious).
	for _, v := range []string{"lib:1.0", "lib:1.1", "evil:1.0"} {
		a, ver, _ := strings.Cut(v, ":")
		dir := "origin-" + a + "-" + ver
		m.project(dir, a, ver, "maven-origin")
		if r := m.run(dir, "deploy"); !r.OK() {
			t.Fatalf("publish %s to the origin:\n%s", v, tail(r.Output))
		}
	}

	t.Run("D1 deploy a release and snapshots", func(t *testing.T) {
		m.project("app", "app", "1.0", "maven-hosted")
		if r := m.run("app", "deploy"); !r.OK() {
			t.Fatalf("deploy:\n%s", tail(r.Output))
		}
		jar := "/repo/maven-hosted/com/example/e2e/app/1.0/app-1.0.jar"
		code, first := e.Get(t, jar)
		if code != 200 {
			t.Fatalf("deployed jar: %d", code)
		}
		if c, _ := e.Get(t, jar+".sha1"); c != 200 {
			t.Errorf("checksum: %d", c)
		}
		if c, b := e.Get(t, "/repo/maven-hosted/com/example/e2e/app/maven-metadata.xml"); c != 200 || !strings.Contains(string(b), "<version>1.0</version>") {
			t.Errorf("metadata: %d %s", c, b)
		}
		// Redeploying the release is refused and changes nothing.
		m.WriteFile("work/app/src/main/java/e2e/Lib.java", "package e2e;\npublic class Lib { public static int changed = 1; }\n")
		if r := m.run("app", "deploy"); r.OK() {
			t.Error("a release was redeployed under allow_once")
		}
		if _, now := e.Get(t, jar); harness.SHA256(now) != harness.SHA256(first) {
			t.Error("the stored release changed")
		}
		// Snapshots deploy again: unique snapshots write new paths (spec 034).
		m.project("snap", "app", "1.1-SNAPSHOT", "maven-hosted")
		for i := range 2 {
			if r := m.run("snap", "deploy"); !r.OK() {
				t.Fatalf("snapshot deploy %d:\n%s", i, tail(r.Output))
			}
		}
		// A release to a snapshot-only repository is refused.
		m.project("rel-to-snap", "app", "2.0", "maven-snap")
		if r := m.run("rel-to-snap", "deploy"); r.OK() {
			t.Error("a release went to a snapshot repository")
		}
		// A wrong password writes nothing.
		bad := e.mvn(t, "bad", "admin", "wrong-password")
		bad.project("bad", "app", "3.0", "maven-hosted")
		if r := bad.run("bad", "deploy"); r.OK() || !strings.Contains(r.Output, "401") {
			t.Errorf("deploy with a wrong password: ok=%v\n%s", r.OK(), tail(r.Output))
		}
		if c, _ := e.Get(t, "/repo/maven-hosted/com/example/e2e/app/3.0/app-3.0.jar"); c != 404 {
			t.Errorf("unauthorized deploy stored: %d", c)
		}
	})

	t.Run("D2 build through the group", func(t *testing.T) {
		m.project("consumer", "consumer", "1.0", "maven-hosted", "com.example.e2e:lib:1.1")
		m.freshLocal()
		if r := m.run("consumer", "package"); !r.OK() {
			t.Fatalf("build:\n%s", tail(r.Output))
		}
		jar := "/com/example/e2e/lib/1.1/lib-1.1.jar"
		if n := up.Hits(jar); n != 1 {
			t.Errorf("upstream requests for the jar: %d, want 1", n)
		}
		m.freshLocal()
		if r := m.run("consumer", "package"); !r.OK() {
			t.Fatalf("second build:\n%s", tail(r.Output))
		}
		if n := up.Hits(jar); n != 1 {
			t.Errorf("a second build went upstream: %d requests", n)
		}

		// A malicious dependency fails the build with the policy reason.
		m.project("evil", "consumer-evil", "1.0", "maven-hosted", "com.example.e2e:evil:1.0")
		if r := m.run("evil", "package"); r.OK() {
			t.Error("a build with a malicious dependency passed")
		}
		if n := e.QueryInt(`SELECT count(*) FROM audit_log WHERE action = 'policy.block' AND target_id LIKE '%evil%'`); n == 0 {
			t.Error("the malicious download was not audited as blocked")
		}

		// A CRITICAL rule blocks lib 1.0; an exception lets it through.
		rule := e.Must(t, 201, "POST", "/api/v1/policy/rules", map[string]any{"name": "no-critical", "min_severity": "CRITICAL", "action": "block", "enabled": true})
		m.project("old", "consumer-old", "1.0", "maven-hosted", "com.example.e2e:lib:1.0")
		if r := m.run("old", "package"); r.OK() {
			t.Error("a build with a CRITICAL dependency passed the rule")
		}
		e.Must(t, 201, "POST", "/api/v1/policy/exceptions", map[string]any{"format": "maven", "package": "com.example.e2e:lib", "versions": "1.0", "advisory_id": "CVE-E2E-MVN", "reason": "e2e"})
		if r := m.run("old", "package"); !r.OK() {
			t.Errorf("the exception did not let lib 1.0 through:\n%s", tail(r.Output))
		}
		e.Must(t, 204, "DELETE", fmt.Sprintf("/api/v1/policy/rules/%v", rule["id"]), nil)

		// The group's metadata merges hosted and proxy versions.
		m.project("lib2", "lib", "2.0", "maven-hosted")
		if r := m.run("lib2", "deploy"); !r.OK() {
			t.Fatalf("deploy lib 2.0:\n%s", tail(r.Output))
		}
		_, meta := e.Get(t, "/repo/maven-group/com/example/e2e/lib/maven-metadata.xml")
		for _, v := range []string{"1.1", "2.0"} {
			if !strings.Contains(string(meta), "<version>"+v+"</version>") {
				t.Errorf("merged metadata lacks %s:\n%s", v, meta)
			}
		}

		// A missing dependency fails cleanly and is negative-cached.
		m.project("missing", "consumer-missing", "1.0", "maven-hosted", "com.example.e2e:nothing:1.0")
		for range 2 {
			m.freshLocal()
			if r := m.run("missing", "package"); r.OK() {
				t.Fatal("a missing dependency resolved")
			}
		}
		if n := up.Hits("/com/example/e2e/nothing/1.0/nothing-1.0.pom"); n != 1 {
			t.Errorf("upstream requests for the missing pom: %d, want 1", n)
		}
	})

	if res, _ := e.Do(t, "GET", "/repo/maven-group/com/example/e2e/lib/1.1/lib-1.1.jar", nil); res.StatusCode != http.StatusOK {
		t.Errorf("final read: %d", res.StatusCode)
	}
}

// tail keeps the end of a long client log.
func tail(s string) string {
	if len(s) > 4000 {
		return "…" + s[len(s)-4000:]
	}
	return s
}
