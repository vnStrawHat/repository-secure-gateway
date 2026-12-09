package upstream

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// flaky serves "body" while code is 200, else that status.
func flaky(code *atomic.Int32, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if c := int(code.Load()); c != http.StatusOK {
			w.WriteHeader(c)
			return
		}
		io.WriteString(w, body)
	}
}

func TestFetchStaleOnError(t *testing.T) {
	e := newEnv(t)
	var code atomic.Int32
	code.Store(http.StatusOK)
	srv, hits := upstreamServer(t, flaky(&code, "old"))
	rp := e.proxyRepo(t, "p1", srv.URL, nil)
	first := e.fetch(t, rp, "/a.jar", "artifact")
	code.Store(http.StatusInternalServerError)
	e.advance(25 * time.Hour)
	res := e.fetch(t, rp, "/a.jar", "artifact")
	if !res.Stale || res.Asset.ID != first.Asset.ID || e.content(t, res.Asset) != "old" {
		t.Fatalf("got %+v", res)
	}
	wantHits(t, hits, 4) // 1 + first try and 2 retries
}

func TestFetchUnavailableWithoutCopy(t *testing.T) {
	e := newEnv(t)
	var code atomic.Int32
	code.Store(http.StatusInternalServerError)
	srv, hits := upstreamServer(t, flaky(&code, ""))
	rp := e.proxyRepo(t, "p1", srv.URL, nil)
	if _, err := e.f.Fetch(bg, Request{Repo: rp, Path: "/a.jar", Kind: "artifact"}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
	wantHits(t, hits, 3)
}

func TestFetchRetriesServerErrors(t *testing.T) {
	e := newEnv(t)
	var n atomic.Int32
	srv, hits := upstreamServer(t, func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) <= 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		io.WriteString(w, "finally")
	})
	rp := e.proxyRepo(t, "p1", srv.URL, nil)
	if res := e.fetch(t, rp, "/a.jar", "artifact"); e.content(t, res.Asset) != "finally" {
		t.Fatal("wrong content")
	}
	wantHits(t, hits, 3)
}

func TestFetchUnauthorizedNotRetried(t *testing.T) {
	e := newEnv(t)
	var code atomic.Int32
	code.Store(http.StatusUnauthorized)
	srv, hits := upstreamServer(t, flaky(&code, ""))
	rp := e.proxyRepo(t, "p1", srv.URL, nil)
	_, err := e.f.Fetch(bg, Request{Repo: rp, Path: "/a.jar", Kind: "artifact"})
	if !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "401") {
		t.Fatalf("err = %v", err)
	}
	wantHits(t, hits, 1)
}

func TestBreakerOpensAndCloses(t *testing.T) {
	e := newEnv(t)
	var code atomic.Int32
	code.Store(http.StatusBadGateway)
	srv, hits := upstreamServer(t, flaky(&code, "back"))
	rp := e.proxyRepo(t, "p1", srv.URL, nil)
	req := Request{Repo: rp, Path: "/a.jar", Kind: "artifact"}
	for range 5 {
		if _, err := e.f.Fetch(bg, req); !errors.Is(err, ErrUnavailable) {
			t.Fatal(err)
		}
	}
	if s := e.get(t, "p1").Status; s != "circuit_open" {
		t.Fatalf("status = %s, want circuit_open", s)
	}
	wantHits(t, hits, 15)
	if _, err := e.f.Fetch(bg, req); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	wantHits(t, hits, 15) // open: upstream not called

	code.Store(http.StatusOK)
	e.advance(31 * time.Second)
	if res := e.fetch(t, rp, "/a.jar", "artifact"); e.content(t, res.Asset) != "back" {
		t.Fatal("wrong content")
	}
	if s := e.get(t, "p1").Status; s != "active" {
		t.Fatalf("status = %s, want active", s)
	}
}

func TestBreakerTrialFailureDoublesCooldown(t *testing.T) {
	var b breakers
	now := time.Now()
	for range 5 {
		b.result(1, false, now)
	}
	if b.allow(1, now.Add(29*time.Second)) {
		t.Fatal("allowed during cooldown")
	}
	now = now.Add(30 * time.Second)
	if !b.allow(1, now) || b.allow(1, now) {
		t.Fatal("want exactly one trial after the cooldown")
	}
	b.result(1, false, now)
	if b.allow(1, now.Add(59*time.Second)) || !b.allow(1, now.Add(60*time.Second)) {
		t.Fatal("cooldown did not double to 60 s")
	}
}
