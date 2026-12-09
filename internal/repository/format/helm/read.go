package helm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/format"
	"rsg/internal/repository/repo"
	"rsg/internal/repository/upstream"
	"rsg/internal/storage/asset"
	"rsg/internal/supplychain/policy"
)

const maxIndex = 128 << 20

// parsed keeps each leaf's parsed index by the stored copy's sha256: public
// indexes are tens of MB of YAML.
var parsed = struct {
	mu sync.Mutex
	m  map[int64][2]any // sha256, Index
}{m: map[int64][2]any{}}

// leafIndex is a hosted repository's stored index or a proxy's cached
// upstream index; an empty index when there is none.
func leafIndex(ctx context.Context, svc *format.Services, l *repo.Repository) (Index, error) {
	var a *asset.Asset
	var err error
	if l.Type == "hosted" {
		a, err = svc.Assets.Get(ctx, l.ID, indexPath)
		if errors.Is(err, asset.ErrNotFound) {
			return Index{}, nil
		}
	} else {
		var res upstream.Result
		res, err = svc.Fetcher.Fetch(ctx, upstream.Request{Repo: l, Path: indexPath, Kind: "metadata"})
		switch {
		case errors.Is(err, upstream.ErrNotFound), errors.Is(err, upstream.ErrBlocked):
			return Index{}, nil
		case err == nil:
			a = res.Asset
		}
	}
	if err != nil {
		return nil, err
	}
	if a.Size > maxIndex {
		return nil, &upstream.Unavailable{Repo: l.Name, Reason: "index over 128 MiB"}
	}
	parsed.mu.Lock()
	c, ok := parsed.m[l.ID]
	parsed.mu.Unlock()
	if ok && c[0] == a.SHA256 {
		return c[1].(Index), nil
	}
	b, err := svc.ReadAll(ctx, a)
	if err != nil {
		return nil, err
	}
	idx, err := ParseIndex(b)
	if err != nil {
		return nil, &upstream.Unavailable{Repo: l.Name, Reason: "index does not parse", Cause: err}
	}
	parsed.mu.Lock()
	parsed.m[l.ID] = [2]any{a.SHA256, idx}
	parsed.mu.Unlock()
	return idx, nil
}

// serveIndex merges the leaves' indexes, each filtered by its own policy;
// the first leaf wins for a name and version. A scoped principal sees only
// charts whose archive path is in scope.
// ponytail: filtered and rendered per request; cache by leaf hashes and policy state if large proxies make it slow.
func serveIndex(rc *format.RequestContext, w http.ResponseWriter, r *http.Request) {
	ctx, svc := r.Context(), rc.Svc
	leaves, err := svc.Leaves(ctx, rc.Repo)
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	merged, seen := Index{}, map[string]bool{}
	var unavailable error
	served := false
	for _, l := range leaves {
		idx, err := leafIndex(ctx, svc, l)
		if errors.Is(err, format.ErrUnavailable) {
			unavailable = errors.Join(unavailable, err)
			continue
		}
		if err != nil {
			svc.WriteError(w, r, err)
			return
		}
		served = true
		for name, list := range idx {
			vs := make([]string, len(list))
			for i, e := range list {
				vs[i] = e.Version
			}
			ds, err := svc.Policy.Filter(ctx, format.Target(l), "", name, vs)
			if err != nil {
				svc.WriteError(w, r, err)
				return
			}
			for _, e := range list {
				k := name + "\x00" + e.Version
				if d, ok := ds[e.Version]; seen[k] || ok && d.Action == policy.Block {
					continue
				}
				seen[k] = true
				if p := chartPath(name, e.Version); can(rc, "read", p) || can(rc, "browse", p) {
					merged[name] = append(merged[name], e)
				}
			}
		}
	}
	if !served && unavailable != nil {
		svc.WriteError(w, r, unavailable)
		return
	}
	b, err := Render(merged, time.Now())
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	sum := sha256.Sum256(b)
	format.ServeBytes(w, r, "application/json", hex.EncodeToString(sum[:]), time.Now(), b)
}

var hexDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

// leafChart finds a chart archive in one leaf. A proxy downloads it from
// the URL its upstream index lists, checked against the entry's digest.
func leafChart(ctx context.Context, svc *format.Services, l *repo.Repository, name, ver string, coord *asset.Coord) (*asset.Asset, error) {
	path := chartPath(name, ver)
	if l.Type == "hosted" {
		a, err := svc.Assets.Get(ctx, l.ID, path)
		if errors.Is(err, asset.ErrNotFound) {
			return nil, format.ErrNotFound
		}
		return a, err
	}
	idx, err := leafIndex(ctx, svc, l)
	if err != nil {
		return nil, err
	}
	e := idx.find(name, ver)
	if e == nil {
		return nil, format.ErrNotFound
	}
	base, err := url.Parse(strings.TrimRight(l.Proxy.URL, "/") + indexPath)
	if err != nil {
		return nil, err
	}
	ref, err := url.Parse(e.URLs[0])
	if err != nil {
		return nil, format.ErrNotFound
	}
	var want upstream.Digests
	if d := strings.ToLower(strings.TrimPrefix(e.Digest, "sha256:")); hexDigest.MatchString(d) {
		want.SHA256 = d
	}
	res, err := svc.Fetcher.Fetch(ctx, upstream.Request{Repo: l, Path: path, Kind: "artifact", Coord: coord,
		URL: base.ResolveReference(ref).String(), Check: upstream.Check{Want: want}})
	switch {
	case errors.Is(err, upstream.ErrNotFound), errors.Is(err, upstream.ErrBlocked):
		return nil, format.ErrNotFound
	case err != nil:
		return nil, err
	}
	return res.Asset, nil
}

func serveChart(rc *format.RequestContext, name, ver string, w http.ResponseWriter, r *http.Request) {
	ctx, svc := r.Context(), rc.Svc
	leaves, err := svc.Leaves(ctx, rc.Repo)
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	coord := asset.Coord{Name: name, Version: ver}
	var unavailable error
	for _, l := range leaves {
		a, err := leafChart(ctx, svc, l, name, ver, &coord)
		switch {
		case errors.Is(err, format.ErrUnavailable):
			unavailable = errors.Join(unavailable, err)
			continue
		case errors.Is(err, format.ErrNotFound):
			continue
		case err != nil:
			svc.WriteError(w, r, err)
			return
		}
		d, err := svc.Enforce(r, rc, l, coord)
		if err != nil {
			svc.WriteError(w, r, err)
			return
		}
		if d.Action == policy.Block {
			httpjson.Error(w, http.StatusForbidden, "blocked by policy: "+strings.Join(d.Reasons, "; "), nil)
			return
		}
		svc.ServeAsset(w, r, rc, l, a)
		return
	}
	if unavailable != nil {
		svc.WriteError(w, r, unavailable)
		return
	}
	svc.WriteError(w, r, format.ErrNotFound)
}
