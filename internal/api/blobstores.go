package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"

	"github.com/jackc/pgx/v5"

	"rsg/internal/platform/httpjson"
	"rsg/internal/security/auth"
	"rsg/internal/storage/blob"
)

var nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

type storeOut struct {
	Name   string         `json:"name"`
	Type   string         `json:"type"`
	Config map[string]any `json:"config"` // secret_key replaced by secret_key_set
	Usage  *storeUsage    `json:"usage,omitempty"`
}

type storeUsage struct {
	Blobs        int64 `json:"blobs"`
	Bytes        int64 `json:"bytes"`
	Repositories int64 `json:"repositories"`
}

// usage counts blobs, bytes and repositories per store name.
func (a *API) usage(r *http.Request) (map[string]*storeUsage, error) {
	rows, _ := a.pool.Query(r.Context(), `
		SELECT s.name,
		       (SELECT count(*) FROM blob b WHERE b.store_id = s.id),
		       (SELECT coalesce(sum(size), 0) FROM blob b WHERE b.store_id = s.id),
		       (SELECT count(*) FROM repository p WHERE p.blob_store_id = s.id)
		FROM blob_store s`)
	out := map[string]*storeUsage{}
	var name string
	var u storeUsage
	_, err := pgx.ForEachRow(rows, []any{&name, &u.Blobs, &u.Bytes, &u.Repositories}, func() error {
		c := u
		out[name] = &c
		return nil
	})
	return out, err
}

func storeView(in *blob.Info) storeOut {
	cfg := map[string]any{}
	json.Unmarshal(in.Config, &cfg)
	if _, ok := cfg["secret_key"]; ok {
		cfg["secret_key_set"] = cfg["secret_key"] != ""
		delete(cfg, "secret_key")
	}
	return storeOut{Name: in.Name, Type: in.Type, Config: cfg}
}

func (a *API) listStores(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("blobstores", "read")) {
		return
	}
	use, err := a.usage(r)
	if err != nil {
		a.internal(w, r, err)
		return
	}
	out := []storeOut{}
	for _, in := range a.blobs.All() {
		v := storeView(in)
		v.Usage = use[in.Name]
		out = append(out, v)
	}
	httpjson.Write(w, http.StatusOK, out)
}

func (a *API) getStore(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("blobstores", "read")) {
		return
	}
	in, ok := a.blobs.ByName(r.PathValue("name"))
	if !ok {
		httpjson.Error(w, http.StatusNotFound, "blob store not found", nil)
		return
	}
	httpjson.Write(w, http.StatusOK, storeView(in))
}

func (a *API) createStore(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("blobstores", "edit")) {
		return
	}
	var in struct {
		Name   string         `json:"name"`
		Type   string         `json:"type"`
		Config map[string]any `json:"config"`
	}
	if !httpjson.Decode(w, r, &in) {
		return
	}
	fields := map[string]string{}
	if !nameRE.MatchString(in.Name) {
		fields["name"] = "lowercase letters, digits, '.', '_', '-'; up to 64 characters"
	}
	if in.Type != "file" && in.Type != "s3" {
		fields["type"] = `must be "file" or "s3"`
	}
	if in.Config == nil {
		fields["config"] = "required"
	}
	if len(fields) > 0 {
		httpjson.Error(w, http.StatusUnprocessableEntity, "invalid blob store", fields)
		return
	}
	if sk, ok := in.Config["secret_key"].(string); ok {
		in.Config["secret_key"] = a.box.Seal(sk)
	}
	cfg, _ := json.Marshal(in.Config)
	info, err := a.blobs.Add(r.Context(), in.Name, in.Type, cfg, auth.AuditEntry(r, "blobstore.create", "", "", map[string]any{"type": in.Type}))
	if errors.Is(err, blob.ErrExists) {
		httpjson.Error(w, http.StatusConflict, "a blob store with this name exists", nil)
		return
	}
	if err != nil {
		// Opening or checking the store failed: a configuration problem.
		httpjson.Error(w, http.StatusUnprocessableEntity, err.Error(), map[string]string{"config": err.Error()})
		return
	}
	httpjson.Write(w, http.StatusCreated, storeView(info))
}

func (a *API) deleteStore(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("blobstores", "edit")) {
		return
	}
	name := r.PathValue("name")
	err := a.blobs.Remove(r.Context(), name, auth.AuditEntry(r, "blobstore.delete", "", "", nil))
	switch {
	case errors.Is(err, blob.ErrNotFound):
		httpjson.Error(w, http.StatusNotFound, "blob store not found", nil)
	case errors.Is(err, blob.ErrInUse):
		httpjson.Error(w, http.StatusConflict, "blob store is used by a repository or still holds blobs", nil)
	case err != nil:
		a.internal(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
