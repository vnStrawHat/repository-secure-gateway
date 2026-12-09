//go:build e2e

package e2e

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"rsg/internal/e2e/harness"
)

// eventually polls f until it returns "" or the timeout passes, and fails
// with f's last answer.
func eventually(t *testing.T, timeout time.Duration, f func() string) {
	t.Helper()
	var last string
	for end := time.Now().Add(timeout); time.Now().Before(end); time.Sleep(250 * time.Millisecond) {
		if last = f(); last == "" {
			return
		}
	}
	t.Fatal(last)
}

// registryToken asks /auth/token for a Docker bearer token.
func registryToken(t *testing.T, a *harness.API, scope string) (int, string) {
	t.Helper()
	code, b := a.Get(t, "/auth/token?service=rsg&scope="+scope)
	var tok struct{ Token string }
	json.Unmarshal(b, &tok)
	return code, tok.Token
}

func TestAccess(t *testing.T) {
	e := newEnv(t, "maven", "npm", "docker")
	jar := "/com/example/e2e/acc/1.0/acc-1.0.jar"
	if c := e.Put(t, "/repo/maven-hosted"+jar, []byte("acc")); c != 201 {
		t.Fatalf("deploy: %d", c)
	}

	t.Run("D7 a revoked token is refused at once", func(t *testing.T) {
		id, tok := e.Token(t, "ci")
		ci := e.As("admin", tok)
		if c, _ := ci.Get(t, "/repo/maven-group"+jar); c != 200 {
			t.Fatalf("with the token: %d", c)
		}
		_, dtok := registryToken(t, ci, "repository:docker-hosted/e2e/x:pull,push")
		bearer := e.As("", "")
		if c, _ := bearer.Get(t, "/v2/", "Authorization", "Bearer "+dtok); c != 200 {
			t.Fatalf("registry token before the revoke: %d", c)
		}
		e.Must(t, 204, "DELETE", "/api/v1/me/tokens/"+id, nil)
		if c, _ := ci.Get(t, "/repo/maven-group"+jar); c != 401 {
			t.Errorf("revoked token: %d, want 401", c)
		}
		if c, _ := registryToken(t, ci, "repository:docker-hosted/e2e/x:pull"); c != 401 {
			t.Errorf("registry token from a revoked token: %d, want 401", c)
		}
		if c, _ := bearer.Get(t, "/v2/", "Authorization", "Bearer "+dtok); c != 401 {
			t.Errorf("registry token issued before the revoke: %d, want 401", c)
		}
	})

	t.Run("D7 a read-only user resolves but cannot deploy", func(t *testing.T) {
		e.Must(t, 201, "POST", "/api/v1/roles", map[string]any{"name": "reader", "privileges": []string{"repo-all-read"}})
		ro := e.User(t, "reader", "reader")
		if c, _ := ro.Get(t, "/repo/maven-group"+jar); c != 200 {
			t.Errorf("read: %d", c)
		}
		if c := ro.Put(t, "/repo/maven-hosted/com/example/e2e/acc/2.0/acc-2.0.jar", []byte("x")); c != 403 {
			t.Errorf("deploy: %d, want 403", c)
		}
	})

	t.Run("D7 anonymous read on and off, per repository", func(t *testing.T) {
		anon := e.As("", "")
		setAnon := func(name string, on bool) {
			r := e.Must(t, 200, "GET", "/api/v1/repositories/"+name, nil)
			delete(r, "can_edit")
			r["anonymous"] = on
			e.Must(t, 200, "PUT", "/api/v1/repositories/"+name, r)
		}
		if c, _ := anon.Get(t, "/repo/maven-group"+jar); c != 401 {
			t.Errorf("anonymous off: %d, want 401", c)
		}
		setAnon("maven-group", true)
		if c, _ := anon.Get(t, "/repo/maven-group"+jar); c != 200 {
			t.Errorf("anonymous on: %d", c)
		}
		if c, _ := anon.Get(t, "/repo/maven-hosted"+jar); c != 401 {
			t.Errorf("anonymous on another repository: %d, want 401", c)
		}
		if c := anon.Put(t, "/repo/maven-hosted/com/example/e2e/acc/3.0/acc-3.0.jar", []byte("x")); c != 401 && c != 403 {
			t.Errorf("anonymous deploy: %d", c)
		}
		setAnon("maven-group", false)
		if c, _ := anon.Get(t, "/repo/maven-group"+jar); c != 401 {
			t.Errorf("anonymous off again: %d, want 401", c)
		}
	})

	t.Run("O7 content scope", func(t *testing.T) {
		other := "/com/example/e2e/other/1.0/other-1.0.jar"
		e.Put(t, "/repo/maven-hosted"+other, []byte("other"))
		// A shared scope (spec 037) referenced by the privilege.
		e.Must(t, 201, "POST", "/api/v1/content-scopes", map[string]any{"name": "acc", "paths": []string{"/com/example/e2e/acc/**"}})
		e.Must(t, 201, "POST", "/api/v1/privileges", map[string]any{"name": "acc-only", "type": "repo", "repo": "maven-hosted", "format": "maven",
			"actions": []string{"browse", "read"}, "scopes": []string{"acc"}})
		e.Must(t, 201, "POST", "/api/v1/roles", map[string]any{"name": "acc-reader", "privileges": []string{"acc-only"}})
		u := e.User(t, "scoped", "acc-reader")
		if c, _ := u.Get(t, "/repo/maven-hosted"+jar); c != 200 {
			t.Errorf("in scope: %d", c)
		}
		if c, _ := u.Get(t, "/repo/maven-hosted"+other); c == 200 {
			t.Error("a scoped user downloaded a path outside the scope")
		}
		// Search and browse follow the scope too (spec 034).
		if _, b := u.Get(t, "/api/v1/search?q=other"); !strings.Contains(string(b), `"total":0`) {
			t.Errorf("a scoped user finds a package outside the scope: %s", b)
		}
		if _, b := e.Get(t, "/api/v1/search?q=other"); strings.Contains(string(b), `"total":0`) {
			t.Errorf("the administrator does not find it: %s", b)
		}
		if _, b := u.Get(t, "/api/v1/repositories/maven-hosted/tree?namespace=com.example.e2e"); strings.Contains(string(b), `"other"`) {
			t.Errorf("a scoped user browses a package outside the scope: %s", b)
		}
	})

	t.Run("O7 offline repository", func(t *testing.T) {
		e.Put(t, "/repo/maven-origin/com/example/e2e/up/1.0/up-1.0.jar", []byte("up"))
		e.Must(t, 200, "PUT", "/api/v1/repositories/maven-proxy/status", map[string]any{"status": "offline"})
		if c, _ := e.Get(t, "/repo/maven-proxy/com/example/e2e/up/1.0/up-1.0.jar"); c != 503 {
			t.Errorf("offline proxy: %d, want 503", c)
		}
		if c, _ := e.Get(t, "/repo/maven-group"+jar); c != 200 {
			t.Errorf("the group with an offline member: %d", c)
		}
		e.Must(t, 200, "PUT", "/api/v1/repositories/maven-proxy/status", map[string]any{"status": "active"})
		if c, _ := e.Get(t, "/repo/maven-group/com/example/e2e/up/1.0/up-1.0.jar"); c != 200 {
			t.Errorf("back online: %d", c)
		}
	})

	t.Run("O7 moving to another blob store keeps it readable", func(t *testing.T) {
		e.Must(t, 201, "POST", "/api/v1/blob-stores", map[string]any{"name": "second", "type": "file", "config": map[string]any{"path": filepath.Join(e.DataDir, "second")}})
		e.Must(t, 200, "POST", "/api/v1/repositories/maven-hosted/move", map[string]any{"blob_store": "second"})
		eventually(t, time.Minute, func() string {
			if c, b := e.Get(t, "/repo/maven-group"+jar); c != 200 || string(b) != "acc" {
				return fmt.Sprintf("during the move: %d %q", c, b)
			}
			m := e.Must(t, 200, "GET", "/api/v1/repositories/maven-hosted/move", nil)
			if m["moving"] == true || m["remaining_files"] != float64(0) {
				return fmt.Sprintf("move: %v", m)
			}
			return ""
		})
		if c, b := e.Get(t, "/repo/maven-group"+jar); c != 200 || string(b) != "acc" {
			t.Errorf("after the move: %d %q", c, b)
		}
	})

	t.Run("O1 renaming a repository is refused", func(t *testing.T) {
		m := e.Must(t, 200, "GET", "/api/v1/repositories/npm-hosted", nil)
		m["name"] = "npm-renamed"
		if res, _ := e.Do(t, "PUT", "/api/v1/repositories/npm-hosted", m); res.StatusCode < 400 || res.StatusCode >= 500 {
			t.Errorf("rename: %d", res.StatusCode)
		}
		if res, _ := e.Do(t, "GET", "/api/v1/repositories/npm-renamed", nil); res.StatusCode != 404 {
			t.Errorf("the renamed repository exists: %d", res.StatusCode)
		}
	})

	t.Run("O1 invalid repository definitions", func(t *testing.T) {
		for name, def := range map[string]map[string]any{
			"bad upstream URL":      {"name": "bad-url", "format": "maven", "type": "proxy", "proxy": map[string]any{"url": "ftp//nope"}},
			"member of another fmt": {"name": "bad-group", "format": "maven", "type": "group", "members": []string{"npm-hosted"}},
			"unknown member":        {"name": "bad-group2", "format": "maven", "type": "group", "members": []string{"nope"}},
		} {
			if res, b := e.Do(t, "POST", "/api/v1/repositories", def); res.StatusCode != 422 && res.StatusCode != 400 {
				t.Errorf("%s: %d %s", name, res.StatusCode, b)
			}
		}
		res, _ := e.Do(t, "DELETE", "/api/v1/repositories/maven-hosted", nil)
		if res.StatusCode == 204 {
			if c, _ := e.Get(t, "/repo/maven-group/com/example/e2e/up/1.0/up-1.0.jar"); c != 200 {
				t.Errorf("the group after its member was deleted: %d", c)
			}
		} else if res.StatusCode >= 500 {
			t.Errorf("deleting a group member: %d", res.StatusCode)
		}
	})
}

