package api

import (
	"errors"
	"net/http"

	"rsg/internal/platform/httpjson"
	"rsg/internal/security/auth"
	"rsg/internal/storage/asset"
	"rsg/internal/supplychain/intel"
)

func (a *API) intelError(w http.ResponseWriter, r *http.Request, err error) {
	var ve *intel.ValidationError
	switch {
	case errors.As(err, &ve):
		httpjson.Error(w, http.StatusUnprocessableEntity, "invalid intel source", ve.Fields)
	case errors.Is(err, intel.ErrNotFound):
		httpjson.Error(w, http.StatusNotFound, "intel source not found", nil)
	case errors.Is(err, intel.ErrNotEcosystem):
		httpjson.Error(w, http.StatusUnprocessableEntity, "unknown ecosystem", map[string]string{"ecosystem": "not an intel ecosystem"})
	case errors.Is(err, intel.ErrDisabled), errors.Is(err, intel.ErrEnabled):
		httpjson.Error(w, http.StatusConflict, err.Error(), nil)
	case errors.Is(err, intel.ErrTooLarge):
		httpjson.Error(w, http.StatusRequestEntityTooLarge, "file too large", nil)
	default:
		a.internal(w, r, err)
	}
}

func (a *API) listIntelSources(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("intel", "read")) {
		return
	}
	srcs, err := a.intel.Sources(r.Context())
	if err != nil {
		a.internal(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, srcs)
}

// setIntelEcosystem switches an ecosystem on or off (spec 047).
func (a *API) setIntelEcosystem(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("intel", "edit")) {
		return
	}
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if !httpjson.Decode(w, r, &in) {
		return
	}
	if in.Enabled == nil {
		httpjson.Error(w, http.StatusUnprocessableEntity, "invalid ecosystem update", map[string]string{"enabled": "required"})
		return
	}
	eco := r.PathValue("ecosystem")
	if err := a.intel.SetEnabled(r.Context(), eco, *in.Enabled, auth.AuditEntry(r, "", "", "", nil)); err != nil {
		a.intelError(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, map[string]any{"ecosystem": eco, "enabled": *in.Enabled})
}

// purgeIntelEcosystem deletes a switched-off ecosystem's data (spec 047).
func (a *API) purgeIntelEcosystem(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("intel", "edit")) {
		return
	}
	eco := r.PathValue("ecosystem")
	if err := a.intel.Purge(r.Context(), eco, auth.AuditEntry(r, "", "", "", nil)); err != nil {
		a.intelError(w, r, err)
		return
	}
	if _, err := a.findings.Forget(r.Context(), eco); err != nil { // what was evaluated with it
		a.internal(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) updateIntelSource(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("intel", "edit")) {
		return
	}
	var in intel.SourceUpdate
	if !httpjson.Decode(w, r, &in) {
		return
	}
	name := r.PathValue("name")
	if err := a.intel.UpdateSource(r.Context(), name, in, auth.AuditEntry(r, "", "", "", nil)); err != nil {
		a.intelError(w, r, err)
		return
	}
	srcs, err := a.intel.Sources(r.Context())
	if err != nil {
		a.internal(w, r, err)
		return
	}
	for _, s := range srcs {
		if s.Name == name {
			httpjson.Write(w, http.StatusOK, s)
		}
	}
}

func (a *API) syncIntelSource(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("intel", "edit")) {
		return
	}
	var in struct {
		Ecosystem string `json:"ecosystem"`
	}
	if r.ContentLength != 0 && !httpjson.Decode(w, r, &in) {
		return
	}
	if err := a.intel.RequestSync(r.Context(), r.PathValue("name"), in.Ecosystem); err != nil {
		a.intelError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// importIntel loads an uploaded all.zip synchronously (air-gapped mode).
func (a *API) importIntel(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("intel", "edit")) {
		return
	}
	body := http.MaxBytesReader(w, r.Body, 2<<30)
	snap, err := a.intel.Import(r.Context(), r.PathValue("name"), r.URL.Query().Get("ecosystem"), body,
		auth.AuditEntry(r, "", "", "", nil))
	var mb *http.MaxBytesError
	switch {
	case errors.As(err, &mb):
		err = intel.ErrTooLarge
	case err != nil && snap.Error != "": // the file was read but did not load
		httpjson.Error(w, http.StatusUnprocessableEntity, "import failed: "+snap.Error, nil)
		return
	}
	if err != nil {
		a.intelError(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, snap)
}

// intelLookup returns the advisories affecting one coordinate.
func (a *API) intelLookup(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("intel", "read")) {
		return
	}
	q := r.URL.Query()
	// OS package formats also take the distribution ecosystem and release (spec 044).
	eco, key := intel.Locate(q.Get("format"), q.Get("ecosystem"), q.Get("release"),
		asset.Coord{Namespace: q.Get("namespace"), Name: q.Get("name"), Version: q.Get("version")})
	if eco == "" || q.Get("name") == "" || q.Get("version") == "" {
		httpjson.Error(w, http.StatusUnprocessableEntity, "format, name and version are required (and ecosystem and release for apk, apt and yum)", nil)
		return
	}
	m, err := a.intel.Lookup(r.Context(), eco, key, q.Get("version"))
	if err != nil {
		a.internal(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, map[string]any{"ecosystem": eco, "package": key, "version": q.Get("version"), "advisories": m})
}
