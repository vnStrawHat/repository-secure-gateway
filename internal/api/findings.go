package api

import (
	"errors"
	"net/http"

	"rsg/internal/platform/httpjson"
	"rsg/internal/security/auth"
	"rsg/internal/supplychain/findings"
)

func (a *API) overview(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("policy", "read")) {
		return
	}
	o, err := a.findings.Overview(r.Context())
	if err != nil {
		a.internal(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, o)
}

func (a *API) risk(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("policy", "read")) {
		return
	}
	list, err := a.findings.RepoRisks(r.Context())
	if err != nil {
		a.internal(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, list)
}

func (a *API) malwareExposure(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("policy", "read")) {
		return
	}
	list, err := a.findings.MalwareExposure(r.Context())
	if err != nil {
		a.internal(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, list)
}

func (a *API) ackAlert(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("policy", "edit")) {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	err := a.findings.Ack(r.Context(), id, auth.AuditEntry(r, "", "", "", nil))
	switch {
	case errors.Is(err, findings.ErrNotFound):
		httpjson.Error(w, http.StatusNotFound, "alert not found or already acknowledged", nil)
	case err != nil:
		a.internal(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
