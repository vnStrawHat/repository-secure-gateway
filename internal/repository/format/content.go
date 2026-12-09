package format

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"rsg/internal/platform/server"
	"rsg/internal/repository/repo"
	"rsg/internal/repository/upstream"
	"rsg/internal/storage/asset"
)

// Locate finds path in r: a hosted repo's stored asset, a proxy repo's
// fetched one (kind picks the TTL), or for a group the first member (in
// order, nested groups expanded) that has it. It returns the asset and the
// repository holding it; ErrNotFound or ErrUnavailable when none does.
func (s *Services) Locate(ctx context.Context, r *repo.Repository, path, kind string, coord *asset.Coord) (*asset.Asset, *repo.Repository, error) {
	return s.LocateVerified(ctx, r, path, kind, coord, upstream.Check{})
}

// LocateVerified is Locate where a proxy download must pass check before it
// is stored.
func (s *Services) LocateVerified(ctx context.Context, r *repo.Repository, path, kind string, coord *asset.Coord, check upstream.Check) (*asset.Asset, *repo.Repository, error) {
	leaves, err := s.Leaves(ctx, r)
	if err != nil {
		return nil, nil, err
	}
	var unavailable error
	for _, l := range leaves {
		a, err := s.locateIn(ctx, l, path, kind, coord, check)
		switch {
		case err == nil:
			return a, l, nil
		case errors.Is(err, ErrUnavailable):
			unavailable = errors.Join(unavailable, err)
		case !errors.Is(err, ErrNotFound):
			return nil, nil, err
		}
	}
	if unavailable != nil {
		return nil, nil, unavailable
	}
	return nil, nil, ErrNotFound
}

func (s *Services) locateIn(ctx context.Context, r *repo.Repository, path, kind string, coord *asset.Coord, check upstream.Check) (*asset.Asset, error) {
	if r.Type == "hosted" {
		a, err := s.Assets.Get(ctx, r.ID, path)
		if errors.Is(err, asset.ErrNotFound) {
			return nil, ErrNotFound
		}
		return a, err
	}
	res, err := s.Fetcher.Fetch(ctx, upstream.Request{Repo: r, Path: path, Kind: kind, Coord: coord, Check: check})
	switch {
	case errors.Is(err, upstream.ErrNotFound), errors.Is(err, upstream.ErrBlocked):
		return nil, ErrNotFound
	case err != nil:
		return nil, err
	}
	return res.Asset, nil
}

// Stored returns the asset at path for a write policy check: an asset
// whose content (blob) is gone counts as not stored (asset.ErrNotFound), so
// it can be uploaded again under allow_once (spec 052).
func (s *Services) Stored(ctx context.Context, repoID int64, path string) (*asset.Asset, error) {
	a, err := s.Assets.Get(ctx, repoID, path)
	if err != nil {
		return nil, err
	}
	in, ok := s.Blobs.ByID(a.StoreID)
	if !ok {
		return a, nil
	}
	ok, err = in.Store.Exists(ctx, a.SHA256)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, asset.ErrNotFound
	}
	return a, nil
}

// ReadAll returns a stored asset's content (for metadata the module rewrites).
func (s *Services) ReadAll(ctx context.Context, a *asset.Asset) ([]byte, error) {
	rc, err := s.Assets.Open(ctx, a)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

// ServeAsset writes a (Range, HEAD, conditional requests on the sha256
// ETag) and records a download for artifacts fetched with GET.
func (s *Services) ServeAsset(w http.ResponseWriter, r *http.Request, rc *RequestContext, holder *repo.Repository, a *asset.Asset) {
	body, err := s.Assets.Open(r.Context(), a)
	if err != nil {
		s.WriteError(w, r, err)
		return
	}
	defer body.Close()
	ct := a.ContentType
	if ct == "" {
		ct = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ct)
	inert(w)
	w.Header().Set("ETag", `"`+a.SHA256+`"`)
	// Last-Modified: last_verified moves with every overwrite (created_at
	// does not), so If-Modified-Since never confirms replaced content.
	http.ServeContent(w, r, "", a.LastVerified, body)
	if a.Kind == "artifact" && a.ComponentID != nil && r.Method == http.MethodGet { // component files only
		s.recordDownload(r, rc, a)
	}
}

// inert keeps served content from running in the browser: repositories
// share the web UI's origin, so an uploaded .html or .svg would otherwise
// run script as whoever opens its link. Package clients ignore both headers.
func inert(w http.ResponseWriter) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox")
}

// ServeBytes writes generated content (merged or filtered metadata).
func ServeBytes(w http.ResponseWriter, r *http.Request, contentType, etag string, modified time.Time, b []byte) {
	w.Header().Set("Content-Type", contentType)
	inert(w)
	if etag != "" {
		w.Header().Set("ETag", `"`+etag+`"`)
	}
	http.ServeContent(w, r, "", modified, bytes.NewReader(b))
}

// recordDownload is best-effort and off the request path.
func (s *Services) recordDownload(r *http.Request, rc *RequestContext, a *asset.Asset) {
	if rc.NoRecord {
		return
	}
	var uid *int64
	if p := rc.Principal; p != nil && !p.Anonymous {
		id := p.UserID
		uid = &id
	}
	ip := ""
	if addr := server.ClientIP(r.Context()); addr.IsValid() {
		ip = addr.String()
	}
	ctx := context.WithoutCancel(r.Context())
	go func() {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := s.Assets.RecordDownload(ctx, a, uid, ip); err != nil {
			s.Log.Warn("download log write failed", "err", err)
		}
	}()
}

// Store streams body into r's blob store and writes the asset.
func (s *Services) Store(ctx context.Context, r *repo.Repository, path, kind, contentType string, coord *asset.Coord, body io.Reader) (*asset.Asset, error) {
	in, ok := s.Blobs.ByID(r.BlobStoreID)
	if !ok {
		return nil, errors.New("blob store of " + r.Name + " is not configured")
	}
	tw, err := in.Store.Create(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(tw, body); err != nil {
		tw.Abort()
		return nil, err
	}
	return s.Assets.Put(ctx, r.ID, r.BlobStoreID, path, kind, contentType, coord, tw)
}
