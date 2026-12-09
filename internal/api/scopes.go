package api

import (
	"net/http"

	"rsg/internal/platform/httpjson"
	"rsg/internal/security/access"
	"rsg/internal/security/auth"
)

// Shared content scopes (spec 037), administered with the privileges.

func (a *API) listScopes(w http.ResponseWriter, r *http.Request) {
	if need(w, r, sysPerm("roles", "read")) {
		v, err := a.access.Scopes(r.Context())
		a.reply(w, r, "content scope", http.StatusOK, v, err)
	}
}

func (a *API) getScope(w http.ResponseWriter, r *http.Request) {
	if need(w, r, sysPerm("roles", "read")) {
		v, err := a.access.Scope(r.Context(), r.PathValue("name"))
		a.reply(w, r, "content scope", http.StatusOK, v, err)
	}
}

func (a *API) saveScope(w http.ResponseWriter, r *http.Request) {
	var in access.Scope
	if !need(w, r, sysPerm("roles", "edit")) || !httpjson.Decode(w, r, &in) {
		return
	}
	ev, status := auth.AuditEntry(r, "", "", "", nil), http.StatusOK
	var err error
	if name := r.PathValue("name"); name != "" {
		err, in.Name = a.access.UpdateScope(r.Context(), name, in, ev), name
	} else {
		err, status = a.access.CreateScope(r.Context(), in, ev), http.StatusCreated
	}
	if err != nil {
		a.accessError(w, r, "content scope", err)
		return
	}
	v, err := a.access.Scope(r.Context(), in.Name)
	a.reply(w, r, "content scope", status, v, err)
}

func (a *API) deleteScope(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("roles", "edit")) {
		return
	}
	if err := a.access.DeleteScope(r.Context(), r.PathValue("name"), auth.AuditEntry(r, "", "", "", nil)); err != nil {
		a.accessError(w, r, "content scope", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
