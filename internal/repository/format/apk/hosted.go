package apk

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/cleanup"
	"rsg/internal/repository/format"
	"rsg/internal/repository/repo"
	"rsg/internal/security/audit"
	"rsg/internal/security/auth"
	"rsg/internal/security/authz"
	"rsg/internal/storage/asset"
)

const maxUpload = 256 << 20

// indexLocks serialize changes to one hosted repository's stored indexes.
var indexLocks format.Locks

// textPath is the stored plain index of an architecture (hosted).
func textPath(arch string) string { return "/" + arch + "/APKINDEX" }

func loadText(ctx context.Context, svc *format.Services, rp *repo.Repository, arch string) ([]Record, *asset.Asset, error) {
	a, err := svc.Assets.Get(ctx, rp.ID, textPath(arch))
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
	return ParseText(b), a, nil
}

func saveText(ctx context.Context, svc *format.Services, rp *repo.Repository, arch string, rs []Record) error {
	_, err := svc.Store(ctx, rp, textPath(arch), "metadata", "text/plain", nil, bytes.NewReader(RenderText(rs)))
	return err
}

func upload(rc *format.RequestContext, w http.ResponseWriter, r *http.Request) {
	ctx, svc, rp := r.Context(), rc.Svc, rc.Repo
	add := authz.Perm{Type: "repo", Format: rp.Format, Repo: rp.Name, Action: "add"}
	if !rc.Principal.Can(add) && denied(rc, w, "edit", rc.Path) { // before reading 256 MiB
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxUpload))
	if err != nil {
		httpjson.Error(w, http.StatusRequestEntityTooLarge, "a package is at most 256 MiB", nil)
		return
	}
	p, err := ReadPackage(body)
	if err != nil {
		httpjson.Error(w, http.StatusBadRequest, "not an apk package: "+err.Error(), nil)
		return
	}
	path := "/" + p.Arch + "/" + p.Record.File()
	if strings.Count(rc.Path, "/") == 2 && rc.Path != path {
		httpjson.Error(w, http.StatusBadRequest, "the package is "+p.Arch+" "+p.Record.File()+": upload it to "+path, nil)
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
		httpjson.Error(w, http.StatusConflict, p.Name+" "+p.Version+" is already stored; "+rp.Name+" does not allow overwriting a package", nil)
		return
	}
	rs, _, err := loadText(ctx, svc, rp, p.Arch)
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	a, err := svc.Store(ctx, rp, path, "artifact", "application/vnd.apk", ptr(coordOf(p.Record)), bytes.NewReader(body))
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	kept := rs[:0:0]
	for _, old := range rs {
		if old.File() != p.Record.File() {
			kept = append(kept, old)
		}
	}
	if err := saveText(ctx, svc, rp, p.Arch, append(kept, p.Record)); err != nil {
		svc.WriteError(w, r, err)
		return
	}
	writeAudit(rc, r, "content.upload", path, map[string]any{"sha256": a.SHA256, "size": a.Size, "overwrite": exists})
	httpjson.Write(w, http.StatusCreated, map[string]string{"name": p.Name, "version": p.Version, "arch": p.Arch, "path": path})
}

func remove(rc *format.RequestContext, arch, file string, w http.ResponseWriter, r *http.Request) {
	ctx, svc, rp := r.Context(), rc.Svc, rc.Repo
	path := "/" + arch + "/" + file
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
	if err := dropMissing(ctx, svc, rp, arch); err != nil {
		svc.WriteError(w, r, err)
		return
	}
	writeAudit(rc, r, "content.delete", path, nil)
	w.WriteHeader(http.StatusNoContent)
}

// dropMissing removes the records of an architecture whose package is gone.
func dropMissing(ctx context.Context, svc *format.Services, rp *repo.Repository, arch string) error {
	rs, a, err := loadText(ctx, svc, rp, arch)
	if err != nil || a == nil {
		return err
	}
	var keep []Record
	for _, rec := range rs {
		path := "/" + arch + "/" + rec.File()
		if !validPath(path) {
			continue // junk: no stored file can have this path
		}
		_, err := svc.Assets.Get(ctx, rp.ID, path)
		switch {
		case err == nil:
			keep = append(keep, rec)
		case !errors.Is(err, asset.ErrNotFound):
			return err
		}
	}
	if len(keep) == len(rs) {
		return nil
	}
	return saveText(ctx, svc, rp, arch, keep)
}

// Reindex drops the records of packages a cleanup run removed (hosted only).
func Reindex(ctx context.Context, svc *format.Services, repository string, _ cleanup.Removed) error {
	rp, err := svc.Repos.Get(ctx, repository)
	if err != nil || rp.Type != "hosted" {
		return err
	}
	defer indexLocks.Lock(strconv.FormatInt(rp.ID, 10))()
	arches := map[string]bool{} // every architecture with a stored index
	after := ""
	for {
		page, err := svc.Assets.List(ctx, rp.ID, "/", after, 500)
		if err != nil {
			return err
		}
		for _, a := range page {
			if arch, ok := strings.CutSuffix(strings.TrimPrefix(a.Path, "/"), "/APKINDEX"); ok && !strings.Contains(arch, "/") {
				arches[arch] = true
			}
		}
		if len(page) < 500 {
			break
		}
		after = page[len(page)-1].Path
	}
	for arch := range arches {
		if err := dropMissing(ctx, svc, rp, arch); err != nil {
			return err
		}
	}
	return nil
}

func writeAudit(rc *format.RequestContext, r *http.Request, action, path string, details map[string]any) {
	ev := auth.AuditEntry(r, action, "asset", rc.Repo.Name+path, details)
	if err := audit.Write(r.Context(), rc.Svc.Pool, ev); err != nil {
		rc.Svc.Log.ErrorContext(r.Context(), "audit write failed", "err", err)
	}
}

// validPath reports whether path can name a stored asset: the database
// rejects text that is not UTF-8 or holds a NUL byte (a corrupt index).
func validPath(path string) bool {
	return utf8.ValidString(path) && strings.IndexByte(path, 0) < 0
}
