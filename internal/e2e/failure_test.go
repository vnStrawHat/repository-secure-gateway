//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"rsg/internal/e2e/harness"
)

// artifact publishes size random bytes (with its .sha1) to maven-origin and
// returns the repository path and the content.
func (e *env) artifact(t *testing.T, name string, size int) (string, []byte) {
	t.Helper()
	path := "/com/example/e2e/" + name + "/1.0/" + name + "-1.0.jar"
	body := harness.Random(size)
	for p, b := range map[string][]byte{path: body, path + ".sha1": []byte(harness.SHA1(body))} {
		if c := e.Put(t, "/repo/maven-origin"+p, b); c != http.StatusCreated && c != http.StatusOK {
			t.Fatalf("publish %s: %d", p, c)
		}
	}
	return path, body
}

// fetch GETs a path with a timeout and reports status, body and duration.
func (e *env) fetch(t *testing.T, path string, timeout time.Duration) (int, []byte, time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", e.URL+path, nil)
	req.SetBasicAuth("admin", e.Password)
	start := time.Now()
	res, err := e.Client().Do(req)
	if err != nil {
		return 0, nil, time.Since(start)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		return -1, b, time.Since(start)
	}
	return res.StatusCode, b, time.Since(start)
}

// TestUpstreamFaults: a misbehaving upstream never poisons the cache, and
// clients get a bounded answer (032 O2, O3, F2).
func TestUpstreamFaults(t *testing.T) {
	e := newEnv(t, "maven")
	up := e.up["maven"]
	e.Repo(t, map[string]any{"name": "maven-proxy0", "format": "maven", "type": "proxy",
		"proxy": map[string]any{"url": up.URL + up.Prefix + "/", "username": "admin", "password": e.Password, "content_ttl_minutes": 0}})

	t.Run("cached once, served from cache", func(t *testing.T) {
		p, body := e.artifact(t, "happy", 256<<10)
		for range 3 {
			if c, b, _ := e.fetch(t, "/repo/maven-group"+p, time.Minute); c != 200 || !bytes.Equal(b, body) {
				t.Fatalf("GET: %d, %d bytes", c, len(b))
			}
		}
		if n := up.Hits(p); n != 1 {
			t.Fatalf("upstream requests: %d, want 1", n)
		}
	})

	t.Run("truncated body is not cached", func(t *testing.T) {
		p, body := e.artifact(t, "truncated", 1<<20)
		up.Set(p, harness.Fault{Truncate: 300 << 10})
		if c, _, _ := e.fetch(t, "/repo/maven-proxy"+p, time.Minute); c == 200 {
			t.Fatal("a truncated upstream body was answered 200")
		}
		up.Clear()
		if c, b, _ := e.fetch(t, "/repo/maven-proxy"+p, time.Minute); c != 200 || !bytes.Equal(b, body) {
			t.Fatalf("after the fault: %d, %d bytes (cache poisoned?)", c, len(b))
		}
	})

	t.Run("corrupted body is not cached", func(t *testing.T) {
		p, body := e.artifact(t, "corrupt", 1<<20)
		up.Set(p+"", harness.Fault{Corrupt: true})
		up.Set(p+".sha1", harness.Fault{}) // the checksum stays right
		c, b, _ := e.fetch(t, "/repo/maven-proxy"+p, time.Minute)
		up.Clear()
		if c == 200 && !bytes.Equal(b, body) {
			t.Errorf("served corrupted content (sha1 %s, upstream .sha1 %s)", harness.SHA1(b), harness.SHA1(body))
		}
		if c, b, _ := e.fetch(t, "/repo/maven-proxy"+p, time.Minute); c != 200 || !bytes.Equal(b, body) {
			t.Fatalf("after the fault: %d, sha1 %s, want %s (cache poisoned)", c, harness.SHA1(b), harness.SHA1(body))
		}
	})

	t.Run("5xx is retried, then not cached", func(t *testing.T) {
		p, body := e.artifact(t, "status500", 64<<10)
		up.Set(p, harness.Fault{Status: 503})
		if c, _, d := e.fetch(t, "/repo/maven-proxy"+p, time.Minute); c < 500 || d > 10*time.Second {
			t.Fatalf("upstream 503: %d after %v, want 5xx within 10 s", c, d)
		}
		if n := up.Hits(p); n != 3 {
			t.Errorf("upstream requests: %d, want 3 (1 + 2 retries)", n)
		}
		up.Clear()
		if c, b, _ := e.fetch(t, "/repo/maven-proxy"+p, time.Minute); c != 200 || !bytes.Equal(b, body) {
			t.Fatalf("after recovery: %d", c)
		}
	})

	t.Run("429 is not cached", func(t *testing.T) {
		p, body := e.artifact(t, "status429", 64<<10)
		up.Set(p, harness.Fault{Status: 429})
		if c, _, d := e.fetch(t, "/repo/maven-proxy"+p, time.Minute); c == 200 || d > 10*time.Second {
			t.Fatalf("upstream 429: %d after %v", c, d)
		}
		up.Clear()
		if c, b, _ := e.fetch(t, "/repo/maven-proxy"+p, time.Minute); c != 200 || !bytes.Equal(b, body) {
			t.Fatalf("after the 429: %d", c)
		}
	})

	t.Run("404 is negative-cached", func(t *testing.T) {
		p := "/com/example/e2e/missing/1.0/missing-1.0.jar"
		for range 3 {
			if c, _, _ := e.fetch(t, "/repo/maven-proxy"+p, time.Minute); c != 404 {
				t.Fatalf("missing: %d", c)
			}
		}
		if n := up.Hits(p); n != 1 {
			t.Fatalf("upstream requests: %d, want 1", n)
		}
	})

	t.Run("upstream down: stale cached copy served, uncached fails fast", func(t *testing.T) {
		p, body := e.artifact(t, "stale", 64<<10)
		if c, _, _ := e.fetch(t, "/repo/maven-proxy0"+p, time.Minute); c != 200 {
			t.Fatalf("warm: %d", c)
		}
		q, _ := e.artifact(t, "uncached", 64<<10)
		up.Set("", harness.Fault{Down: true})
		defer up.Clear()
		if c, b, d := e.fetch(t, "/repo/maven-proxy0"+p, time.Minute); c != 200 || !bytes.Equal(b, body) || d > 10*time.Second {
			t.Errorf("stale copy: %d, %d bytes, after %v", c, len(b), d)
		}
		if c, _, d := e.fetch(t, "/repo/maven-proxy"+q, time.Minute); c < 500 || d > 10*time.Second {
			t.Errorf("uncached while down: %d after %v, want 5xx within 10 s", c, d)
		}
		up.Clear()
		// The circuit closes again and fetches resume.
		eventually(t, 2*time.Minute, func() string {
			if c, _, _ := e.fetch(t, "/repo/maven-proxy"+q, time.Minute); c != 200 {
				return fmt.Sprintf("after recovery: %d", c)
			}
			return ""
		})
	})

	t.Run("stalled upstream body fails within the idle timeout", func(t *testing.T) {
		if testing.Short() {
			t.Skip("waits for the upstream idle timeout")
		}
		p, body := e.artifact(t, "stalled", 1<<20)
		up.Set(p, harness.Fault{Stall: 64 << 10})
		c, _, d := e.fetch(t, "/repo/maven-proxy"+p, 3*time.Minute)
		up.Clear()
		if c == 200 || d > 90*time.Second {
			t.Errorf("stalled upstream: %d after %v, want an error within 90 s", c, d)
		}
		if c, b, _ := e.fetch(t, "/repo/maven-proxy"+p, time.Minute); c != 200 || !bytes.Equal(b, body) {
			t.Fatalf("after the stall: %d, %d bytes", c, len(b))
		}
	})

	t.Run("client abort during a miss does not poison the cache", func(t *testing.T) {
		p, body := e.artifact(t, "aborted", 8<<20)
		up.Set(p, harness.Fault{Bandwidth: 4 << 20})
		c, _, _ := e.fetch(t, "/repo/maven-proxy"+p, 700*time.Millisecond)
		if c == 200 {
			t.Fatal("the download finished before the abort")
		}
		up.Clear()
		if c, b, _ := e.fetch(t, "/repo/maven-proxy"+p, time.Minute); c != 200 || !bytes.Equal(b, body) {
			t.Fatalf("after the abort: %d, %d bytes", c, len(b))
		}
		if n := up.Hits(p); n > 2 {
			t.Errorf("upstream requests: %d, want at most 2", n)
		}
	})

	t.Run("stampede makes one upstream request", func(t *testing.T) {
		p, body := e.artifact(t, "stampede", 4<<20)
		up.Set(p, harness.Fault{Delay: 300 * time.Millisecond, Bandwidth: 8 << 20})
		defer up.Clear()
		var wg sync.WaitGroup
		bad := make(chan string, 50)
		for range 50 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if c, b, _ := e.fetch(t, "/repo/maven-group"+p, time.Minute); c != 200 || !bytes.Equal(b, body) {
					bad <- http.StatusText(c)
				}
			}()
		}
		wg.Wait()
		close(bad)
		for s := range bad {
			t.Errorf("a client got %s", s)
		}
		if n := up.Hits(p); n != 1 {
			t.Fatalf("upstream requests: %d, want 1", n)
		}
	})

}

