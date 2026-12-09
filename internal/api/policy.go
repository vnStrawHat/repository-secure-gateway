package api

import (
	"errors"
	"net/http"
	"strconv"

	"rsg/internal/platform/httpjson"
	"rsg/internal/security/auth"
	"rsg/internal/supplychain/policy"
)

func (a *API) policyError(w http.ResponseWriter, r *http.Request, err error) {
	var ve *policy.ValidationError
	switch {
	case errors.As(err, &ve):
		httpjson.Error(w, http.StatusUnprocessableEntity, "invalid input", ve.Fields)
	case errors.Is(err, policy.ErrNotFound):
		httpjson.Error(w, http.StatusNotFound, "not found", nil)
	case errors.Is(err, policy.ErrDuplicate):
		httpjson.Error(w, http.StatusConflict, err.Error(), map[string]string{"name": "already used"})
	default:
		a.internal(w, r, err)
	}
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpjson.Error(w, http.StatusNotFound, "not found", nil)
	}
	return id, err == nil
}

func (a *API) listRules(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("policy", "read")) {
		return
	}
	rules, err := a.policy.Rules(r.Context())
	if err != nil {
		a.internal(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, rules)
}

func (a *API) saveRule(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("policy", "edit")) {
		return
	}
	var id int64
	status := http.StatusCreated
	if r.PathValue("id") != "" {
		var ok bool
		if id, ok = pathID(w, r); !ok {
			return
		}
		status = http.StatusOK
	}
	var in policy.Rule
	if !httpjson.Decode(w, r, &in) {
		return
	}
	out, err := a.policy.SaveRule(r.Context(), id, in, auth.AuditEntry(r, "", "", "", nil))
	if err != nil {
		a.policyError(w, r, err)
		return
	}
	httpjson.Write(w, status, out)
}

func (a *API) deleteRule(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("policy", "edit")) {
		return
	}
	if id, ok := pathID(w, r); ok {
		if err := a.policy.DeleteRule(r.Context(), id, auth.AuditEntry(r, "", "", "", nil)); err != nil {
			a.policyError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *API) listExceptions(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("policy", "read")) {
		return
	}
	list, err := a.policy.Exceptions(r.Context(), r.URL.Query().Get("expired") == "true")
	if err != nil {
		a.internal(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, list)
}

func (a *API) createException(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("policy", "edit")) {
		return
	}
	var in policy.Exception
	if !httpjson.Decode(w, r, &in) {
		return
	}
	out, err := a.policy.CreateException(r.Context(), in, auth.AuditEntry(r, "", "", "", nil))
	if err != nil {
		a.policyError(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusCreated, out)
}

func (a *API) deleteException(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("policy", "edit")) {
		return
	}
	if id, ok := pathID(w, r); ok {
		if err := a.policy.DeleteException(r.Context(), id, auth.AuditEntry(r, "", "", "", nil)); err != nil {
			a.policyError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *API) getWhitelist(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("policy", "read")) {
		return
	}
	wl, err := a.policy.GetWhitelist(r.Context(), r.PathValue("name"))
	if err != nil {
		a.policyError(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, wl)
}

func (a *API) putWhitelist(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("policy", "edit")) {
		return
	}
	var in policy.Whitelist
	if !httpjson.Decode(w, r, &in) {
		return
	}
	if err := a.policy.SaveWhitelist(r.Context(), r.PathValue("name"), in, auth.AuditEntry(r, "", "", "", nil)); err != nil {
		a.policyError(w, r, err)
		return
	}
	a.getWhitelist(w, r)
}
