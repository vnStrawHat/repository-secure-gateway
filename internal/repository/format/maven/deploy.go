package maven

import (
	"errors"
	"net/http"
	"strconv"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/format"
	"rsg/internal/security/audit"
	"rsg/internal/security/auth"
	"rsg/internal/storage/asset"
)

// deploy stores a file uploaded with PUT into a hosted repository (spec 011
// "Deploy"). maven-metadata.xml and its checksums are always writable;
// artifacts follow the write and version policies.
func (m *Module) deploy(rc *format.RequestContext, p Path, w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	svc, rp := rc.Svc, rc.Repo
	// Concurrent deploys of one release all passed the exists check and all
	// won (spec 032 F1): one lock per artifact where allow_once applies. The
	// artifact's metadata takes it too, so a rebuild (spec 050) cannot write
	// over a client's.
	if p.Coord != nil && (p.StorageKind() == "metadata" || rp.Hosted.WritePolicy == "allow_once") {
		defer locks.Lock(strconv.FormatInt(rp.ID, 10) + "/" + p.Coord.Namespace + ":" + p.Coord.Name)()
	}
	_, err := svc.Stored(ctx, rp.ID, rc.Path)
	exists := err == nil
	if err != nil && !errors.Is(err, asset.ErrNotFound) {
		svc.WriteError(w, r, err)
		return
	}
	action := "add"
	if exists {
		action = "edit"
	}
	if !rc.Can(action) {
		if rc.Principal == nil || rc.Principal.Anonymous {
			w.Header().Set("WWW-Authenticate", `Basic realm="rsg"`)
			httpjson.Error(w, http.StatusUnauthorized, "authentication required", nil)
			return
		}
		httpjson.Error(w, http.StatusForbidden, "missing permission to "+action+" in "+rp.Name, nil)
		return
	}

	meta := p.StorageKind() == "metadata"
	h := rp.Hosted
	if p.Coord != nil && p.Coord.Version != "" {
		switch {
		case h.VersionPolicy == "release" && p.Snapshot:
			httpjson.Error(w, http.StatusBadRequest, rp.Name+" accepts release versions only", nil)
			return
		case h.VersionPolicy == "snapshot" && !p.Snapshot:
			httpjson.Error(w, http.StatusBadRequest, rp.Name+" accepts SNAPSHOT versions only", nil)
			return
		}
	}
	if !meta {
		switch {
		case h.WritePolicy == "deny":
			httpjson.Error(w, http.StatusForbidden, rp.Name+" is read-only", nil)
			return
		case h.WritePolicy == "allow_once" && exists:
			// SNAPSHOTs too (spec 034): unique snapshots deploy to new paths.
			httpjson.Error(w, http.StatusConflict, "already deployed; "+rp.Name+" does not allow redeploying a path", nil)
			return
		}
	}

	var coord *asset.Coord
	if p.Kind == "artifact" {
		coord = p.Coord
	}
	a, err := svc.Store(ctx, rp, rc.Path, p.StorageKind(), contentType(rc.Path), coord, r.Body)
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	if p.Kind == "artifact" {
		ev := auth.AuditEntry(r, "content.upload", "asset", rp.Name+rc.Path, map[string]any{"sha256": a.SHA256, "size": a.Size, "overwrite": exists})
		if err := audit.Write(ctx, svc.Pool, ev); err != nil {
			svc.Log.ErrorContext(ctx, "audit write failed", "err", err)
		}
	}
	w.WriteHeader(http.StatusCreated)
}
