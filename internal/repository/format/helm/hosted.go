package helm

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/cleanup"
	"rsg/internal/repository/format"
	"rsg/internal/repository/repo"
	"rsg/internal/security/audit"
	"rsg/internal/security/auth"
	"rsg/internal/storage/asset"
)

// indexLocks serialize changes to one hosted repository's stored index.
var indexLocks format.Locks

const indexPath = "/index.yaml"

// errBadIndex marks a stored index that does not parse.
var errBadIndex = errors.New("the stored index does not parse")

func loadHosted(ctx context.Context, svc *format.Services, rp *repo.Repository) (Index, error) {
	a, err := svc.Assets.Get(ctx, rp.ID, indexPath)
	if errors.Is(err, asset.ErrNotFound) {
		return Index{}, nil
	}
	if err != nil {
		return nil, err
	}
	b, err := svc.ReadAll(ctx, a)
	if err != nil {
		return nil, err
	}
	idx, err := ParseIndex(b)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errBadIndex, err)
	}
	return idx, nil
}

func saveHosted(ctx context.Context, svc *format.Services, rp *repo.Repository, idx Index) error {
	b, err := Render(idx, time.Now())
	if err != nil {
		return err
	}
	_, err = svc.Store(ctx, rp, indexPath, "metadata", "application/json", nil, bytes.NewReader(b))
	return err
}

func upload(rc *format.RequestContext, w http.ResponseWriter, r *http.Request) {
	ctx, svc, rp := r.Context(), rc.Svc, rc.Repo
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxUpload))
	if err != nil {
		httpjson.Error(w, http.StatusRequestEntityTooLarge, "a chart archive is at most 32 MiB", nil)
		return
	}
	fields, err := ReadChart(body)
	if err != nil {
		httpjson.Error(w, http.StatusBadRequest, err.Error(), nil)
		return
	}
	name, ver := fields["name"].(string), fields["version"].(string)
	path := chartPath(name, ver)
	if _, _, chart := parseChartPath(rc.Path); chart && rc.Path != path {
		httpjson.Error(w, http.StatusBadRequest, "the archive holds "+name+" "+ver+": upload it to "+path, nil)
		return
	}
	defer indexLocks.Lock(strconv.FormatInt(rp.ID, 10))()
	_, err = svc.Stored(ctx, rp.ID, path)
	exists := err == nil
	if err != nil && !errors.Is(err, asset.ErrNotFound) {
		svc.WriteError(w, r, err)
		return
	}
	action := "add"
	if exists {
		action = "edit"
	}
	if denied(rc, w, action, path) {
		return
	}
	switch {
	case rp.Hosted.WritePolicy == "deny":
		httpjson.Error(w, http.StatusForbidden, rp.Name+" is read-only", nil)
		return
	case rp.Hosted.WritePolicy == "allow_once" && exists:
		httpjson.Error(w, http.StatusConflict, name+" "+ver+" is already stored; "+rp.Name+" does not allow overwriting a version", nil)
		return
	}
	idx, err := loadHosted(ctx, svc, rp)
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	a, err := svc.Store(ctx, rp, path, "artifact", "application/gzip", &asset.Coord{Name: name, Version: ver}, bytes.NewReader(body))
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	fields["created"], fields["digest"] = time.Now().UTC().Format(time.RFC3339), a.SHA256
	e := &Entry{Name: name, Version: ver, URLs: []string{path[1:]}, Digest: a.SHA256, Fields: fields}
	list := idx[name][:0:0]
	for _, old := range idx[name] {
		if old.Version != ver {
			list = append(list, old)
		}
	}
	idx[name] = append(list, e)
	if err := saveHosted(ctx, svc, rp, idx); err != nil {
		svc.WriteError(w, r, err)
		return
	}
	writeAudit(rc, r, "content.upload", path, map[string]any{"sha256": a.SHA256, "size": a.Size, "overwrite": exists})
	httpjson.Write(w, http.StatusCreated, map[string]string{"name": name, "version": ver, "path": path})
}

func remove(rc *format.RequestContext, name, ver string, w http.ResponseWriter, r *http.Request) {
	ctx, svc, rp := r.Context(), rc.Svc, rc.Repo
	path := chartPath(name, ver)
	if denied(rc, w, "delete", path) {
		return
	}
	defer indexLocks.Lock(strconv.FormatInt(rp.ID, 10))()
	if err := svc.Assets.Delete(ctx, rp.ID, path); errors.Is(err, asset.ErrNotFound) {
		svc.WriteError(w, r, format.ErrNotFound)
		return
	} else if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	if err := dropMissing(ctx, svc, rp); err != nil {
		svc.WriteError(w, r, err)
		return
	}
	writeAudit(rc, r, "content.delete", path, nil)
	w.WriteHeader(http.StatusNoContent)
}

// dropMissing removes index entries whose archive is no longer stored.
func dropMissing(ctx context.Context, svc *format.Services, rp *repo.Repository) error {
	idx, err := loadHosted(ctx, svc, rp)
	if err != nil {
		return err
	}
	changed := false
	for name, list := range idx {
		var keep []*Entry
		for _, e := range list {
			_, err := svc.Assets.Get(ctx, rp.ID, chartPath(name, e.Version))
			switch {
			case err == nil:
				keep = append(keep, e)
			case errors.Is(err, asset.ErrNotFound):
				changed = true
			default:
				return err
			}
		}
		if len(keep) == 0 {
			delete(idx, name)
		} else {
			idx[name] = keep
		}
	}
	if !changed {
		return nil
	}
	return saveHosted(ctx, svc, rp, idx)
}

// Reindex drops the entries of charts a cleanup run removed (hosted only).
func Reindex(ctx context.Context, svc *format.Services, repository string, _ cleanup.Removed) error {
	rp, err := svc.Repos.Get(ctx, repository)
	if err != nil || rp.Type != "hosted" {
		return err
	}
	defer indexLocks.Lock(strconv.FormatInt(rp.ID, 10))()
	return dropMissing(ctx, svc, rp)
}

func writeAudit(rc *format.RequestContext, r *http.Request, action, path string, details map[string]any) {
	ev := auth.AuditEntry(r, action, "asset", rc.Repo.Name+path, details)
	if err := audit.Write(r.Context(), rc.Svc.Pool, ev); err != nil {
		rc.Svc.Log.ErrorContext(r.Context(), "audit write failed", "err", err)
	}
}