func TestOperations(t *testing.T) {
	e := newEnv(t, "maven")
	up := e.up["maven"]
	cached := "/com/example/e2e/cached/1.0/cached-1.0.jar"
	e.Put(t, "/repo/maven-origin"+cached, []byte("cached"))
	if c, _ := e.Get(t, "/repo/maven-group"+cached); c != 200 {
		t.Fatalf("first download: %d", c)
	}

	t.Run("O4 restart serves from cache", func(t *testing.T) {
		e.Restart()
		up.Reset()
		if c, b := e.Get(t, "/repo/maven-group"+cached); c != 200 || string(b) != "cached" {
			t.Errorf("after restart: %d %q", c, b)
		}
		if n := up.Hits(cached); n != 0 {
			t.Errorf("upstream requests after restart: %d, want 0", n)
		}
	})

	late := "/com/example/e2e/late/1.0/late-1.0.jar"
	t.Run("O5 a new malicious advisory blocks a cached version", func(t *testing.T) {
		if c := e.Put(t, "/repo/maven-hosted"+late, []byte("late")); c != 201 {
			t.Fatalf("deploy: %d", c)
		}
		if c, _ := e.Get(t, "/repo/maven-group"+late); c != 200 {
			t.Fatalf("before the advisory: %d", c)
		}
		recs := map[string]string{"MAL-E2E-LATE": osv("MAL-E2E-LATE", "Maven", "com.example.e2e:late", `"versions":["1.0"]`, "")}
		for k, v := range intel["Maven"] {
			recs[k] = v
		}
		e.ImportOSV(t, "Maven", recs)
		eventually(t, 60*time.Second, func() string {
			for _, r := range []string{"maven-hosted", "maven-group"} {
				if c, _ := e.Get(t, "/repo/"+r+late); c != 403 {
					return fmt.Sprintf("%s after the advisory: %d, want 403", r, c)
				}
			}
			return ""
		})
		eventually(t, 60*time.Second, func() string {
			_, b := e.Get(t, "/api/v1/malware-exposure")
			if !strings.Contains(string(b), `"name":"late"`) && !strings.Contains(string(b), "e2e:late") {
				return "malware exposure does not list late: " + string(b)
			}
			return ""
		})
		_, b := e.Get(t, "/api/v1/audit?action=policy.block")
		if !strings.Contains(string(b), "late") {
			t.Errorf("the block is not audited: %s", b)
		}
	})

	t.Run("O5 an exception with an expiry", func(t *testing.T) {
		exp := time.Now().Add(4 * time.Second).UTC().Format(time.RFC3339)
		e.Must(t, 201, "POST", "/api/v1/policy/exceptions", map[string]any{"format": "maven", "package": "com.example.e2e:late", "versions": "1.0", "reason": "e2e", "expires_at": exp})
		if c, _ := e.Get(t, "/repo/maven-group"+late); c != 200 {
			t.Errorf("with the exception: %d", c)
		}
		time.Sleep(5 * time.Second)
		eventually(t, 30*time.Second, func() string {
			if c, _ := e.Get(t, "/repo/maven-group"+late); c != 403 {
				return fmt.Sprintf("after the expiry: %d, want 403", c)
			}
			return ""
		})
	})

	t.Run("O9 webhook", func(t *testing.T) { // spec 038
		const secret = "e2e-webhook-secret-0123456789"
		var mu sync.Mutex
		var got []string
		recv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			mac := hmac.New(sha256.New, []byte(secret))
			mac.Write([]byte(r.Header.Get("X-Rsg-Timestamp") + "."))
			mac.Write(body)
			if r.Header.Get("X-Rsg-Signature") != "sha256="+hex.EncodeToString(mac.Sum(nil)) {
				w.WriteHeader(401)
				return
			}
			var ev struct {
				Event string
				Data  struct {
					TargetID string `json:"target_id"`
				}
			}
			json.Unmarshal(body, &ev)
			mu.Lock()
			got = append(got, ev.Event+" "+ev.Data.TargetID)
			mu.Unlock()
		}))
		defer recv.Close()
		e.Must(t, 201, "POST", "/api/v1/notification-channels", map[string]any{"name": "e2e-hook", "kind": "webhook", "enabled": true,
			"url": recv.URL + "/hook", "secret": secret, "events": []string{"content.upload", "policy.block"}})
		defer e.Must(t, 204, "DELETE", "/api/v1/notification-channels/e2e-hook", nil)

		if c := e.Put(t, "/repo/maven-hosted/com/example/e2e/hook/1.0/hook-1.0.jar", []byte("hook")); c != 201 {
			t.Fatalf("deploy: %d", c)
		}
		for range 3 { // a client retrying a blocked download: one notification
			if c, _ := e.Get(t, "/repo/maven-group"+late); c != 403 {
				t.Fatalf("blocked download: %d", c)
			}
		}
		eventually(t, 15*time.Second, func() string {
			mu.Lock()
			defer mu.Unlock()
			all := strings.Join(got, "; ")
			if strings.Contains(all, "content.upload maven-hosted/com/example/e2e/hook/1.0/hook-1.0.jar") && strings.Count(all, "policy.block") == 1 {
				return ""
			}
			return "webhook received: " + all
		})
	})

	t.Run("O6 cleanup keeps malicious components", func(t *testing.T) {
		old := "/com/example/e2e/old/1.0/old-1.0.jar"
		e.Put(t, "/repo/maven-hosted"+old, []byte("old"))
		oldMeta := "/com/example/e2e/old/maven-metadata.xml"
		e.Put(t, "/repo/maven-hosted"+oldMeta, []byte(`<metadata><groupId>com.example.e2e</groupId><artifactId>old</artifactId>`+
			`<versioning><latest>1.0</latest><release>1.0</release><versions><version>1.0</version></versions></versioning></metadata>`))
		e.Must(t, 201, "POST", "/api/v1/cleanup-policies", map[string]any{"name": "e2e-old", "format": "maven",
			"path_regex": "^/com/example/e2e/(old|late)/", "repositories": []string{"maven-hosted"}})
		_, prev := e.Get(t, "/api/v1/cleanup-policies/e2e-old/preview?repository=maven-hosted")
		if !strings.Contains(string(prev), "old") {
			t.Fatalf("preview: %s", prev)
		}
		e.runTask(t, "cleanup")
		if c, _ := e.Get(t, "/repo/maven-hosted"+old); c != 404 {
			t.Errorf("cleaned component: %d, want 404", c)
		}
		if c, _ := e.Get(t, "/repo/maven-hosted"+oldMeta); c != 404 { // the hosted index is rewritten (spec 034)
			t.Errorf("metadata of a removed artifact: %d, want 404", c)
		}
		if n := e.QueryInt(`SELECT count(*) FROM asset WHERE path = $1`, late); n != 1 {
			t.Errorf("the malicious component was removed (%d assets): it is evidence", n)
		}
		e.runTask(t, "blob-gc")
		if f := e.TmpFiles(); len(f) > 0 {
			t.Errorf("temp files left: %v", f)
		}
	})

	t.Run("O8 metrics and audit", func(t *testing.T) {
		// Counters start at zero after O4's restart: make one proxy miss.
		e.Put(t, "/repo/maven-origin/com/example/e2e/m8/1.0/m8-1.0.jar", []byte("m8"))
		if c, _ := e.Get(t, "/repo/maven-group/com/example/e2e/m8/1.0/m8-1.0.jar"); c != 200 {
			t.Fatalf("proxy miss: %d", c)
		}
		_, b := e.As("", "").Get(t, "/metrics")
		for _, m := range []string{"rsg_http_requests_total", "rsg_http_request_duration_seconds", "rsg_jobs_total", "rsg_proxy_cache_requests_total", "rsg_upstream_bytes_total", "rsg_policy_decisions_total", "rsg_intel_data_age_seconds", "process_resident_memory_bytes", "go_goroutines"} {
			if !strings.Contains(string(b), m) {
				t.Errorf("/metrics has no %s", m)
			}
		}
		_, a := e.Get(t, "/api/v1/audit?action=policy.exception.create")
		_, all := e.Get(t, "/api/v1/audit")
		if !strings.Contains(string(a)+string(all), `"actor":"admin"`) {
			t.Errorf("audit has no admin actions: %.400s", all)
		}
	})

	t.Run("F1 concurrent deploys of one path", func(t *testing.T) {
		const n = 12
		p := "/com/example/e2e/race/1.0/race-1.0.jar"
		codes := make([]int, n)
		var wg sync.WaitGroup
		for i := range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				codes[i] = e.Put(t, "/repo/maven-hosted"+p, []byte(fmt.Sprintf("writer %d", i)))
			}()
		}
		wg.Wait()
		winner := -1
		for i, c := range codes {
			switch {
			case c == 201 && winner == -1:
				winner = i
			case c == 201:
				t.Errorf("writers %d and %d both won", winner, i)
			case c >= 500:
				t.Errorf("writer %d: %d", i, c)
			}
		}
		if winner == -1 {
			t.Fatalf("no writer won: %v", codes)
		}
		if _, b := e.Get(t, "/repo/maven-hosted"+p); string(b) != fmt.Sprintf("writer %d", winner) {
			t.Errorf("stored %q, the winner was %d", b, winner)
		}
	})
}

