package upstream

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"rsg/internal/repository/repo"
	"rsg/internal/storage/asset"
	"rsg/internal/storage/blob"
)

var (
	ErrNotFound    = errors.New("not found upstream") // 404 now or within the negative TTL
	ErrBlocked     = errors.New("blocked by path filter")
	ErrUnavailable = errors.New("upstream unavailable") // error and no cached copy
)

// Request asks for one path of a proxy repository.
type Request struct {
	Repo  *repo.Repository // type proxy, as returned by repo.Store.Get
	Path  string           // inside the repo, starts with "/"
	Kind  string           // "metadata" (metadata TTL) | "artifact" (content TTL)
	Coord *asset.Coord     // stored with the asset
	// URL, when set, is fetched instead of the proxy URL + Path (files an
	// index lists on another host). Path stays the cache key. http(s) only;
	// upstream credentials go only to the proxy URL's host.
	URL string
	// Accept, when set, is sent as the Accept header (registry manifests).
	Accept string
	// Check verifies the download before it is stored (spec 032).
	Check Check
}

// Result is the stored asset. Stale: served from cache after an upstream error.
type Result struct {
	Asset *asset.Asset
	Stale bool
}

// flightTimeout bounds one upstream download, detached from the caller.
const flightTimeout = 30 * time.Minute

// Fetcher gets proxy repository content from upstream (spec 010).
type Fetcher struct {
	log    *slog.Logger
	repos  *repo.Store
	assets *asset.Store
	blobs  *blob.Manager

	now         func() time.Time
	retryDelays []time.Duration // one entry per retry
	idleTimeout time.Duration   // longest pause in an upstream body

	sf  singleflight.Group
	neg negCache
	brk breakers
	m   metrics

	mu      sync.Mutex
	out     Outbound
	outVer  int
	clients map[int64]*repoClient
}

func NewFetcher(log *slog.Logger, repos *repo.Store, assets *asset.Store, blobs *blob.Manager, out Outbound) *Fetcher {
	return &Fetcher{
		log: log, repos: repos, assets: assets, blobs: blobs, out: out,
		now:         time.Now,
		retryDelays: []time.Duration{200 * time.Millisecond, 800 * time.Millisecond},
		idleTimeout: defaultIdleTimeout,
		clients:     map[int64]*repoClient{},
		m:           newMetrics(),
	}
}

// Fetch returns req.Path from the cache when fresh, else from upstream (one
// call per repo and path however many requests wait), storing it.
func (f *Fetcher) Fetch(ctx context.Context, req Request) (Result, error) {
	rp := req.Repo
	if rp.Type != "proxy" || rp.Proxy == nil {
		return Result{}, fmt.Errorf("upstream: repository %s is not a proxy", rp.Name)
	}
	if !rp.Proxy.PathFilter.Allows(req.Path) {
		return Result{}, ErrBlocked
	}
	cached, err := f.cached(ctx, rp.ID, req.Path)
	if err != nil {
		return Result{}, err
	}
	if cached != nil && f.fresh(rp, req.Kind, cached) {
		f.count(rp.Name, "hit")
		return Result{Asset: cached}, nil
	}
	if f.neg.hit(rp, req.Path, f.now()) {
		f.count(rp.Name, "negative")
		return Result{}, ErrNotFound
	}
	if !f.brk.allow(rp.ID, f.now()) {
		return f.stale(rp.Name, cached, unavailable(rp.Name, "circuit open after repeated failures, next try in "+f.brk.retryIn(rp.ID, f.now()).String(), nil))
	}
	ch := f.sf.DoChan(strconv.FormatInt(rp.ID, 10)+":"+req.Path, func() (any, error) {
		fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), flightTimeout)
		defer cancel()
		return f.flight(fctx, req)
	})
	var r singleflight.Result
	select {
	case r = <-ch:
	case <-ctx.Done(): // the client left; the flight goes on for the cache
		return Result{}, ctx.Err()
	}
	if r.Err != nil {
		return f.stale(rp.Name, cached, r.Err)
	}
	f.count(rp.Name, "miss")
	return Result{Asset: r.Val.(*asset.Asset)}, nil
}

func (f *Fetcher) cached(ctx context.Context, repoID int64, path string) (*asset.Asset, error) {
	a, err := f.assets.Get(ctx, repoID, path)
	if errors.Is(err, asset.ErrNotFound) {
		return nil, nil
	}
	return a, err
}

func (f *Fetcher) fresh(rp *repo.Repository, kind string, a *asset.Asset) bool {
	// Invalidated (spec 050), whatever the TTL: metadata, every raw file (raw
	// has no metadata, and its files can change upstream), and artifacts with
	// a validator (asking costs one request, spec 051). An artifact without
	// one could only be checked by downloading it again: it keeps its TTL.
	if inv := rp.CacheInvalidatedAt; inv != nil && a.LastVerified.Before(*inv) &&
		(kind == "metadata" || rp.Format == "raw" || a.UpstreamETag != "" || a.UpstreamModified != "") {
		return false
	}
	ttl := rp.Proxy.ContentTTLMinutes
	if kind == "metadata" {
		ttl = rp.Proxy.MetadataTTLMinutes
	}
	return ttl == -1 || f.now().Before(a.LastVerified.Add(time.Duration(ttl)*time.Minute))
}

