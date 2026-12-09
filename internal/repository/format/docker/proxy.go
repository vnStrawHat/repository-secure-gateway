package docker

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"rsg/internal/repository/format"
	"rsg/internal/repository/repo"
	"rsg/internal/repository/upstream"
	"rsg/internal/storage/asset"
)

// publicHub is the registry whose official images live under "library/".
const publicHub = "registry-1.docker.io"

// upstreamImage is the image name to ask l's upstream for.
func upstreamImage(l *repo.Repository, image string) string {
	if u, err := url.Parse(l.Proxy.URL); err == nil && u.Host == publicHub && !strings.Contains(image, "/") {
		return "library/" + image
	}
	return image
}

// locate finds path (inside the repo, "/<image>/...") in the first leaf of
// rp that has it. Proxies fetch it from their upstream; a content-addressed
// ref (digest != "") is verified and discarded on mismatch.
func (m *Module) locate(ctx context.Context, rp *repo.Repository, image, path, kind, digest string, coord *asset.Coord) (*asset.Asset, *repo.Repository, error) {
	leaves, err := m.svc.Leaves(ctx, rp)
	if err != nil {
		return nil, nil, err
	}
	var unavailable error
	for _, l := range leaves {
		a, lerr := m.leaf(ctx, l, image, path, kind, digest, coord)
		switch {
		case lerr == nil:
			return a, l, nil
		case errors.Is(lerr, format.ErrUnavailable):
			unavailable = errors.Join(unavailable, lerr)
		case !errors.Is(lerr, format.ErrNotFound):
			return nil, nil, lerr
		}
	}
	if unavailable != nil {
		return nil, nil, unavailable
	}
	return nil, nil, format.ErrNotFound
}

func (m *Module) leaf(ctx context.Context, l *repo.Repository, image, path, kind, digest string, coord *asset.Coord) (*asset.Asset, error) {
	if l.Type == "hosted" {
		a, err := m.svc.Assets.Get(ctx, l.ID, path)
		if errors.Is(err, asset.ErrNotFound) {
			return nil, format.ErrNotFound
		}
		return a, err
	}
	req := upstream.Request{Repo: l, Path: path, Kind: kind, Coord: coord,
		URL: strings.TrimRight(l.Proxy.URL, "/") + "/v2/" + upstreamImage(l, image) + strings.TrimPrefix(path, "/"+image)}
	if strings.Contains(path, "/manifests/") {
		req.Accept = strings.Join(ManifestMediaTypes, ", ")
	}
	if hex, ok := strings.CutPrefix(digest, "sha256:"); ok { // checked before the store (spec 032)
		req.Check.Want.SHA256 = hex
	}
	res, err := m.svc.Fetcher.Fetch(ctx, req)
	switch {
	case errors.Is(err, upstream.ErrNotFound), errors.Is(err, upstream.ErrBlocked):
		return nil, format.ErrNotFound
	case err != nil:
		return nil, err
	}
	if digest != "" && "sha256:"+res.Asset.SHA256 != digest {
		m.svc.Log.WarnContext(ctx, "upstream content does not match its digest; discarded", "repo", l.Name, "path", path)
		if err := m.svc.Assets.Delete(ctx, l.ID, path); err != nil {
			m.svc.Log.ErrorContext(ctx, "discarding mismatched content failed", "err", err)
		}
		return nil, &upstream.Unavailable{Repo: l.Name, Reason: "content does not match its digest"}
	}
	return res.Asset, nil
}
