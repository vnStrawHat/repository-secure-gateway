package apt

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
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

const (
	maxUpload = 2 << 30
	maxHead   = 16 << 20
	// indexPath is a hosted repository's stored index: every package's
	// control fields with Filename, Size and SHA256.
	indexPath = "/.rsg/Packages"
)

// indexLocks serialize changes to one hosted repository's stored index.
var indexLocks format.Locks

func loadIndex(ctx context.Context, svc *format.Services, rp *repo.Repository) ([]Paragraph, *asset.Asset, error) {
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
	return ParseParagraphs(b), a, nil
}

func saveIndex(ctx context.Context, svc *format.Services, rp *repo.Repository, ps []Paragraph) error {
	_, err := svc.Store(ctx, rp, indexPath, "metadata", "text/plain", nil, bytes.NewReader(Render(ps)))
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
	p, err := ReadDeb(head)
	if err != nil {
		httpjson.Error(w, http.StatusBadRequest, "not a Debian package: "+err.Error(), nil)
		return
	}
	if p.Arch != "all" && !slices.Contains(rp.Apt.Architectures, p.Arch) {
		httpjson.Error(w, http.StatusBadRequest, "the package is for "+p.Arch+", which "+rp.Name+" does not list (architectures: "+
			strings.Join(rp.Apt.Architectures, " ")+"); add it to the repository's architectures first", nil)
		return
	}
	path := "/" + PoolPath(p)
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
		httpjson.Error(w, http.StatusConflict, p.Name+" "+p.Version+" ("+p.Arch+") is already stored; "+rp.Name+" does not allow overwriting a package", nil)
		return
	}
	ps, _, err := loadIndex(ctx, svc, rp)
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	a, err := svc.Store(ctx, rp, path, "artifact", contentType(path), ptr(coordOf(p.Control)),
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
	entry := append(Paragraph{}, p.Control...)
	entry = entry.Set("Filename", path[1:]).Set("Size", strconv.FormatInt(a.Size, 10)).Set("SHA256", a.SHA256)
	kept := ps[:0:0]
	for _, old := range ps {
		if old.Get("Filename") != path[1:] {
			kept = append(kept, old)
		}
	}
	if err := saveIndex(ctx, svc, rp, append(kept, entry)); err != nil {
		svc.WriteError(w, r, err)
		return
	}
	writeAudit(rc, r, "content.upload", path, map[string]any{"sha256": a.SHA256, "size": a.Size, "overwrite": exists})
	httpjson.Write(w, http.StatusCreated, map[string]string{"package": p.Name, "version": p.Version, "architecture": p.Arch, "path": path})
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
	ps, a, err := loadIndex(ctx, svc, rp)
	if err != nil || a == nil {
		return 0, err
	}
	var keep []Paragraph
	for _, p := range ps {
		path := "/" + p.Get("Filename")
		if !validPath(path) {
			continue // junk: no stored file can have this path
		}
		_, err := svc.Assets.Get(ctx, rp.ID, path)
		switch {
		case err == nil:
			keep = append(keep, p)
		case !errors.Is(err, asset.ErrNotFound):
			return 0, err
		}
	}
	if len(keep) == len(ps) {
		return 0, nil
	}
	return len(ps) - len(keep), saveIndex(ctx, svc, rp, keep)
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

// validPath reports whether path can name a stored asset: the database
// rejects text that is not UTF-8 or holds a NUL byte (a corrupt index).
func validPath(path string) bool {
	return utf8.ValidString(path) && strings.IndexByte(path, 0) < 0
}
