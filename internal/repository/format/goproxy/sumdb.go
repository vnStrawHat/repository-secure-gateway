package goproxy

import (
	"errors"
	"net/http"
	"strings"

	"rsg/internal/repository/format"
	"rsg/internal/repository/upstream"
)

// sumDBHosts are the public checksum databases reached directly: public
// module proxies do not serve /sumdb/ themselves. The name comes from the
// client, so only these hosts are contacted (no request forgery); other names
// go to the upstream proxy, which may serve them.
var sumDBHosts = map[string]bool{"sum.golang.org": true, "sum.golang.google.cn": true}

// sumdb forwards a checksum database request through the first proxy leaf
// that answers it (cached like any other upstream file).
func (m *Module) sumdb(rc *format.RequestContext, p Path, w http.ResponseWriter, r *http.Request) {
	ctx, svc := r.Context(), rc.Svc
	name, rest, _ := strings.Cut(strings.TrimPrefix(rc.Path, "/sumdb/"), "/")
	direct := ""
	if sumDBHosts[name] {
		direct = "https://" + name + "/" + rest
		if rest == "supported" {
			w.WriteHeader(http.StatusOK) // the gateway itself forwards this database
			return
		}
	}
	leaves, err := svc.Leaves(ctx, rc.Repo)
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	var unavailable error
	for _, l := range leaves {
		res, ferr := svc.Fetcher.Fetch(ctx, upstream.Request{Repo: l, Path: rc.Path, Kind: p.StorageKind(rc.Path), URL: direct})
		switch {
		case ferr == nil:
			svc.ServeAsset(w, r, rc, l, res.Asset)
			return
		case errors.Is(ferr, upstream.ErrUnavailable):
			unavailable = errors.Join(unavailable, ferr)
		case !errors.Is(ferr, upstream.ErrNotFound) && !errors.Is(ferr, upstream.ErrBlocked):
			svc.WriteError(w, r, ferr)
			return
		}
	}
	if unavailable == nil {
		unavailable = format.ErrNotFound
	}
	svc.WriteError(w, r, unavailable)
}
