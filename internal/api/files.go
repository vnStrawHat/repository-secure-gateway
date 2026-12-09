package api

import (
	"errors"
	"net/http"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/repo"
	"rsg/internal/security/audit"
	"rsg/internal/security/auth"
	"rsg/internal/security/authz"
	"rsg/internal/storage/asset"
)

// deletable reports whether one stored file of rp is a unit that may go alone
// (spec 069): a proxy's cached file is fetched again when asked for, and a raw
// file belongs to no index. Elsewhere a lone file missing from a version or an
// index is a state no client of the format can produce; Docker images hold
// their layers by reference. An offline repository answers no client, so it
// loses nothing here either.
func deletable(rp *repo.Repository) bool {
	return rp.Status != "offline" && ((rp.Type == "proxy" && rp.Format != "docker") || (rp.Type == "hosted" && rp.Format == "raw"))
}

// deletePerm is the permission a format's own delete asks for on that path.
func deletePerm(rp *repo.Repository, path string) authz.Perm {
	return authz.Perm{Type: "repo", Format: rp.Format, Repo: rp.Name, Action: "delete", Path: path}
}

// deleteFile removes one stored file of a repository, and its version when
// that was its last file. The blob is left to blob-gc.
func (a *API) deleteFile(w http.ResponseWriter, r *http.Request) {
	rp, ok := a.visible(w, r)
	if !ok {
		return
	}
	path := r.URL.Query().Get("path")
	switch {
	case path == "":
		httpjson.Error(w, http.StatusUnprocessableEntity, "path is required", nil)
		return
	case !deletable(rp):
		httpjson.Error(w, http.StatusConflict, "a single file is deleted only from a proxy's cache (not Docker) or a hosted raw repository, while it is not offline", nil)
		return
	case !need(w, r, deletePerm(rp, path)):
		return
	}
	err := asset.NewStore(a.pool, a.blobs).Delete(r.Context(), rp.ID, path)
	if errors.Is(err, asset.ErrNotFound) {
		httpjson.Error(w, http.StatusNotFound, "nothing stored at this path", nil)
		return
	}
	if err != nil {
		a.internal(w, r, err)
		return
	}
	if err := audit.Write(r.Context(), a.pool, auth.AuditEntry(r, "content.delete", "asset", rp.Name+path, nil)); err != nil {
		a.log.ErrorContext(r.Context(), "audit write failed", "err", err)
	}
	w.WriteHeader(http.StatusNoContent)
}
