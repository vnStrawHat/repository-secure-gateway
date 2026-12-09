package api

import (
	"errors"
	"net/http"
	"strings"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/format"
	"rsg/internal/repository/format/docker"
	"rsg/internal/security/audit"
	"rsg/internal/security/auth"
)

// imageScans reports the scans of a Docker tag or digest (spec 030).
func (a *API) imageScans(w http.ResponseWriter, r *http.Request) {
	rp, ok := a.visible(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	image, ref := q.Get("image"), q.Get("ref")
	switch {
	case rp.Format != "docker":
		httpjson.Error(w, http.StatusUnprocessableEntity, "image scans exist only for Docker repositories", nil)
		return
	case image == "" || ref == "" || strings.Contains(image, "..") || strings.ContainsAny(ref, "/"):
		httpjson.Error(w, http.StatusUnprocessableEntity, "image and ref are required", nil)
		return
	case a.registry == nil || !canSeePath(auth.From(r.Context()), rp, "/"+image+"/manifests/"+ref): // content scope (spec 034)
		httpjson.Error(w, http.StatusNotFound, "image not found", nil)
		return
	}
	rep, err := a.registry.Report(r.Context(), rp, image, ref)
	if errors.Is(err, format.ErrNotFound) {
		httpjson.Error(w, http.StatusNotFound, "image not found", nil)
		return
	}
	if err != nil {
		a.internal(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, rep)
}

// rescanImage queues a new scan of an image manifest held by the repository.
func (a *API) rescanImage(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("repositories", "edit")) {
		return
	}
	rp, ok := a.visible(w, r)
	if !ok {
		return
	}
	hex, found := strings.CutPrefix(r.PathValue("digest"), "sha256:")
	if !found || !docker.IsDigest("sha256:"+hex) {
		httpjson.Error(w, http.StatusUnprocessableEntity, "digest must be sha256:<hex>", nil)
		return
	}
	if rp.Format != "docker" || rp.Type == "group" {
		httpjson.Error(w, http.StatusConflict, "only hosted and proxy Docker repositories hold images", nil)
		return
	}
	ctx := r.Context()
	var stored bool
	if err := a.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM asset WHERE repo_id = $1 AND sha256 = $2 AND path LIKE '/%/manifests/%')`,
		rp.ID, hex).Scan(&stored); err != nil {
		a.internal(w, r, err)
		return
	}
	if !stored || a.registry == nil {
		httpjson.Error(w, http.StatusNotFound, "image not found", nil)
		return
	}
	if err := a.registry.Rescan(ctx, rp, hex); err != nil {
		a.internal(w, r, err)
		return
	}
	if err := audit.Write(ctx, a.pool, auth.AuditEntry(r, "image.rescan", "repository", rp.Name, map[string]any{"digest": "sha256:" + hex})); err != nil {
		a.internal(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}
