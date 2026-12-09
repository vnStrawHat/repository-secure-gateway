package pypi

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/format"
	"rsg/internal/security/audit"
	"rsg/internal/security/auth"
	"rsg/internal/storage/asset"
)

const maxField = 1 << 20 // metadata fields (description included)

// upload handles a twine upload: multipart fields first, then the
// distribution in "content", streamed into the blob store (spec 014).
func (m *Module) upload(rc *format.RequestContext, w http.ResponseWriter, r *http.Request) {
	bad := func(msg string) { httpjson.Error(w, http.StatusBadRequest, msg, nil) }
	mr, err := r.MultipartReader()
	if err != nil {
		bad("expected a multipart/form-data upload")
		return
	}
	fields := map[string]string{}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			bad(`missing the "content" file`)
			return
		}
		if err != nil {
			bad("malformed multipart body")
			return
		}
		if part.FormName() != "content" {
			b, err := io.ReadAll(io.LimitReader(part, maxField+1))
			if err != nil || len(b) > maxField {
				bad("field " + part.FormName() + " is too large")
				return
			}
			if _, seen := fields[part.FormName()]; !seen { // repeated fields (classifiers) keep the first
				fields[part.FormName()] = string(b)
			}
			continue
		}
		m.store(rc, w, r, fields, part)
		return
	}
}

func (m *Module) store(rc *format.RequestContext, w http.ResponseWriter, r *http.Request, fields map[string]string, content io.Reader) {
	ctx, svc, rp := r.Context(), rc.Svc, rc.Repo
	bad := func(msg string) { httpjson.Error(w, http.StatusBadRequest, msg, nil) }
	filename := ""
	if p, ok := content.(interface{ FileName() string }); ok {
		filename = p.FileName()
	}
	switch {
	case fields[":action"] != "file_upload":
		bad(`":action" must be "file_upload"`)
		return
	case fields["name"] == "" || fields["version"] == "":
		bad(`"name" and "version" are required before "content"`)
		return
	case filename == "" || strings.ContainsAny(filename, `/\`):
		bad("invalid file name")
		return
	}
	dist, err := ParseFilename(filename)
	if err != nil {
		bad(err.Error())
		return
	}
	project := Normalize(fields["name"])
	if dist.Project != project || !sameVersion(dist.Version, fields["version"]) {
		bad(filename + " does not match " + fields["name"] + " " + fields["version"])
		return
	}

	defer locks.Lock(strconv.FormatInt(rp.ID, 10) + "/" + project)()
	path := "/packages/" + project + "/" + filename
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
	rc.Path = path // uploads post to the repository root; scopes match the file path
	switch {
	case !rc.Can(action) && (rc.Principal == nil || rc.Principal.Anonymous):
		w.Header().Set("WWW-Authenticate", `Basic realm="rsg"`)
		httpjson.Error(w, http.StatusUnauthorized, "authentication required", nil)
		return
	case !rc.Can(action):
		httpjson.Error(w, http.StatusForbidden, "missing permission to "+action+" in "+rp.Name, nil)
		return
	case rp.Hosted.WritePolicy == "deny":
		httpjson.Error(w, http.StatusForbidden, rp.Name+" is read-only", nil)
		return
	case rp.Hosted.WritePolicy == "allow_once" && exists:
		httpjson.Error(w, http.StatusConflict, "file already exists: "+filename, nil)
		return
	}

	coord := asset.Coord{Name: project, Version: dist.Version}
	a, err := svc.Store(ctx, rp, path, "artifact", "application/octet-stream", &coord, content)
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	if want := fields["sha256_digest"]; want != "" && !strings.EqualFold(want, a.SHA256) {
		if err := svc.Assets.Delete(ctx, rp.ID, path); err != nil {
			svc.Log.ErrorContext(ctx, "removing a corrupt upload failed", "err", err)
		}
		bad("sha256_digest does not match the uploaded file")
		return
	}

	pg := &Page{Name: project}
	if cur, err := svc.Assets.Get(ctx, rp.ID, "/simple/"+project+"/"); err == nil {
		b, err := svc.ReadAll(ctx, cur)
		if err == nil {
			pg, err = Parse(cur.ContentType, b, project)
		}
		if err != nil {
			svc.WriteError(w, r, err)
			return
		}
	} else if !errors.Is(err, asset.ErrNotFound) {
		svc.WriteError(w, r, err)
		return
	}
	pg.Add(File{Filename: filename, URL: filename, Hashes: map[string]string{"sha256": a.SHA256},
		RequiresPython: fields["requires_python"], UploadTime: time.Now().UTC().Format(time.RFC3339), Size: a.Size})
	doc := pg.JSON(func(f File) string { return f.Filename })
	if _, err := svc.Store(ctx, rp, "/simple/"+project+"/", "metadata", jsonType, nil, bytes.NewReader(doc)); err != nil {
		svc.WriteError(w, r, err)
		return
	}
	ev := auth.AuditEntry(r, "content.upload", "asset", rp.Name+path, map[string]any{"sha256": a.SHA256, "size": a.Size, "overwrite": exists})
	if err := audit.Write(ctx, svc.Pool, ev); err != nil {
		svc.Log.ErrorContext(ctx, "audit write failed", "err", err)
	}
	w.WriteHeader(http.StatusOK)
}

// sameVersion compares the version in a file name with the declared one;
// build tools write the normalized form, so case and separators may differ.
func sameVersion(a, b string) bool {
	clean := strings.NewReplacer("_", "", "-", "", ".", "").Replace
	return strings.EqualFold(clean(a), clean(b))
}
