// Package raw serves repositories of plain files (spec 039): hosted, proxy
// and group, with no package metadata and no policy.
package raw

import (
	"errors"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/format"
	"rsg/internal/security/audit"
	"rsg/internal/security/auth"
	"rsg/internal/storage/asset"
)

// Module serves raw repositories.
type Module struct {
	locks format.Locks // per repo + path: the allow_once check and the store are one step
}

func New() *Module { return &Module{} }

func (*Module) Name() string { return "raw" }

// Coord is the component of a file: its directory, its name and the
// version "-" (raw files have none; the browse tree needs one).
func Coord(p string) (*asset.Coord, error) {
	if len(p) > 1024 || !strings.HasPrefix(p, "/") || strings.HasSuffix(p, "/") {
		return nil, errors.New("not a file path")
	}
	for _, seg := range strings.Split(p[1:], "/") {
		if seg == "" || seg == "." || seg == ".." {
			return nil, errors.New("empty, . or .. path segment")
		}
	}
	dir, name := path.Split(p)
	return &asset.Coord{Namespace: strings.Trim(dir, "/"), Name: name, Version: "-"}, nil
}

func contentType(p string) string {
	if t := mime.TypeByExtension(path.Ext(p)); t != "" {
		return t
	}
	return "application/octet-stream"
}

func (m *Module) Serve(rc *format.RequestContext, w http.ResponseWriter, r *http.Request) {
	coord, err := Coord(rc.Path)
	if err != nil {
		httpjson.Error(w, http.StatusNotFound, err.Error(), nil)
		return
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		a, holder, err := rc.Svc.Locate(r.Context(), rc.Repo, rc.Path, "artifact", coord)
		if err != nil {
			rc.Svc.WriteError(w, r, err)
			return
		}
		rc.Svc.ServeAsset(w, r, rc, holder, a)
	case http.MethodPut, http.MethodDelete:
		if rc.Repo.Type != "hosted" {
			w.Header().Set("Allow", "GET, HEAD")
			httpjson.Error(w, http.StatusMethodNotAllowed, "only hosted repositories accept changes", nil)
			return
		}
		if r.Method == http.MethodPut {
			m.put(rc, coord, w, r)
		} else {
			m.remove(rc, w, r)
		}
	default:
		w.Header().Set("Allow", "GET, HEAD, PUT, DELETE")
		httpjson.Error(w, http.StatusMethodNotAllowed, "method not allowed", nil)
	}
}

// denied writes 401 or 403 when the principal may not act; it reports whether it did.
func denied(rc *format.RequestContext, w http.ResponseWriter, action string) bool {
	if rc.Can(action) {
		return false
	}
	if rc.Principal == nil || rc.Principal.Anonymous {
		w.Header().Set("WWW-Authenticate", `Basic realm="rsg"`)
		httpjson.Error(w, http.StatusUnauthorized, "authentication required", nil)
	} else {
		httpjson.Error(w, http.StatusForbidden, "missing permission to "+action+" in "+rc.Repo.Name, nil)
	}
	return true
}

func (m *Module) put(rc *format.RequestContext, coord *asset.Coord, w http.ResponseWriter, r *http.Request) {
	ctx, svc, rp := r.Context(), rc.Svc, rc.Repo
	if rp.Hosted.WritePolicy == "allow_once" {
		defer m.locks.Lock(strconv.FormatInt(rp.ID, 10) + rc.Path)()
	}
	_, err := svc.Stored(ctx, rp.ID, rc.Path)
	exists := err == nil
	if err != nil && !errors.Is(err, asset.ErrNotFound) {
		svc.WriteError(w, r, err)
		return
	}
	action := "add"
	if exists {
		action = "edit"
	}
	if denied(rc, w, action) {
		return
	}
	switch {
	case rp.Hosted.WritePolicy == "deny":
		httpjson.Error(w, http.StatusForbidden, rp.Name+" is read-only", nil)
		return
	case rp.Hosted.WritePolicy == "allow_once" && exists:
		httpjson.Error(w, http.StatusConflict, "already stored; "+rp.Name+" does not allow overwriting a file", nil)
		return
	}
	a, err := svc.Store(ctx, rp, rc.Path, "artifact", contentType(rc.Path), coord, r.Body)
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	m.audit(rc, r, "content.upload", map[string]any{"sha256": a.SHA256, "size": a.Size, "overwrite": exists})
	w.WriteHeader(http.StatusCreated)
}

func (m *Module) remove(rc *format.RequestContext, w http.ResponseWriter, r *http.Request) {
	if denied(rc, w, "delete") {
		return
	}
	if err := rc.Svc.Assets.Delete(r.Context(), rc.Repo.ID, rc.Path); errors.Is(err, asset.ErrNotFound) {
		rc.Svc.WriteError(w, r, format.ErrNotFound)
		return
	} else if err != nil {
		rc.Svc.WriteError(w, r, err)
		return
	}
	m.audit(rc, r, "content.delete", nil)
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) audit(rc *format.RequestContext, r *http.Request, action string, details map[string]any) {
	ev := auth.AuditEntry(r, action, "asset", rc.Repo.Name+rc.Path, details)
	if err := audit.Write(r.Context(), rc.Svc.Pool, ev); err != nil {
		rc.Svc.Log.ErrorContext(r.Context(), "audit write failed", "err", err)
	}
}
