//go:build e2e

package e2e

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestMaintenance (spec 050): a rebuild job creates the metadata a hosted
// repository lacks from what it stores; a proxy rebuild job succeeds; a
// group's invalidation reaches its proxy.
func TestMaintenance(t *testing.T) {
	e := newEnv(t, "maven")
	base := "/com/example/e2e/rb/"
	for _, v := range []string{"1.0", "2.0"} {
		if c := e.Put(t, "/repo/maven-hosted"+base+v+"/rb-"+v+".jar", []byte("rb "+v)); c != 201 {
			t.Fatalf("upload %s: %d", v, c)
		}
	}
	if c, _ := e.Get(t, "/repo/maven-hosted"+base+"maven-metadata.xml"); c != 404 {
		t.Fatalf("metadata before the rebuild: %d", c)
	}
	e.rebuild(t, "maven-hosted")
	c, b := e.Get(t, "/repo/maven-hosted"+base+"maven-metadata.xml")
	if c != 200 || !strings.Contains(string(b), "<version>1.0</version>") || !strings.Contains(string(b), "<release>2.0</release>") {
		t.Fatalf("metadata after the rebuild: %d %s", c, b)
	}
	// Content check (spec 052): the 2.0 jar loses its blob file; the rebuild
	// drops 2.0 from the metadata and names the file in its log.
	lost := fmt.Sprintf("%x", sha256.Sum256([]byte("rb 2.0")))
	removed := 0
	filepath.WalkDir(e.DataDir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && d.Name() == lost {
			if os.Remove(p) == nil {
				removed++
			}
		}
		return nil
	})
	if removed != 1 {
		t.Fatalf("blob files removed: %d", removed)
	}
	job := e.rebuildWith(t, "maven-hosted", map[string]any{"check_content": true})
	if log := fmt.Sprint(job["log"]); !strings.Contains(log, "1 with content missing") || !strings.Contains(log, "content missing: "+base+"2.0/rb-2.0.jar") {
		t.Fatalf("job log: %s", log)
	}
	c, b = e.Get(t, "/repo/maven-hosted"+base+"maven-metadata.xml")
	if c != 200 || strings.Contains(string(b), "<version>2.0</version>") || !strings.Contains(string(b), "<release>1.0</release>") {
		t.Fatalf("metadata after the content check: %d %s", c, b)
	}
	// The lost file can be uploaded again under allow_once; a rebuild lists it.
	if c := e.Put(t, "/repo/maven-hosted"+base+"2.0/rb-2.0.jar", []byte("rb 2.0")); c != 201 {
		t.Fatalf("upload again: %d", c)
	}
	e.rebuild(t, "maven-hosted")
	if c, b = e.Get(t, "/repo/maven-hosted"+base+"maven-metadata.xml"); c != 200 || !strings.Contains(string(b), "<version>2.0</version>") {
		t.Fatalf("metadata after uploading again: %d %s", c, b)
	}
	e.rebuild(t, "maven-proxy")
	e.Must(t, 409, "POST", "/api/v1/repositories/maven-group/rebuild-metadata", nil)

	out := e.Must(t, 200, "POST", "/api/v1/repositories/maven-group/invalidate-cache", nil)
	if fmt.Sprint(out["proxies"]) != "[maven-proxy]" {
		t.Fatalf("invalidated: %v", out)
	}
	if r := e.Must(t, 200, "GET", "/api/v1/repositories/maven-proxy", nil); r["cache_invalidated_at"] == nil {
		t.Fatalf("proxy not marked: %v", r)
	}
	e.Must(t, 409, "POST", "/api/v1/repositories/maven-hosted/invalidate-cache", nil)
}

// rebuild runs a repository's rebuild job and returns it once it succeeded.
func (e *env) rebuild(t *testing.T, name string) map[string]any {
	t.Helper()
	return e.rebuildWith(t, name, nil)
}

// rebuildWith is rebuild with a request body.
func (e *env) rebuildWith(t *testing.T, name string, body any) map[string]any {
	t.Helper()
	id := fmt.Sprint(e.Must(t, 202, "POST", "/api/v1/repositories/"+name+"/rebuild-metadata", body)["id"])
	var job map[string]any
	eventually(t, time.Minute, func() string {
		job = e.Must(t, 200, "GET", "/api/v1/jobs/"+id, nil)
		switch job["status"] {
		case "succeeded":
			return ""
		case "failed":
			t.Fatalf("rebuild %s failed: %v", name, job)
		}
		return fmt.Sprintf("rebuild %s: %v", name, job["status"])
	})
	return job
}

// rebuildChangesNothing, at the end of the test, rebuilds hosted
// repositories real clients published to, with a content check, and fails
// if a stored index changed or content was found missing (specs 050, 052):
// a healthy repository is left as it is.
func (e *env) rebuildChangesNothing(t *testing.T, repos ...string) {
	t.Cleanup(func() {
		if t.Failed() {
			return
		}
		const q = `SELECT coalesce(hashtext(string_agg(a.path || ':' || a.sha256, ',' ORDER BY a.path)), 0)
			FROM asset a JOIN repository r ON r.id = a.repo_id WHERE r.name = $1 AND a.kind = 'metadata'`
		for _, name := range repos {
			before := e.QueryInt(q, name)
			job := e.rebuildWith(t, name, map[string]any{"check_content": true})
			if !strings.Contains(fmt.Sprint(job["log"]), " 0 with content missing") {
				t.Errorf("content check of healthy %s: %v", name, job["log"])
			}
			if after := e.QueryInt(q, name); after != before {
				t.Errorf("rebuilding healthy %s changed its stored indexes: %v", name, job)
			}
		}
	})
}

// TestRevalidate (spec 051): a stale proxy copy is confirmed with a
// conditional GET (304: nothing downloaded); a change upstream is fetched.
func TestRevalidate(t *testing.T) {
	e := newEnv(t, "raw")
	path := "/tools/rv.txt"
	if c := e.Put(t, "/repo/raw-origin"+path, []byte("one")); c != 201 {
		t.Fatalf("upload: %d", c)
	}
	// Bytes the proxy downloaded from upstream.
	downloaded := func() int {
		_, b := e.As("", "").Get(t, "/metrics")
		for _, l := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(l, `rsg_upstream_bytes_total{repository="raw-proxy"}`) {
				n, _ := strconv.Atoi(strings.Fields(l)[1])
				return n
			}
		}
		return 0
	}
	start := downloaded()
	get := func(want string) {
		t.Helper()
		if c, b := e.Get(t, "/repo/raw-proxy"+path); c != 200 || string(b) != want {
			t.Fatalf("got %d %q, want %q", c, b, want)
		}
	}
	get("one")
	if n := downloaded() - start; n != 3 {
		t.Fatalf("first download: %d bytes", n)
	}
	e.Must(t, 200, "POST", "/api/v1/repositories/raw-proxy/invalidate-cache", nil)
	get("one")
	if n := downloaded() - start; n != 3 {
		t.Fatalf("unchanged file downloaded again: %d bytes", n)
	}
	if res, _ := e.Do(t, "DELETE", "/repo/raw-origin"+path, nil); res.StatusCode >= 300 { // allow_once: replace = delete + upload
		t.Fatalf("delete: %d", res.StatusCode)
	}
	if c := e.Put(t, "/repo/raw-origin"+path, []byte("two")); c != 201 {
		t.Fatalf("upload again: %d", c)
	}
	e.Must(t, 200, "POST", "/api/v1/repositories/raw-proxy/invalidate-cache", nil)
	get("two")
	if n := downloaded() - start; n != 6 {
		t.Fatalf("changed file: %d bytes", n)
	}
}
