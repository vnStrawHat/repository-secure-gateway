package api

import (
	"errors"
	"net/http"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/move"
	"rsg/internal/security/auth"
)

func (a *API) moveRepo(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BlobStore string `json:"blob_store"`
	}
	if !need(w, r, sysPerm("repositories", "edit")) || !httpjson.Decode(w, r, &in) {
		return
	}
	err := a.mover.Start(r.Context(), r.PathValue("name"), in.BlobStore, auth.AuditEntry(r, "", "", "", nil))
	switch {
	case errors.Is(err, move.ErrNotFound):
		httpjson.Error(w, http.StatusNotFound, err.Error(), nil)
	case errors.Is(err, move.ErrGroup), errors.Is(err, move.ErrSameStore), errors.Is(err, move.ErrBusy):
		httpjson.Error(w, http.StatusConflict, err.Error(), nil)
	case err != nil:
		a.internal(w, r, err)
	default:
		a.writeProgress(w, r)
	}
}

func (a *API) moveProgress(w http.ResponseWriter, r *http.Request) {
	if need(w, r, sysPerm("repositories", "read")) {
		a.writeProgress(w, r)
	}
}

func (a *API) writeProgress(w http.ResponseWriter, r *http.Request) {
	p, err := a.mover.Progress(r.Context(), r.PathValue("name"))
	if errors.Is(err, move.ErrNotFound) {
		httpjson.Error(w, http.StatusNotFound, err.Error(), nil)
		return
	}
	if err != nil {
		a.internal(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, p)
}
