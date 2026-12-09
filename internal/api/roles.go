package api

import (
	"net/http"

	"rsg/internal/platform/httpjson"
	"rsg/internal/security/access"
	"rsg/internal/security/auth"
)

func (a *API) listRoles(w http.ResponseWriter, r *http.Request) {
	if need(w, r, sysPerm("roles", "read")) {
		v, err := a.access.Roles(r.Context())
		a.reply(w, r, "role", http.StatusOK, v, err)
	}
}

func (a *API) getRole(w http.ResponseWriter, r *http.Request) {
	if need(w, r, sysPerm("roles", "read")) {
		v, err := a.access.Role(r.Context(), r.PathValue("name"))
		a.reply(w, r, "role", http.StatusOK, v, err)
	}
}

func (a *API) createRole(w http.ResponseWriter, r *http.Request) {
	var in access.Role
	if !need(w, r, sysPerm("roles", "edit")) || !httpjson.Decode(w, r, &in) {
		return
	}
	if err := a.access.CreateRole(r.Context(), in, auth.AuditEntry(r, "", "", "", nil)); err != nil {
		a.accessError(w, r, "role", err)
		return
	}
	v, err := a.access.Role(r.Context(), in.Name)
	a.reply(w, r, "role", http.StatusCreated, v, err)
}

func (a *API) updateRole(w http.ResponseWriter, r *http.Request) {
	var in access.Role
	if !need(w, r, sysPerm("roles", "edit")) || !httpjson.Decode(w, r, &in) {
		return
	}
	name := r.PathValue("name")
	if err := a.access.UpdateRole(r.Context(), name, in, auth.AuditEntry(r, "", "", "", nil)); err != nil {
		a.accessError(w, r, "role", err)
		return
	}
	v, err := a.access.Role(r.Context(), name)
	a.reply(w, r, "role", http.StatusOK, v, err)
}

func (a *API) deleteRole(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("roles", "edit")) {
		return
	}
	if err := a.access.DeleteRole(r.Context(), r.PathValue("name"), auth.AuditEntry(r, "", "", "", nil)); err != nil {
		a.accessError(w, r, "role", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) listPrivileges(w http.ResponseWriter, r *http.Request) {
	if need(w, r, sysPerm("roles", "read")) {
		v, err := a.access.Privileges(r.Context())
		a.reply(w, r, "privilege", http.StatusOK, v, err)
	}
}

func (a *API) getPrivilege(w http.ResponseWriter, r *http.Request) {
	if need(w, r, sysPerm("roles", "read")) {
		v, err := a.access.Privilege(r.Context(), r.PathValue("name"))
		a.reply(w, r, "privilege", http.StatusOK, v, err)
	}
}

func (a *API) createPrivilege(w http.ResponseWriter, r *http.Request) {
	var in access.Privilege
	if !need(w, r, sysPerm("roles", "edit")) || !httpjson.Decode(w, r, &in) {
		return
	}
	if err := a.access.CreatePrivilege(r.Context(), in, auth.AuditEntry(r, "", "", "", nil)); err != nil {
		a.accessError(w, r, "privilege", err)
		return
	}
	v, err := a.access.Privilege(r.Context(), in.Name)
	a.reply(w, r, "privilege", http.StatusCreated, v, err)
}

func (a *API) updatePrivilege(w http.ResponseWriter, r *http.Request) {
	var in access.Privilege
	if !need(w, r, sysPerm("roles", "edit")) || !httpjson.Decode(w, r, &in) {
		return
	}
	name := r.PathValue("name")
	if err := a.access.UpdatePrivilege(r.Context(), name, in, auth.AuditEntry(r, "", "", "", nil)); err != nil {
		a.accessError(w, r, "privilege", err)
		return
	}
	v, err := a.access.Privilege(r.Context(), name)
	a.reply(w, r, "privilege", http.StatusOK, v, err)
}

func (a *API) deletePrivilege(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("roles", "edit")) {
		return
	}
	if err := a.access.DeletePrivilege(r.Context(), r.PathValue("name"), auth.AuditEntry(r, "", "", "", nil)); err != nil {
		a.accessError(w, r, "privilege", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
