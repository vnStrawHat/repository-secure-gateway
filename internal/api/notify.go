package api

import (
	"errors"
	"net/http"

	"rsg/internal/platform/httpjson"
	"rsg/internal/platform/notify"
	"rsg/internal/security/auth"
)

// Notification channels and SMTP settings (spec 038).

func (a *API) notifyReply(w http.ResponseWriter, r *http.Request, status int, v any, err error) {
	var ve *notify.ValidationError
	switch {
	case err == nil:
		httpjson.Write(w, status, v)
	case errors.As(err, &ve):
		httpjson.Error(w, http.StatusUnprocessableEntity, "invalid notification settings", ve.Fields)
	case errors.Is(err, notify.ErrExists):
		httpjson.Error(w, http.StatusConflict, err.Error(), nil)
	case errors.Is(err, notify.ErrNotFound):
		httpjson.Error(w, http.StatusNotFound, err.Error(), nil)
	default:
		a.internal(w, r, err)
	}
}

func (a *API) listChannels(w http.ResponseWriter, r *http.Request) {
	if need(w, r, sysPerm("settings", "read")) {
		v, err := a.notify.Channels(r.Context())
		a.notifyReply(w, r, http.StatusOK, v, err)
	}
}

func (a *API) getChannel(w http.ResponseWriter, r *http.Request) {
	if need(w, r, sysPerm("settings", "read")) {
		v, err := a.notify.Channel(r.Context(), r.PathValue("name"))
		a.notifyReply(w, r, http.StatusOK, v, err)
	}
}

func (a *API) saveChannel(w http.ResponseWriter, r *http.Request) {
	var in notify.Channel
	if !need(w, r, sysPerm("settings", "edit")) || !httpjson.Decode(w, r, &in) {
		return
	}
	ev, status := auth.AuditEntry(r, "", "", "", nil), http.StatusOK
	var err error
	if name := r.PathValue("name"); name != "" {
		err, in.Name = a.notify.Update(r.Context(), name, in, ev), name
	} else {
		err, status = a.notify.Create(r.Context(), in, ev), http.StatusCreated
	}
	if err != nil {
		a.notifyReply(w, r, 0, nil, err)
		return
	}
	v, err := a.notify.Channel(r.Context(), in.Name)
	a.notifyReply(w, r, status, v, err)
}

func (a *API) deleteChannel(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("settings", "edit")) {
		return
	}
	if err := a.notify.Delete(r.Context(), r.PathValue("name"), auth.AuditEntry(r, "", "", "", nil)); err != nil {
		a.notifyReply(w, r, 0, nil, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) testChannel(w http.ResponseWriter, r *http.Request) {
	if need(w, r, sysPerm("settings", "edit")) {
		v, err := a.notify.Test(r.Context(), r.PathValue("name"))
		a.notifyReply(w, r, http.StatusOK, v, err)
	}
}

func (a *API) channelDeliveries(w http.ResponseWriter, r *http.Request) {
	if need(w, r, sysPerm("settings", "read")) {
		v, err := a.notify.Deliveries(r.Context(), r.PathValue("name"))
		a.notifyReply(w, r, http.StatusOK, v, err)
	}
}

func (a *API) getSMTP(w http.ResponseWriter, r *http.Request) {
	if need(w, r, sysPerm("settings", "read")) {
		v, err := a.notify.SMTP(r.Context())
		a.notifyReply(w, r, http.StatusOK, v, err)
	}
}

func (a *API) putSMTP(w http.ResponseWriter, r *http.Request) {
	var in notify.SMTP
	if !need(w, r, sysPerm("settings", "edit")) || !httpjson.Decode(w, r, &in) {
		return
	}
	v, err := a.notify.SaveSMTP(r.Context(), in, auth.AuditEntry(r, "", "", "", nil))
	a.notifyReply(w, r, http.StatusOK, v, err)
}

// testSMTP answers 200 with {ok, error}: a refused message is a result, not a failure of the call.
func (a *API) testSMTP(w http.ResponseWriter, r *http.Request) {
	var in struct {
		To string `json:"to"`
	}
	if !need(w, r, sysPerm("settings", "edit")) || !httpjson.Decode(w, r, &in) {
		return
	}
	err := a.notify.TestSMTP(r.Context(), in.To)
	var ve *notify.ValidationError
	if errors.As(err, &ve) {
		a.notifyReply(w, r, 0, nil, err)
		return
	}
	res := notify.TestResult{OK: err == nil}
	if err != nil {
		res.Error = err.Error()
	}
	httpjson.Write(w, http.StatusOK, res)
}
