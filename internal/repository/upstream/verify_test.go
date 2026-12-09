package upstream

import (
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
)

func TestFetchSidecarChecksum(t *testing.T) {
	e := newEnv(t)
	good := "the real jar"
	sum := sha1.Sum([]byte(good))
	served := map[string]string{
		"/a.jar": "a tampered jar", "/a.jar.sha1": hex.EncodeToString(sum[:]),
		"/b.jar": good, "/b.jar.sha1": hex.EncodeToString(sum[:]) + "  b.jar\n",
		"/c.jar": good, // no checksum file
		"/d.jar": good, "/d.jar.sha1": "<html>not a digest</html>",
	}
	srv, _ := upstreamServer(t, func(w http.ResponseWriter, r *http.Request) {
		b, ok := served[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, b)
	})
	rp := e.proxyRepo(t, "p", srv.URL+"/", nil)
	_, err := e.f.Fetch(bg, Request{Repo: rp, Path: "/a.jar", Kind: "artifact", Check: Check{Sidecar: "/a.jar.sha1"}})
	if !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("tampered: %v", err)
	}
	if _, err := e.assets.Get(bg, rp.ID, "/a.jar"); err == nil {
		t.Fatal("a tampered download was stored")
	}
	for _, p := range []string{"/b.jar", "/c.jar", "/d.jar"} {
		if _, err := e.f.Fetch(bg, Request{Repo: rp, Path: p, Kind: "artifact", Check: Check{Sidecar: p + ".sha1"}}); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
}

func TestFetchIdleUpstreamBody(t *testing.T) {
	e := newEnv(t)
	e.f.idleTimeout = 300 * time.Millisecond
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	srv, _ := upstreamServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000")
		io.WriteString(w, "first bytes")
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	rp := e.proxyRepo(t, "p", srv.URL+"/", nil)
	start := time.Now()
	_, err := e.f.Fetch(bg, Request{Repo: rp, Path: "/x.jar", Kind: "artifact"})
	if !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "no data for") || time.Since(start) > 5*time.Second {
		t.Fatalf("stalled body: %v after %v", err, time.Since(start))
	}
}

func TestFetchWantDigest(t *testing.T) {
	e := newEnv(t)
	srv, _ := upstreamServer(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "body") })
	rp := e.proxyRepo(t, "w", srv.URL+"/", nil)
	sum := sha256.Sum256([]byte("body"))
	if _, err := e.f.Fetch(bg, Request{Repo: rp, Path: "/ok", Kind: "artifact", Check: Check{Want: Digests{SHA256: hex.EncodeToString(sum[:])}}}); err != nil {
		t.Fatalf("matching digest: %v", err)
	}
	_, err := e.f.Fetch(bg, Request{Repo: rp, Path: "/bad", Kind: "artifact", Check: Check{Want: Digests{SHA256: strings.Repeat("0", 64)}}})
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("mismatch: %v", err)
	}
	if _, err := e.assets.Get(bg, rp.ID, "/bad"); err == nil {
		t.Fatal("a mismatched download was stored")
	}
}

func TestFetchMetrics(t *testing.T) {
	e := newEnv(t)
	srv, _ := upstreamServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gone" {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, "12345")
	})
	rp := e.proxyRepo(t, "m", srv.URL+"/", nil)
	for _, p := range []string{"/a", "/a", "/gone", "/gone"} {
		e.f.Fetch(bg, Request{Repo: rp, Path: p, Kind: "artifact"})
	}
	for result, want := range map[string]float64{"miss": 1, "hit": 1, "not_found": 1, "negative": 1, "error": 0} {
		if got := testutil.ToFloat64(e.f.m.cache.WithLabelValues("m", result)); got != want {
			t.Errorf("%s: %v, want %v", result, got, want)
		}
	}
	if got := testutil.ToFloat64(e.f.m.bytes.WithLabelValues("m")); got != 5 {
		t.Errorf("upstream bytes: %v", got)
	}
}
