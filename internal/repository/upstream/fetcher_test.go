package upstream

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"rsg/internal/repository/repo"
	"rsg/internal/storage/asset"
)

func TestFetchStoresAndServesWithinTTL(t *testing.T) {
	e := newEnv(t)
	srv, hits := upstreamServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/java-archive")
		io.WriteString(w, "jar of "+r.URL.Path)
	})
	rp := e.proxyRepo(t, "p1", srv.URL+"/base/", nil)

	res := e.fetch(t, rp, "/org/a/1.0/a.jar", "artifact")
	if res.Stale || res.Asset.ContentType != "application/java-archive" || e.content(t, res.Asset) != "jar of /base/org/a/1.0/a.jar" {
		t.Fatalf("got %+v %q", res, e.content(t, res.Asset))
	}
	if a, err := e.assets.Get(bg, rp.ID, "/org/a/1.0/a.jar"); err != nil || a.SHA256 != res.Asset.SHA256 {
		t.Fatalf("stored = %+v, %v", a, err)
	}
	again := e.fetch(t, rp, "/org/a/1.0/a.jar", "artifact")
	wantHits(t, hits, 1)
	if again.Asset.ID != res.Asset.ID {
		t.Fatal("second fetch returned another asset")
	}
}

func TestFetchRefreshesAfterTTL(t *testing.T) {
	e := newEnv(t)
	var n atomic.Int32
	srv, hits := upstreamServer(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "v%d", n.Add(1))
	})
	rp := e.proxyRepo(t, "p1", srv.URL, nil)
	first := e.fetch(t, rp, "/a.jar", "artifact")
	e.advance(25 * time.Hour) // content TTL defaults to 24 h
	second := e.fetch(t, rp, "/a.jar", "artifact")
	wantHits(t, hits, 2)
	if second.Asset.SHA256 == first.Asset.SHA256 || e.content(t, second.Asset) != "v2" || second.Asset.ID != first.Asset.ID {
		t.Fatalf("refresh: first %+v second %+v", first.Asset, second.Asset)
	}
}

func TestFetchKindPicksTTL(t *testing.T) {
	e := newEnv(t)
	srv, hits := upstreamServer(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "x") })
	rp := e.proxyRepo(t, "p1", srv.URL, func(p *repo.Proxy) { p.MetadataTTLMinutes, p.ContentTTLMinutes = 60, 1440 })
	e.fetch(t, rp, "/maven-metadata.xml", "metadata")
	e.fetch(t, rp, "/a.jar", "artifact")
	e.advance(3 * time.Hour) // past the metadata TTL, within the content TTL
	e.fetch(t, rp, "/maven-metadata.xml", "metadata")
	wantHits(t, hits, 3)
	e.fetch(t, rp, "/a.jar", "artifact")
	wantHits(t, hits, 3)
}

func TestFetchConcurrentSingleUpstreamCall(t *testing.T) {
	e := newEnv(t)
	srv, hits := upstreamServer(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		io.WriteString(w, "big")
	})
	rp := e.proxyRepo(t, "p1", srv.URL, nil)
	var wg sync.WaitGroup
	got := make([]*asset.Asset, 20)
	for i := range got {
		wg.Go(func() {
			res, err := e.f.Fetch(bg, Request{Repo: rp, Path: "/big.bin", Kind: "artifact"})
			if err != nil {
				t.Error(err)
				return
			}
			got[i] = res.Asset
		})
	}
	wg.Wait()
	wantHits(t, hits, 1)
	for _, a := range got {
		if a == nil || a.ID != got[0].ID || a.SHA256 != got[0].SHA256 {
			t.Fatalf("assets differ: %+v vs %+v", a, got[0])
		}
	}
}