// runTask runs a task now and waits for its job to succeed.
func (e *env) runTask(t *testing.T, name string) {
	t.Helper()
	m := e.Must(t, 202, "POST", "/api/v1/tasks/"+name+"/run", nil)
	id := fmt.Sprint(m["id"])
	eventually(t, 2*time.Minute, func() string {
		j := e.Must(t, 200, "GET", "/api/v1/jobs/"+id, nil)
		switch j["status"] {
		case "succeeded":
			return ""
		case "failed":
			t.Fatalf("task %s failed: %v", name, j)
		}
		return fmt.Sprintf("task %s: %v", name, j["status"])
	})
}

func TestConcurrentPublish(t *testing.T) {
	e := newEnv(t, "npm", "pypi")
	race := func(t *testing.T, n int, do func(i int) int) []int {
		codes := make([]int, n)
		var wg sync.WaitGroup
		for i := range n {
			wg.Add(1)
			go func() { defer wg.Done(); codes[i] = do(i) }()
		}
		wg.Wait()
		won := 0
		for i, c := range codes {
			if c >= 200 && c < 300 {
				won++
			} else if c >= 500 {
				t.Errorf("publisher %d: %d", i, c)
			}
		}
		if won != 1 {
			t.Errorf("%d publishers won, want 1: %v", won, codes)
		}
		return codes
	}

	t.Run("F1 one npm version", func(t *testing.T) {
		bodies := make([][]byte, 8)
		race(t, len(bodies), func(i int) int {
			doc, tgz := npmPublishDoc("e2e-race", "1.0.0", fmt.Sprintf("writer %d", i))
			bodies[i] = tgz
			res, _ := e.Do(t, "PUT", "/repo/npm-hosted/e2e-race", doc)
			return res.StatusCode
		})
		_, got := e.Get(t, "/repo/npm-hosted/e2e-race/-/e2e-race-1.0.0.tgz")
		ok := false
		for _, b := range bodies {
			ok = ok || bytes.Equal(b, got)
		}
		if !ok {
			t.Error("the stored tarball is none of the publishers'")
		}
	})

	t.Run("F1 one PyPI file", func(t *testing.T) {
		name, wheel := harness.Wheel("e2e-race", "1.0.0")
		race(t, 8, func(int) int {
			var buf bytes.Buffer
			mw := multipart.NewWriter(&buf)
			for k, v := range map[string]string{":action": "file_upload", "name": "e2e-race", "version": "1.0.0", "filetype": "bdist_wheel", "sha256_digest": harness.SHA256(wheel)} {
				mw.WriteField(k, v)
			}
			fw, _ := mw.CreateFormFile("content", name)
			fw.Write(wheel)
			mw.Close()
			res, _ := e.Do(t, "POST", "/repo/pypi-hosted/", buf.Bytes(), "Content-Type", mw.FormDataContentType())
			return res.StatusCode
		})
	})
}

