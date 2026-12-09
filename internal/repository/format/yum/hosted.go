package yum

import (
	"bytes"
	"context"
	"encoding/json"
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
	"rsg/internal/security/authz"
	"rsg/internal/storage/asset"
)

const (
	maxUpload = 2 << 30
	maxHead   = 64 << 20 // both RPM headers must be in the first bytes
	// indexPath is a hosted repository's stored index: each package's
	// rendered metadata entries.
	indexPath = "/.rsg/packages.json"
)

// entry is one package of a hosted repository's index.
type entry struct {
	Location  string `json:"location"`
	SHA256    string `json:"sha256"`
	Name      string `json:"name"`
	Arch      string `json:"arch"`
	EVR       string `json:"evr"`
	Primary   string `json:"primary"`
	Filelists string `json:"filelists"`
	Other     string `json:"other"`
}

// coord is the entry's component (namespace = arch, as the EL advisories name binary packages).
func (e entry) coord() asset.Coord {
	return asset.Coord{Namespace: e.Arch, Name: e.Name, Version: e.EVR}
}

// indexLocks serialize changes to one hosted repository's stored index.
var indexLocks format.Locks

// errBadIndex marks a stored index that does not parse.
var errBadIndex = errors.New("the stored index does not parse")

func loadIndex(ctx context.Context, svc *format.Services, rp *repo.Repository) ([]entry, *asset.Asset, error) {
	a, err := svc.Assets.Get(ctx, rp.ID, indexPath)
	if errors.Is(err, asset.ErrNotFound) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	b, err := svc.ReadAll(ctx, a)
	if err != nil {
		return nil, nil, err
	}
	var es []entry
	if err := json.Unmarshal(b, &es); err != nil {
		return nil, nil, fmt.Errorf("%w: %v", errBadIndex, err)
	}
	return es, a, nil
}

func saveIndex(ctx context.Context, svc *format.Services, rp *repo.Repository, es []entry) error {
	b, err := json.Marshal(es)
	if err != nil {
		return err
	}
	_, err = svc.Store(ctx, rp, indexPath, "metadata", "application/json", nil, bytes.NewReader(b))
	return err
}

func upload(rc *format.RequestContext, w http.ResponseWriter, r *http.Request) {
	ctx, svc, rp := r.Context(), rc.Svc, rc.Repo
	add := authz.Perm{Type: "repo", Format: rp.Format, Repo: rp.Name, Action: "add"}
	if !rc.Principal.Can(add) && denied(rc, w, "edit", rc.Path) { // before reading the body
		return
	}
	body := http.MaxBytesReader(w, r.Body, maxUpload)
	head, err := io.ReadAll(io.LimitReader(body, maxHead))
	if err != nil {
		httpjson.Error(w, http.StatusBadRequest, "reading the upload: "+err.Error(), nil)
		return
	}
	pr, err := ReadRPM(head)
	var p *Package
	if err == nil {
		p, err = Metadata(pr)
	}
	if err != nil {
		httpjson.Error(w, http.StatusBadRequest, "not an RPM package: "+err.Error(), nil)
		return
	}
	loc := p.Location()
	path := "/" + loc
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
		httpjson.Error(w, http.StatusConflict, p.Name+" "+p.EVR()+" ("+p.Arch+") is already stored; "+rp.Name+" does not allow overwriting a package", nil)
		return
	}
	es, _, err := loadIndex(ctx, svc, rp)
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	a, err := svc.Store(ctx, rp, path, "artifact", contentType(path), &asset.Coord{Namespace: p.Arch, Name: p.Name, Version: p.EVR()},
		io.MultiReader(bytes.NewReader(head), body))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			httpjson.Error(w, http.StatusRequestEntityTooLarge, "a package is at most 2 GiB", nil)
			return
		}
		svc.WriteError(w, r, err)
		return
	}
	e := entry{Location: loc, SHA256: a.SHA256, Name: p.Name, Arch: p.Arch, EVR: p.EVR()}
	e.Primary, e.Filelists, e.Other = p.Entries(a.SHA256, loc, time.Now().Unix(), a.Size)
	kept := es[:0:0]
	for _, old := range es {
		if old.Location != loc {
			kept = append(kept, old)
		}
	}
	if err := saveIndex(ctx, svc, rp, append(kept, e)); err != nil {
		svc.WriteError(w, r, err)
		return
	}
	writeAudit(rc, r, "content.upload", path, map[string]any{"sha256": a.SHA256, "size": a.Size, "overwrite": exists})
	httpjson.Write(w, http.StatusCreated, map[string]string{"package": p.Name, "version": p.EVR(), "arch": p.Arch, "path": path})
}

func remove(rc *format.RequestContext, p string, w http.ResponseWriter, r *http.Request) {
	ctx, svc, rp := r.Context(), rc.Svc, rc.Repo
	path := "/" + p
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
	if _, err := dropMissing(ctx, svc, rp); err != nil {
		svc.WriteError(w, r, err)
		return
	}
	writeAudit(rc, r, "content.delete", path, nil)
	w.WriteHeader(http.StatusNoContent)
}

// dropMissing removes the entries whose package is gone and returns how many.
func dropMissing(ctx context.Context, svc *format.Services, rp *repo.Repository) (int, error) {
	es, a, err := loadIndex(ctx, svc, rp)
	if err != nil || a == nil {
		return 0, err
	}
	var keep []entry
	for _, e := range es {
		_, err := svc.Assets.Get(ctx, rp.ID, "/"+e.Location)
		switch {
		case err == nil:
			keep = append(keep, e)
		case !errors.Is(err, asset.ErrNotFound):
			return 0, err
		}
	}
	if len(keep) == len(es) {
		return 0, nil
	}
	return len(es) - len(keep), saveIndex(ctx, svc, rp, keep)
}

// Reindex drops the entries of packages a cleanup run removed (hosted only).
func Reindex(ctx context.Context, svc *format.Services, repository string, _ cleanup.Removed) error {
	rp, err := svc.Repos.Get(ctx, repository)
	if err != nil || rp.Type != "hosted" {
		return err
	}
	defer indexLocks.Lock(strconv.FormatInt(rp.ID, 10))()
	_, err = dropMissing(ctx, svc, rp)
	return err
}

func writeAudit(rc *format.RequestContext, r *http.Request, action, path string, details map[string]any) {
	ev := auth.AuditEntry(r, action, "asset", rc.Repo.Name+path, details)
	if err := audit.Write(r.Context(), rc.Svc.Pool, ev); err != nil {
		rc.Svc.Log.ErrorContext(r.Context(), "audit write failed", "err", err)
	}
}
