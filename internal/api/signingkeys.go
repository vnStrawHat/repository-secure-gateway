package api

import (
	"errors"
	"net/http"

	"rsg/internal/platform/httpjson"
	"rsg/internal/security/auth"
	"rsg/internal/security/signing"
)

// Index signing keys (spec 041).

func (a *API) keyError(w http.ResponseWriter, r *http.Request, err error) {
	var ve *signing.ValidationError
	var iu *signing.InUseError
	switch {
	case errors.As(err, &ve):
		httpjson.Error(w, http.StatusUnprocessableEntity, "invalid signing key", ve.Fields)
	case errors.As(err, &iu):
		httpjson.Error(w, http.StatusConflict, iu.Error(), nil)
	case errors.Is(err, signing.ErrExists):
		httpjson.Error(w, http.StatusConflict, err.Error(), nil)
	case errors.Is(err, signing.ErrNotFound):
		httpjson.Error(w, http.StatusNotFound, err.Error(), nil)
	default:
		a.internal(w, r, err)
	}
}

func (a *API) listKeys(w http.ResponseWriter, r *http.Request) {
	if need(w, r, sysPerm("settings", "read")) {
		ks, err := a.keys.List(r.Context())
		if err != nil {
			a.internal(w, r, err)
			return
		}
		httpjson.Write(w, http.StatusOK, ks)
	}
}

func (a *API) getKey(w http.ResponseWriter, r *http.Request) {
	if need(w, r, sysPerm("settings", "read")) {
		k, err := a.keys.Get(r.Context(), r.PathValue("name"))
		if err != nil {
			a.keyError(w, r, err)
			return
		}
		httpjson.Write(w, http.StatusOK, k)
	}
}

func (a *API) createKey(w http.ResponseWriter, r *http.Request) {
	var in signing.NewKey
	if !need(w, r, sysPerm("settings", "edit")) || !httpjson.Decode(w, r, &in) {
		return
	}
	if err := a.keys.Create(r.Context(), in, auth.AuditEntry(r, "", "", "", nil)); err != nil {
		a.keyError(w, r, err)
		return
	}
	k, err := a.keys.Get(r.Context(), in.Name)
	if err != nil {
		a.internal(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusCreated, k)
}

func (a *API) deleteKey(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("settings", "edit")) {
		return
	}
	if err := a.keys.Delete(r.Context(), r.PathValue("name"), auth.AuditEntry(r, "", "", "", nil)); err != nil {
		a.keyError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
