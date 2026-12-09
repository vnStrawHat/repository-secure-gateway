package maven

import (
	"net/http"
	"strings"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/format"
	"rsg/internal/repository/upstream"
	"rsg/internal/supplychain/policy"
)

func (m *Module) get(rc *format.RequestContext, p Path, w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	svc := rc.Svc
	// Metadata and its checksums are served from the (filtered, merged)
	// document, so they always agree with each other.
	if p.Kind == "metadata" || (p.Kind == "checksum" && p.StorageKind() == "metadata") {
		target := rc.Path
		if p.Kind == "checksum" {
			target = p.Target
		}
		doc, err := m.metadata(ctx, rc, target)
		if err != nil {
			svc.WriteError(w, r, err)
			return
		}
		if p.Kind == "metadata" {
			format.ServeBytes(w, r, "application/xml", doc.etag, doc.modified, doc.body)
			return
		}
		sum, err := Checksum(p.Algo, doc.body)
		if err != nil {
			svc.WriteError(w, r, format.ErrNotFound)
			return
		}
		format.ServeBytes(w, r, "text/plain", "", doc.modified, []byte(sum))
		return
	}

	var check upstream.Check // proxied artifacts must match the upstream's .sha1 (spec 032)
	if p.Kind == "artifact" {
		check.Sidecar = rc.Path + ".sha1"
	}
	a, holder, err := svc.LocateVerified(ctx, rc.Repo, rc.Path, p.StorageKind(), p.Coord, check)
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	if p.Kind == "artifact" && p.Payload && p.Coord != nil {
		d, err := svc.Enforce(r, rc, holder, *p.Coord)
		if err != nil {
			svc.WriteError(w, r, err)
			return
		}
		if d.Action == policy.Block {
			httpjson.Error(w, http.StatusForbidden, "blocked by policy: "+strings.Join(d.Reasons, "; "), nil)
			return
		}
	}
	svc.ServeAsset(w, r, rc, holder, a)
}