func TestFetchLeaderCancelled(t *testing.T) {
	e := newEnv(t)
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	srv, hits := upstreamServer(t, func(w http.ResponseWriter, r *http.Request) {
		once.Do(func() { close(entered) })
		<-release
		io.WriteString(w, "slow")
	})
	rp := e.proxyRepo(t, "p1", srv.URL, nil)
	req := Request{Repo: rp, Path: "/slow.bin", Kind: "artifact"}

	ctx, cancel := context.WithCancel(bg)
	leader := make(chan error, 1)
	go func() { _, err := e.f.Fetch(ctx, req); leader <- err }()
	<-entered
	cancel()
	waiter := make(chan Result, 1)
	go func() {
		res, err := e.f.Fetch(bg, req)
		if err != nil {
			t.Error(err)
		}
		waiter <- res
	}()
	time.Sleep(100 * time.Millisecond) // let the waiter join the flight
	close(release)

	res := <-waiter
	<-leader
	if res.Asset == nil || e.content(t, res.Asset) != "slow" {
		t.Fatalf("waiter got %+v", res)
	}
	if _, err := e.assets.Get(bg, rp.ID, "/slow.bin"); err != nil {
		t.Fatal("asset not stored:", err)
	}
	wantHits(t, hits, 1)
}

func TestFetchNegativeCache(t *testing.T) {
	e := newEnv(t)
	srv, hits := upstreamServer(t, func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	rp := e.proxyRepo(t, "p1", srv.URL, func(p *repo.Proxy) { p.NegativeTTLMinutes = 10 })
	for range 2 {
		if _, err := e.f.Fetch(bg, Request{Repo: rp, Path: "/missing.jar", Kind: "artifact"}); !errors.Is(err, ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
	}
	wantHits(t, hits, 1)
	e.advance(11 * time.Minute)
	if _, err := e.f.Fetch(bg, Request{Repo: rp, Path: "/missing.jar", Kind: "artifact"}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	wantHits(t, hits, 2)
}

func TestFetchPathFilterBlocks(t *testing.T) {
	e := newEnv(t)
	srv, hits := upstreamServer(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") })
	rp := e.proxyRepo(t, "p1", srv.URL, func(p *repo.Proxy) {
		p.PathFilter = &repo.PathFilter{Mode: "block", Patterns: []string{"internal/**"}}
	})
	if _, err := e.f.Fetch(bg, Request{Repo: rp, Path: "/internal/x/1.0/x.jar", Kind: "artifact"}); !errors.Is(err, ErrBlocked) {
		t.Fatalf("err = %v, want ErrBlocked", err)
	}
	wantHits(t, hits, 0)
	e.fetch(t, rp, "/public/x.jar", "artifact")
	wantHits(t, hits, 1)
}

func TestFetchUpstreamAuth(t *testing.T) {
	e := newEnv(t)
	var user, pass, agent atomic.Value
	srv, _ := upstreamServer(t, func(w http.ResponseWriter, r *http.Request) {
		u, p, _ := r.BasicAuth()
		user.Store(u)
		pass.Store(p)
		agent.Store(r.UserAgent())
		io.WriteString(w, "ok")
	})
	rp := e.proxyRepo(t, "p1", srv.URL, func(p *repo.Proxy) { p.Username, p.Password = "svc", "s3cret" })
	res := e.fetch(t, rp, "/a.pom", "artifact")
	if user.Load() != "svc" || pass.Load() != "s3cret" || agent.Load() != "rsg" {
		t.Fatalf("auth %v:%v agent %v", user.Load(), pass.Load(), agent.Load())
	}
	if res.Asset.ContentType == "" {
		t.Fatal("content type not stored")
	}
}

func TestSetOutbound(t *testing.T) {
	e := newEnv(t)
	if err := e.f.SetOutbound(Outbound{CAPEM: "not a cert"}); err == nil {
		t.Fatal("bad CA accepted")
	}
	if err := e.f.SetOutbound(Outbound{NoProxy: []string{"127.0.0.1"}}); err != nil || e.f.outVer != 1 {
		t.Fatalf("err %v, version %d", err, e.f.outVer)
	}
}

// Files listed by an index on another host: fetched from Request.URL, cached
// under Path, and the proxy's credentials never leave its own host.
func TestFetchAbsoluteURL(t *testing.T) {
	e := newEnv(t)
	var auth atomic.Bool
	files, fileHits := upstreamServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _, ok := r.BasicAuth()
		auth.Store(ok)
		io.WriteString(w, "file "+r.URL.Path)
	})
	index, _ := upstreamServer(t, func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	rp := e.proxyRepo(t, "p1", index.URL, func(p *repo.Proxy) { p.Username, p.Password = "svc", "s3cret" })
	req := Request{Repo: rp, Path: "/packages/x/x-1.whl", Kind: "artifact", URL: files.URL + "/aa/bb/x-1.whl"}
	res, err := e.f.Fetch(bg, req)
	if err != nil {
		t.Fatal(err)
	}
	if got := e.content(t, res.Asset); got != "file /aa/bb/x-1.whl" || res.Asset.Path != "/packages/x/x-1.whl" {
		t.Fatalf("content %q path %q", got, res.Asset.Path)
	}
	if auth.Load() {
		t.Fatal("credentials sent to another host")
	}
	if _, err := e.f.Fetch(bg, req); err != nil {
		t.Fatal(err)
	}
	wantHits(t, fileHits, 1)
	req.Path, req.URL = "/packages/x/x-2.whl", "file:///etc/passwd"
	if _, err := e.f.Fetch(bg, req); !errors.Is(err, ErrNotFound) {
		t.Fatalf("non-http URL: %v", err)
	}
}

// Registries answer 401 with a Bearer challenge; the token comes from the
// realm (with the upstream credentials) and is reused until it expires.
func TestFetchBearerChallenge(t *testing.T) {
	e := newEnv(t)
	var tokenCalls atomic.Int32
	var accept atomic.Value
	var srvURL string
	srv, _ := upstreamServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			if u, p, _ := r.BasicAuth(); u != "svc" || p != "s3cret" || r.URL.Query().Get("scope") != "repository:lib/x:pull" {
				http.Error(w, "bad", 401)
				return
			}
			tokenCalls.Add(1)
			io.WriteString(w, `{"token":"t1","expires_in":300}`)
		case r.Header.Get("Authorization") != "Bearer t1":
			w.Header().Set("WWW-Authenticate", `Bearer realm="`+srvURL+`/token",service="reg",scope="repository:lib/x:pull"`)
			http.Error(w, "unauthorized", 401)
		default:
			accept.Store(r.Header.Get("Accept"))
			io.WriteString(w, "manifest "+r.URL.Path)
		}
	})
	srvURL = srv.URL
	rp := e.proxyRepo(t, "p1", srv.URL, func(p *repo.Proxy) { p.Username, p.Password = "svc", "s3cret" })
	for _, path := range []string{"/v2/lib/x/manifests/1", "/v2/lib/x/manifests/2"} {
		res, err := e.f.Fetch(bg, Request{Repo: rp, Path: path, Kind: "artifact", Accept: "application/x-test"})
		if err != nil {
			t.Fatal(err)
		}
		if got := e.content(t, res.Asset); got != "manifest "+path {
			t.Fatalf("content %q", got)
		}
	}
	if tokenCalls.Load() != 1 || accept.Load() != "application/x-test" {
		t.Fatalf("token calls %d accept %v", tokenCalls.Load(), accept.Load())
	}
	if p, ok := parseChallenge(`Bearer realm="https://a.test/t",service="s",scope="repository:a/b:pull,push"`); !ok || p["scope"] != "repository:a/b:pull,push" || p["service"] != "s" {
		t.Fatalf("challenge: %v", p)
	}
}

