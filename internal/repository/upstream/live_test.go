package upstream

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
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

// TestLiveUpstream is the manual exit check of spec 010: fetch a real file
// from the internal registry through the outbound settings of this machine.
// It runs only when RSG_LIVE_UPSTREAM_URL and RSG_LIVE_UPSTREAM_PATH are set.
func TestLiveUpstream(t *testing.T) {
	base, path := os.Getenv("RSG_LIVE_UPSTREAM_URL"), os.Getenv("RSG_LIVE_UPSTREAM_PATH")
	if base == "" || path == "" {
		t.Skip("manual check: set RSG_LIVE_UPSTREAM_URL and RSG_LIVE_UPSTREAM_PATH")
	}
	ctx := context.Background()
	pool := dbtest.Pool(t)
	box, _ := secret.New(testKey)
	dir := t.TempDir()
	blobs, err := blob.NewManager(ctx, pool, stores.Opener(box, dir), filepath.Join(dir, "blobs"), dir)
	if err != nil {
		t.Fatal(err)
	}
	repos := repo.NewStore(pool, box)
	if err := repos.Create(ctx, &repo.Repository{Name: "live", Format: "npm", Type: "proxy", BlobStore: blob.DefaultStore,
		Proxy: &repo.Proxy{URL: base}}, audit.Entry{Actor: "test"}); err != nil {
		t.Fatal(err)
	}
	rp, _ := repos.Get(ctx, "live")

	// Outbound settings as this machine's environment describes them.
	out := Outbound{ProxyURL: os.Getenv("HTTPS_PROXY")}
	for _, h := range strings.Split(os.Getenv("NO_PROXY"), ",") {
		if h = strings.TrimSpace(h); h != "" {
			out.NoProxy = append(out.NoProxy, h)
		}
	}
	assets := asset.NewStore(pool, blobs)
	f := NewFetcher(slog.New(slog.NewTextHandler(os.Stderr, nil)), repos, assets, blobs, out)

	start := time.Now()
	res, err := f.Fetch(ctx, Request{Repo: rp, Path: path, Kind: "metadata"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	first := time.Since(start)
	rc, err := assets.Open(ctx, res.Asset)
	if err != nil {
		t.Fatal(err)
	}
	n, _ := io.Copy(io.Discard, rc)
	rc.Close()
	start = time.Now()
	again, err := f.Fetch(ctx, Request{Repo: rp, Path: path, Kind: "metadata"})
	if err != nil || again.Asset.SHA256 != res.Asset.SHA256 {
		t.Fatalf("cache hit: %v", err)
	}
	t.Logf("fetched %d bytes (%s, sha256 %s…) in %v; cache hit in %v", n, res.Asset.ContentType, res.Asset.SHA256[:12], first, time.Since(start))
}