// TestPathsAndHTTP: odd paths never escape a repository; HTTP semantics
// clients rely on (032 F3, F4).
func TestPathsAndHTTP(t *testing.T) {
	e := newEnv(t, "maven")
	p, body := e.artifact(t, "http", 100<<10)
	if c := e.Put(t, "/repo/maven-hosted"+p, body); c != 201 && c != 200 {
		t.Fatalf("publish: %d", c)
	}

	for _, bad := range []string{
		"/repo/maven-hosted/../maven-origin" + p,
		"/repo/maven-hosted/%2e%2e/maven-origin" + p,
		"/repo/maven-hosted/com/example/..%2f..%2f..%2fetc/passwd",
		"/repo/maven-hosted/com\\example\\e2e",
		"/repo/maven-hosted/com/%00/x.jar",
		"/repo/maven-hosted/" + strings.Repeat("a/", 600) + "x.jar",
	} {
		res, out := e.Do(t, "GET", bad, nil)
		if res.StatusCode < 300 || res.StatusCode >= 500 {
			t.Errorf("GET %.80s: %d %.100s", bad, res.StatusCode, out)
		}
		res, _ = e.Do(t, "PUT", bad, []byte("x"))
		if res.StatusCode < 300 || res.StatusCode >= 500 { // a redirect to the cleaned path writes nothing
			t.Errorf("PUT %.80s: %d", bad, res.StatusCode)
		}
	}

	url := "/repo/maven-hosted" + p
	get, gb := e.Do(t, "GET", url, nil)
	head, hb := e.Do(t, "HEAD", url, nil)
	if get.StatusCode != 200 || head.StatusCode != 200 || len(hb) != 0 || !bytes.Equal(gb, body) {
		t.Fatalf("GET %d / HEAD %d (%d body bytes)", get.StatusCode, head.StatusCode, len(hb))
	}
	for _, h := range []string{"Content-Length", "Content-Type", "ETag", "Last-Modified"} {
		if get.Header.Get(h) == "" || get.Header.Get(h) != head.Header.Get(h) {
			t.Errorf("%s: GET %q, HEAD %q", h, get.Header.Get(h), head.Header.Get(h))
		}
	}
	res, part := e.Do(t, "GET", url, nil, "Range", "bytes=1000-1999")
	if res.StatusCode != http.StatusPartialContent || !bytes.Equal(part, body[1000:2000]) {
		t.Errorf("Range: %d, %d bytes", res.StatusCode, len(part))
	}
	if etag := get.Header.Get("ETag"); etag != "" {
		if res, _ := e.Do(t, "GET", url, nil, "If-None-Match", etag); res.StatusCode != http.StatusNotModified {
			t.Errorf("If-None-Match: %d", res.StatusCode)
		}
	}
}
