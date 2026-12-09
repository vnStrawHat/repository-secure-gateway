package upstream

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"rsg/internal/platform/dbtest"
	"rsg/internal/repository/repo"
	"rsg/internal/security/audit"
	"rsg/internal/security/secret"
	"rsg/internal/storage/asset"
	"rsg/internal/storage/blob"
	"rsg/internal/storage/blob/stores"
)

var bg = context.Background()

type fenv struct {
	f      *Fetcher
	repos  *repo.Store
	assets *asset.Store
	offset atomic.Int64 // added to the fetcher clock
}

func newEnv(t *testing.T) *fenv {
	t.Helper()
	pool := dbtest.Pool(t)
	dir := t.TempDir()
	tmp := filepath.Join(dir, "tmp")
	os.MkdirAll(tmp, 0o750)
	box, err := secret.New(testKey)
	if err != nil {
		t.Fatal(err)
	}
	m, err := blob.NewManager(bg, pool, stores.Opener(box, tmp), filepath.Join(dir, "blobs"), tmp)
	if err != nil {
		t.Fatal(err)
	}
	e := &fenv{repos: repo.NewStore(pool, box), assets: asset.NewStore(pool, m)}
	e.f = NewFetcher(slog.New(slog.DiscardHandler), e.repos, e.assets, m, Outbound{})
	e.f.retryDelays = []time.Duration{time.Millisecond, time.Millisecond}
	e.f.now = func() time.Time { return time.Now().Add(time.Duration(e.offset.Load())) }
	return e
}

func (e *fenv) advance(d time.Duration) { e.offset.Add(int64(d)) }

// proxyRepo creates a proxy repo for url and returns the store's copy (the
// one Fetch expects: it carries the sealed upstream password).
func (e *fenv) proxyRepo(t *testing.T, name, url string, edit func(*repo.Proxy)) *repo.Repository {
	t.Helper()
	r := &repo.Repository{Name: name, Format: "maven", Type: "proxy", BlobStore: blob.DefaultStore, Proxy: &repo.Proxy{URL: url}}
	if edit != nil {
		edit(r.Proxy)
	}
	if err := e.repos.Create(bg, r, audit.Entry{Actor: "admin"}); err != nil {
		t.Fatal(err)
	}
	return e.get(t, name)
}

func (e *fenv) get(t *testing.T, name string) *repo.Repository {
	t.Helper()
	r, err := e.repos.Get(bg, name)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (e *fenv) fetch(t *testing.T, rp *repo.Repository, path, kind string) Result {
	t.Helper()
	res, err := e.f.Fetch(bg, Request{Repo: rp, Path: path, Kind: kind})
	if err != nil {
		t.Fatalf("fetch %s: %v", path, err)
	}
	return res
}

func (e *fenv) content(t *testing.T, a *asset.Asset) string {
	t.Helper()
	r, err := e.assets.Open(bg, a)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	b, _ := io.ReadAll(r)
	return string(b)
}

// upstreamServer serves h and counts requests.
func upstreamServer(t *testing.T, h http.HandlerFunc) (*httptest.Server, *atomic.Int32) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func wantHits(t *testing.T, hits *atomic.Int32, n int32) {
	t.Helper()
	if got := hits.Load(); got != n {
		t.Fatalf("upstream hits = %d, want %d", got, n)
	}
}
