package api

import (
	"errors"
	"net/http"

	"rsg/internal/platform/httpjson"
	"rsg/internal/security/access"
	"rsg/internal/security/auth"
)

func (a *API) accessError(w http.ResponseWriter, r *http.Request, what string, err error) {
	var ve *access.ValidationError
	var ce *access.ConflictError
	switch {
	case errors.As(err, &ve):
		httpjson.Error(w, http.StatusUnprocessableEntity, "invalid "+what, ve.Fields)
	case errors.As(err, &ce):
		httpjson.Error(w, http.StatusConflict, ce.Msg, nil)
	case errors.Is(err, access.ErrNotFound):
		httpjson.Error(w, http.StatusNotFound, what+" not found", nil)
	default:
		a.internal(w, r, err)
	}
}

// reply writes v, or the access error.
func (a *API) reply(w http.ResponseWriter, r *http.Request, what string, status int, v any, err error) {
	if err != nil {
		a.accessError(w, r, what, err)
		return
	}
	httpjson.Write(w, status, v)
}

func (a *API) listUsers(w http.ResponseWriter, r *http.Request) {
	if need(w, r, sysPerm("users", "read")) {
		us, err := a.access.Users(r.Context(), r.URL.Query().Get("q"))
		a.reply(w, r, "user", http.StatusOK, us, err)
	}
}

func (a *API) getUser(w http.ResponseWriter, r *http.Request) {
	if need(w, r, sysPerm("users", "read")) {
		u, err := a.access.User(r.Context(), r.PathValue("username"))
		a.reply(w, r, "user", http.StatusOK, u, err)
	}
}

func (a *API) createUser(w http.ResponseWriter, r *http.Request) {
	var in access.UserInput
	if !need(w, r, sysPerm("users", "edit")) || !httpjson.Decode(w, r, &in) {
		return
	}
	if err := a.access.CreateUser(r.Context(), in, auth.AuditEntry(r, "", "", "", nil)); err != nil {
		a.accessError(w, r, "user", err)
		return
	}
	u, err := a.access.User(r.Context(), in.Username)
	a.reply(w, r, "user", http.StatusCreated, u, err)
}

func (a *API) updateUser(w http.ResponseWriter, r *http.Request) {
	var in access.UserInput
	if !need(w, r, sysPerm("users", "edit")) || !httpjson.Decode(w, r, &in) {
		return
	}
	name := r.PathValue("username")
	if err := a.access.UpdateUser(r.Context(), name, in, auth.AuditEntry(r, "", "", "", nil)); err != nil {
		a.accessError(w, r, "user", err)
		return
	}
	u, err := a.access.User(r.Context(), name)
	a.reply(w, r, "user", http.StatusOK, u, err)
}

func (a *API) setUserPassword(w http.ResponseWriter, r *http.Request) {
	var in struct{ Password string }
	if !need(w, r, sysPerm("users", "edit")) || !httpjson.Decode(w, r, &in) {
		return
	}
	if err := a.access.SetPassword(r.Context(), r.PathValue("username"), in.Password, auth.AuditEntry(r, "", "", "", nil)); err != nil {
		a.accessError(w, r, "user", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) deleteUser(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("users", "edit")) {
		return
	}
	if err := a.access.DeleteUser(r.Context(), r.PathValue("username"), auth.AuditEntry(r, "", "", "", nil)); err != nil {
		a.accessError(w, r, "user", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