// TestFreshInvalidated (spec 050): metadata verified before the
// repository's invalidation is stale, even with a TTL of -1; artifacts keep
// their own TTL.
func TestFreshInvalidated(t *testing.T) {
	now := time.Now()
	f := &Fetcher{now: func() time.Time { return now }}
	inv := now.Add(-time.Minute)
	rp := &repo.Repository{Proxy: &repo.Proxy{MetadataTTLMinutes: -1, ContentTTLMinutes: -1}}
	before := &asset.Asset{LastVerified: inv.Add(-time.Second)}
	after := &asset.Asset{LastVerified: inv.Add(time.Second)}
	if !f.fresh(rp, "metadata", before) {
		t.Fatal("no invalidation: TTL -1 is fresh")
	}
	rp.CacheInvalidatedAt = &inv
	if f.fresh(rp, "metadata", before) || !f.fresh(rp, "metadata", after) || !f.fresh(rp, "artifact", before) {
		t.Fatal("invalidation")
	}
	before.UpstreamETag = `"x"` // asking costs one request (spec 051)
	if f.fresh(rp, "artifact", before) {
		t.Fatal("an artifact with a validator stays fresh")
	}
	before.UpstreamETag = ""
	rp.Format = "raw" // no metadata: every file
	if f.fresh(rp, "artifact", before) || !f.fresh(rp, "artifact", after) {
		t.Fatal("raw invalidation")
	}
}

