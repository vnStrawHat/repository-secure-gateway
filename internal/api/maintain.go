package api

import (
	"errors"
	"net/http"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/maintain"
	"rsg/internal/security/auth"
)

// invalidateCache: proxy, or every proxy behind a group (spec 050).
func (a *API) invalidateCache(w http.ResponseWriter, r *http.Request) {
	rp, ok := a.visible(w, r)
	if !ok || !need(w, r, repoPerm("repo-admin", rp, "edit")) {
		return
	}
	proxies, err := a.maintain.InvalidateCache(r.Context(), rp.Name, auth.AuditEntry(r, "", "", "", nil))
	if a.maintainErr(w, r, err) {
		httpjson.Write(w, http.StatusOK, map[string]any{"proxies": proxies})
	}
}

// rebuildMetadata queues the rebuild of a proxy's or hosted repository's metadata (spec 050).
func (a *API) rebuildMetadata(w http.ResponseWriter, r *http.Request) {
	rp, ok := a.visible(w, r)
	if !ok || !need(w, r, repoPerm("repo-admin", rp, "edit")) {
		return
	}
	var in struct {
		CheckContent bool `json:"check_content"`
	}
	if r.ContentLength != 0 && !httpjson.Decode(w, r, &in) {
		return
	}
	id, checks, err := a.maintain.StartRebuild(r.Context(), rp.Name, in.CheckContent, auth.AuditEntry(r, "", "", "", nil))
	if a.maintainErr(w, r, err) {
		httpjson.Write(w, http.StatusAccepted, map[string]any{"id": id, "type": maintain.JobType, "check_content": checks})
	}
}

// maintainErr answers err; true when there is none.
func (a *API) maintainErr(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case errors.Is(err, maintain.ErrNotFound):
		httpjson.Error(w, http.StatusNotFound, err.Error(), nil)
	case errors.Is(err, maintain.ErrNotApplicable):
		httpjson.Error(w, http.StatusConflict, err.Error(), nil)
	case err != nil:
		a.internal(w, r, err)
	default:
		return true
	}
	return false
}