// npmPublishDoc is the body of `npm publish` for one version whose
// package.json carries marker, and the tarball in it.
func npmPublishDoc(name, version, marker string) (map[string]any, []byte) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	pj := fmt.Sprintf(`{"name":%q,"version":%q,"description":%q}`, name, version, marker)
	tw.WriteHeader(&tar.Header{Name: "package/package.json", Mode: 0o644, Size: int64(len(pj))})
	tw.Write([]byte(pj))
	tw.Close()
	gz.Close()
	tgz := buf.Bytes()
	file := name + "-" + version + ".tgz"
	return map[string]any{
		"_id": name, "name": name, "dist-tags": map[string]string{"latest": version},
		"versions": map[string]any{version: map[string]any{"name": name, "version": version,
			"dist": map[string]any{"shasum": harness.SHA1(tgz), "tarball": "http://x/" + name + "/-/" + file}}},
		"_attachments": map[string]any{file: map[string]any{"content_type": "application/octet-stream", "data": base64.StdEncoding.EncodeToString(tgz), "length": len(tgz)}},
	}, tgz
}

func TestUpstreamRedirect(t *testing.T) {
	e := newEnv(t)
	var sawAuth string
	var mu sync.Mutex
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		sawAuth = r.Header.Get("Authorization")
		mu.Unlock()
		w.Write([]byte("moved content"))
	}))
	t.Cleanup(other.Close)
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusFound)
	}))
	t.Cleanup(first.Close)
	// httptest servers share 127.0.0.1; "localhost" makes the second a
	// different host for the client.
	other.URL = strings.Replace(other.URL, "127.0.0.1", "localhost", 1)
	e.Repo(t, map[string]any{"name": "redir", "format": "maven", "type": "proxy",
		"proxy": map[string]any{"url": first.URL + "/", "username": "u", "password": "secret"}})

	t.Run("F5 a redirect to another host is followed without credentials", func(t *testing.T) {
		c, b := e.Get(t, "/repo/redir/com/example/e2e/r/1.0/r-1.0.jar")
		if c != 200 || string(b) != "moved content" {
			t.Fatalf("download: %d %q", c, b)
		}
		mu.Lock()
		defer mu.Unlock()
		if sawAuth != "" {
			t.Errorf("credentials sent to the other host: %q", sawAuth)
		}
	})
}