// TestFetchRevalidates (spec 051): a stale copy with validators is checked
// with a conditional GET; 304 keeps it, a change downloads the new one.
func TestFetchRevalidates(t *testing.T) {
	e := newEnv(t)
	var etag atomic.Value
	etag.Store(`"v1"`)
	var notModified atomic.Int32
	srv, hits := upstreamServer(t, func(w http.ResponseWriter, r *http.Request) {
		cur := etag.Load().(string)
		if r.URL.Path == "/lm.jar" { // Last-Modified only
			w.Header().Set("Last-Modified", "Mon, 02 Jan 2006 15:04:05 GMT")
			if r.Header.Get("If-Modified-Since") != "" {
				notModified.Add(1)
				w.WriteHeader(http.StatusNotModified)
				return
			}
			io.WriteString(w, "lm")
			return
		}
		w.Header().Set("ETag", cur)
		if r.Header.Get("If-None-Match") == cur {
			notModified.Add(1)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		io.WriteString(w, "body "+cur)
	})
	rp := e.proxyRepo(t, "p1", srv.URL, nil)
	first := e.fetch(t, rp, "/a.jar", "artifact")
	if first.Asset.UpstreamETag != `"v1"` {
		t.Fatalf("validator not stored: %+v", first.Asset)
	}
	e.advance(25 * time.Hour)
	second := e.fetch(t, rp, "/a.jar", "artifact")
	wantHits(t, hits, 2)
	if notModified.Load() != 1 || second.Asset.SHA256 != first.Asset.SHA256 || e.content(t, second.Asset) != `body "v1"` {
		t.Fatalf("304: %d %+v", notModified.Load(), second.Asset)
	}
	if a, _ := e.assets.Get(bg, rp.ID, "/a.jar"); !a.LastVerified.After(first.Asset.LastVerified) || a.UpstreamETag != `"v1"` {
		t.Fatalf("304 did not mark verified: %+v", a)
	}

	// The stored content is gone: no conditional GET, the copy is downloaded again.
	in, _ := e.f.blobs.ByID(second.Asset.StoreID)
	if err := in.Store.Delete(bg, second.Asset.SHA256); err != nil {
		t.Fatal(err)
	}
	e.advance(25 * time.Hour)
	restored := e.fetch(t, rp, "/a.jar", "artifact")
	if notModified.Load() != 1 || e.content(t, restored.Asset) != `body "v1"` {
		t.Fatalf("missing blob confirmed by 304: %d", notModified.Load())
	}

	etag.Store(`"v2"`)
	e.advance(25 * time.Hour)
	third := e.fetch(t, rp, "/a.jar", "artifact")
	if third.Asset.UpstreamETag != `"v2"` || e.content(t, third.Asset) != `body "v2"` || notModified.Load() != 1 {
		t.Fatalf("changed upstream: %+v", third.Asset)
	}

	e.fetch(t, rp, "/lm.jar", "artifact")
	e.advance(25 * time.Hour)
	if res := e.fetch(t, rp, "/lm.jar", "artifact"); notModified.Load() != 2 || e.content(t, res.Asset) != "lm" || res.Asset.UpstreamModified == "" {
		t.Fatalf("Last-Modified: %d %+v", notModified.Load(), res.Asset)
	}
}
