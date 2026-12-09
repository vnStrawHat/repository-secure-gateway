package api

import (
	"errors"
	"net/http"

	"rsg/internal/platform/httpjson"
	"rsg/internal/security/auth"
	"rsg/internal/security/external"
)

func (a *API) providerError(w http.ResponseWriter, r *http.Request, err error) {
	var ve *external.ValidationError
	switch {
	case errors.As(err, &ve):
		httpjson.Error(w, http.StatusUnprocessableEntity, ve.Error(), ve.Fields)
	case errors.Is(err, external.ErrExists), errors.Is(err, external.ErrInUse):
		httpjson.Error(w, http.StatusConflict, err.Error(), nil)
	case errors.Is(err, external.ErrNotFound):
		httpjson.Error(w, http.StatusNotFound, err.Error(), nil)
	default:
		a.internal(w, r, err)
	}
}

func (a *API) listProviders(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("users", "read")) {
		return
	}
	out, err := a.external.List(r.Context())
	if err != nil {
		a.internal(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, out)
}

func (a *API) getProvider(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("users", "read")) {
		return
	}
	p, err := a.external.Get(r.Context(), r.PathValue("name"))
	if err != nil {
		a.providerError(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, p)
}

func (a *API) saveProvider(w http.ResponseWriter, r *http.Request) {
	var p external.Provider
	if !need(w, r, sysPerm("users", "edit")) || !httpjson.Decode(w, r, &p) {
		return
	}
	create := r.Method == http.MethodPost
	if !create {
		p.Name = r.PathValue("name")
	}
	if err := a.external.Save(r.Context(), p, create, auth.AuditEntry(r, "", "", "", nil)); err != nil {
		a.providerError(w, r, err)
		return
	}
	out, err := a.external.Get(r.Context(), p.Name)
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

func (a *API) deleteProvider(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("users", "edit")) {
		return
	}
	if err := a.external.Delete(r.Context(), r.PathValue("name"), auth.AuditEntry(r, "", "", "", nil)); err != nil {
		a.providerError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) testProvider(w http.ResponseWriter, r *http.Request) {
	var in struct{ Username, Password string }
	if !need(w, r, sysPerm("users", "edit")) || !httpjson.Decode(w, r, &in) {
		return
	}
	res, err := a.external.Test(r.Context(), r.PathValue("name"), in.Username, in.Password)
	if err != nil {
		a.providerError(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, res)
}