func TestRecovery(t *testing.T) {
	e := newEnv(t, "maven", "docker")

	t.Run("O4 restart during a chunked image upload", func(t *testing.T) {
		_, tok := registryToken(t, e.API, "repository:docker-hosted/e2e/up:pull,push")
		reg := func(method, path string, body []byte) *http.Response {
			res, _ := e.As("", "").Do(t, method, path, body, "Authorization", "Bearer "+tok, "Content-Type", "application/octet-stream")
			return res
		}
		res := reg("POST", "/v2/docker-hosted/e2e/up/blobs/uploads/", nil)
		if res.StatusCode != 202 {
			t.Fatalf("start upload: %d", res.StatusCode)
		}
		loc := res.Header.Get("Location")
		if res := reg("PATCH", loc, []byte("first chunk")); res.StatusCode != 202 {
			t.Fatalf("first chunk: %d", res.StatusCode)
		}
		e.Restart()
		_, tok = registryToken(t, e.API, "repository:docker-hosted/e2e/up:pull,push")
		if res := reg("PATCH", loc, []byte("second chunk")); res.StatusCode >= 500 || res.StatusCode < 400 {
			t.Errorf("chunk after a restart: %d, want a 4xx the client retries on", res.StatusCode)
		}
		if res := reg("POST", "/v2/docker-hosted/e2e/up/blobs/uploads/", nil); res.StatusCode != 202 {
			t.Errorf("new upload after a restart: %d", res.StatusCode)
		}
	})

	t.Run("O4 database outage", func(t *testing.T) {
		name := os.Getenv("E2E_PG_CONTAINER") // stops a shared container: opt-in
		if name == "" {
			t.Skip("SKIP: set E2E_PG_CONTAINER (e.g. rsg-postgres) to stop Postgres during the test")
		}
		harness.Need(t, "wslc")
		anon := e.As("", "")
		if r := wslc(t, e.Dir, "stop", name); !r.OK() {
			t.Fatalf("stop: %s", r.Output)
		}
		restarted := false
		t.Cleanup(func() {
			if !restarted {
				wslc(t, e.Dir, "start", name)
			}
		})
		eventually(t, 30*time.Second, func() string {
			if c, _ := anon.Get(t, "/readyz"); c != 503 {
				return fmt.Sprintf("/readyz with Postgres down: %d, want 503", c)
			}
			return ""
		})
		if c, _ := e.Get(t, "/repo/maven-hosted/com/example/e2e/x/1.0/x-1.0.jar"); c != 503 {
			t.Errorf("a request with Postgres down: %d, want 503", c)
		}
		wslc(t, e.Dir, "start", name)
		restarted = true
		eventually(t, 60*time.Second, func() string {
			if c, _ := anon.Get(t, "/readyz"); c != 200 {
				return fmt.Sprintf("/readyz after Postgres is back: %d", c)
			}
			return ""
		})
		if c := e.Put(t, "/repo/maven-hosted/com/example/e2e/x/1.0/x-1.0.jar", []byte("x")); c != 201 {
			t.Errorf("deploy after recovery: %d", c)
		}
	})

	t.Run("F6 a large artifact", func(t *testing.T) {
		if testing.Short() {
			t.Skip("SKIP: -short")
		}
		mb := 256
		if v, err := strconv.Atoi(os.Getenv("E2E_LARGE_MB")); err == nil && v > 0 {
			mb = v
		}
		size := int64(mb) << 20
		p := "/com/example/e2e/big/1.0/big-1.0.bin"
		up := sha256.New()
		req, _ := http.NewRequest("PUT", e.URL+"/repo/maven-hosted"+p, io.TeeReader(io.LimitReader(rand.NewChaCha8([32]byte{1}), size), up))
		req.ContentLength = size
		req.SetBasicAuth("admin", e.Password)
		res, err := e.Client().Do(req)
		if err != nil || res.StatusCode != 201 {
			t.Fatalf("upload of %d MB: %v %v", mb, err, res)
		}
		res.Body.Close()
		req, _ = http.NewRequest("GET", e.URL+"/repo/maven-group"+p, nil)
		req.SetBasicAuth("admin", e.Password)
		res, err = e.Client().Do(req)
		if err != nil || res.StatusCode != 200 {
			t.Fatalf("download: %v %v", err, res)
		}
		down := sha256.New()
		n, _ := io.Copy(down, res.Body)
		res.Body.Close()
		if n != size || !bytes.Equal(up.Sum(nil), down.Sum(nil)) {
			t.Errorf("downloaded %d bytes with another digest (uploaded %d)", n, size)
		}
	})
}