// stale serves the cached copy after an upstream error, if there is one.
func (f *Fetcher) stale(rp string, cached *asset.Asset, err error) (Result, error) {
	if cached != nil && errors.Is(err, ErrUnavailable) {
		f.count(rp, "stale")
		return Result{Asset: cached, Stale: true}, nil
	}
	if errors.Is(err, ErrNotFound) {
		f.count(rp, "not_found")
	} else {
		f.count(rp, "error")
	}
	return Result{}, err
}

// flight is the singleflight leader: one upstream GET, stored on 200; on
// 304 the stale copy is confirmed (spec 051).
func (f *Fetcher) flight(ctx context.Context, req Request) (*asset.Asset, error) {
	rp := req.Repo
	// A flight that finished just before this one started may have stored it.
	prev, err := f.cached(ctx, rp.ID, req.Path)
	if err != nil || (prev != nil && f.fresh(rp, req.Kind, prev)) {
		return prev, err
	}
	c, err := f.client(rp)
	if err != nil {
		return nil, err
	}
	target := strings.TrimRight(rp.Proxy.URL, "/") + req.Path
	if req.URL != "" {
		if u, err := url.Parse(req.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, fmt.Errorf("%w: %s%s: bad upstream URL %q", ErrNotFound, rp.Name, req.Path, req.URL)
		}
		target = req.URL
	}
	rctx, rcancel := context.WithCancel(ctx)
	defer rcancel()
	resp, err := f.get(rctx, c, target, req.Accept, f.confirmable(ctx, prev))
	if err != nil {
		f.record(ctx, rp, false)
		return nil, unavailable(rp.Name, connReason(err), fmt.Errorf("%s: %w", req.Path, err))
	}
	defer drain(resp)
	etag, modified := resp.Header.Get("ETag"), resp.Header.Get("Last-Modified")
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotModified:
		if prev == nil {
			f.record(ctx, rp, false)
			return nil, unavailable(rp.Name, statusReason(resp.StatusCode), errors.New(req.Path))
		}
		f.record(ctx, rp, true)
		if etag == "" { // a 304 may leave out what did not change
			etag = prev.UpstreamETag
		}
		if modified == "" {
			modified = prev.UpstreamModified
		}
		return prev, f.assets.MarkVerified(ctx, prev, etag, modified)
	case http.StatusNotFound, http.StatusGone:
		// Upstream answered: not a breaker failure.
		f.record(ctx, rp, true)
		f.neg.add(rp, req.Path, f.now())
		return nil, ErrNotFound
	default:
		f.record(ctx, rp, false)
		return nil, unavailable(rp.Name, statusReason(resp.StatusCode), errors.New(req.Path))
	}
	in, ok := f.blobs.ByID(rp.BlobStoreID)
	if !ok {
		return nil, fmt.Errorf("upstream: %s: blob store %d not configured", rp.Name, rp.BlobStoreID)
	}
	tw, err := in.Store.Create(ctx)
	if err != nil {
		return nil, err
	}
	sums := newSums(req.Check)
	body := newIdleReader(resp.Body, f.idleTimeout, rcancel)
	n, err := io.Copy(io.MultiWriter(tw, sums), body)
	body.stop()
	f.m.bytes.WithLabelValues(rp.Name).Add(float64(n))
	if err != nil {
		tw.Abort()
		f.record(ctx, rp, false)
		reason := "connection lost while downloading"
		if rctx.Err() != nil && ctx.Err() == nil {
			reason = "upstream sent no data for " + f.idleTimeout.String()
		} else if ctx.Err() != nil {
			reason = "upstream timed out"
		}
		return nil, unavailable(rp.Name, reason, fmt.Errorf("%s: %w", req.Path, err))
	}
	if err := f.verify(ctx, c, req, sums.digests()); err != nil {
		tw.Abort()
		f.log.WarnContext(ctx, "upstream content does not match its checksum; not stored", "repo", rp.Name, "path", req.Path, "err", err)
		return nil, unavailable(rp.Name, "content does not match its checksum", fmt.Errorf("%s: %w", req.Path, err))
	}
	f.record(ctx, rp, true)
	a, err := f.assets.Put(ctx, rp.ID, in.ID, req.Path, req.Kind, resp.Header.Get("Content-Type"), req.Coord, tw)
	if err == nil && (etag != "" || modified != "") {
		err = f.assets.MarkVerified(ctx, a, etag, modified)
	}
	return a, err
}

// confirmable is the stale copy a conditional GET may confirm: one with
// validators whose stored content is still there. A copy whose blob is
// gone (a restore from mismatched backups) is downloaded again instead.
func (f *Fetcher) confirmable(ctx context.Context, a *asset.Asset) *asset.Asset {
	if a == nil || (a.UpstreamETag == "" && a.UpstreamModified == "") {
		return nil
	}
	in, ok := f.blobs.ByID(a.StoreID)
	if !ok {
		return nil
	}
	if ok, err := in.Store.Exists(ctx, a.SHA256); err != nil || !ok {
		return nil
	}
	return a
}
