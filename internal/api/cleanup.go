package api

import (
	"errors"
	"net/http"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/cleanup"
	"rsg/internal/security/auth"
)

func (a *API) cleanupError(w http.ResponseWriter, r *http.Request, err error) {
	var ve *cleanup.ValidationError
	switch {
	case errors.As(err, &ve):
		httpjson.Error(w, http.StatusUnprocessableEntity, "invalid cleanup policy", ve.Fields)
	case errors.Is(err, cleanup.ErrExists):
		httpjson.Error(w, http.StatusConflict, err.Error(), nil)
	case errors.Is(err, cleanup.ErrNotFound):
		httpjson.Error(w, http.StatusNotFound, err.Error(), nil)
	default:
		a.internal(w, r, err)
	}
}

func (a *API) listCleanup(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("repositories", "read")) {
		return
	}
	out, err := a.cleanup.List(r.Context())
	if err != nil {
		a.internal(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, out)
}

func (a *API) getCleanup(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("repositories", "read")) {
		return
	}
	p, err := a.cleanup.Get(r.Context(), r.PathValue("name"))
	if err != nil {
		a.cleanupError(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, p)
}

func (a *API) saveCleanup(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("repositories", "edit")) {
		return
	}
	var p cleanup.Policy
	if !httpjson.Decode(w, r, &p) {
		return
	}
	create := r.Method == http.MethodPost
	if !create {
		p.Name = r.PathValue("name")
	}
	if err := a.cleanup.Save(r.Context(), p, create, auth.AuditEntry(r, "", "", "", nil)); err != nil {
		a.cleanupError(w, r, err)
		return
	}
	out, err := a.cleanup.Get(r.Context(), p.Name)
	if err != nil {
		a.internal(w, r, err)
		return
	}
	code := http.StatusOK
	if create {
		code = http.StatusCreated
	}
	httpjson.Write(w, code, out)
}

func (a *API) deleteCleanup(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("repositories", "edit")) {
		return
	}
	if err := a.cleanup.Delete(r.Context(), r.PathValue("name"), auth.AuditEntry(r, "", "", "", nil)); err != nil {
		a.cleanupError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) previewCleanup(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("repositories", "read")) {
		return
	}
	out, err := a.cleanup.Preview(r.Context(), r.PathValue("name"), r.URL.Query().Get("repository"))
	if err != nil {
		a.cleanupError(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, out)
}
