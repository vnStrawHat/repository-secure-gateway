package api

import (
	"errors"
	"net/http"

	"rsg/internal/platform/httpjson"
	"rsg/internal/platform/retention"
	"rsg/internal/repository/upstream"
	"rsg/internal/security/auth"
	"rsg/internal/supplychain/scanner"
)

func (a *API) getOutbound(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("settings", "read")) {
		return
	}
	o, err := upstream.LoadOutbound(r.Context(), a.pool, a.box)
	if err != nil {
		a.internal(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, o)
}

func (a *API) putOutbound(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("settings", "edit")) {
		return
	}
	var in upstream.Outbound
	if !httpjson.Decode(w, r, &in) {
		return
	}
	o, err := upstream.SaveOutbound(r.Context(), a.pool, a.box, in, auth.AuditEntry(r, "settings.outbound.update", "", "", nil))
	var ve *upstream.ValidationError
	if errors.As(err, &ve) {
		httpjson.Error(w, http.StatusUnprocessableEntity, "invalid outbound settings", ve.Fields)
		return
	}
	if err != nil {
		a.internal(w, r, err)
		return
	}
	if err := a.fetcher.SetOutbound(o); err != nil {
		a.internal(w, r, err) // saved but not applied: validation should have caught it
		return
	}
	httpjson.Write(w, http.StatusOK, o)
}

func (a *API) getScanner(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("settings", "read")) {
		return
	}
	st, err := a.scanner.Status(r.Context())
	if err != nil {
		a.internal(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, st)
}

func (a *API) putScanner(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("settings", "edit")) {
		return
	}
	var in scanner.Settings
	if !httpjson.Decode(w, r, &in) {
		return
	}
	_, err := a.scanner.Save(r.Context(), in, auth.AuditEntry(r, "", "", "", nil))
	var ve *scanner.ValidationError
	if errors.As(err, &ve) {
		httpjson.Error(w, http.StatusUnprocessableEntity, "invalid scanner settings", ve.Fields)
		return
	}
	if err != nil {
		a.internal(w, r, err)
		return
	}
	a.getScanner(w, r)
}

// getRetention: how long download history is kept (spec 053).
func (a *API) getRetention(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("settings", "read")) {
		return
	}
	st, err := a.retention.Get(r.Context())
	if err != nil {
		a.internal(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, st)
}

func (a *API) putRetention(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("settings", "edit")) {
		return
	}
	var in retention.Settings
	if !httpjson.Decode(w, r, &in) {
		return
	}
	out, err := a.retention.Save(r.Context(), in, auth.AuditEntry(r, "", "", "", nil))
	var ve *retention.ValidationError
	if errors.As(err, &ve) {
		httpjson.Error(w, http.StatusUnprocessableEntity, "invalid retention settings", ve.Fields)
		return
	}
	if err != nil {
		a.internal(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, out)
}
