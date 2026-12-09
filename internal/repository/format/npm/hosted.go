package npm

import (
	"bytes"
	"errors"
	"net/http"
	"strconv"
	"time"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/format"
	"rsg/internal/security/audit"
	"rsg/internal/security/auth"
	"rsg/internal/storage/asset"
)

// maxPublish bounds a publish body (the tarball travels base64 inside JSON).
const maxPublish = 512 << 20

// publish handles `npm publish`: PUT of a packument carrying one version and
// its tarball as a base64 attachment (spec 012 "Publish").
func (m *Module) publish(rc *format.RequestContext, p Path, w http.ResponseWriter, r *http.Request, body []byte) {
	ctx, svc, rp := r.Context(), rc.Svc, rc.Repo
	pub, err := ParsePublish(body)
	if err != nil {
		httpjson.Error(w, http.StatusBadRequest, err.Error(), nil)
		return
	}
	if pub.Name != p.Package {
		httpjson.Error(w, http.StatusBadRequest, "package name in the body does not match the URL", nil)
		return
	}
	var version, file string
	var tgz []byte
	for v := range pub.Versions {
		version = v
	}
	for f, b := range pub.Attachments {
		file, tgz = f, b
	}
	tp, err := ParsePath("/" + p.Package + "/-/" + file)
	if err != nil || tp.Version != version {
		httpjson.Error(w, http.StatusBadRequest, "attachment "+file+" does not match version "+version, nil)
		return
	}

	defer locks.Lock(strconv.FormatInt(rp.ID, 10) + "/" + p.Package)()
	_, err = svc.Stored(ctx, rp.ID, tp.StoragePath())
	exists := err == nil
	if err != nil && !errors.Is(err, asset.ErrNotFound) {
		svc.WriteError(w, r, err)
		return
	}
	action := "add"
	if exists {
		action = "edit"
	}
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
		httpjson.Error(w, http.StatusForbidden, "cannot publish over the previously published versions: "+version, nil)
		return
	}

	coord := tp.Coord()
	a, err := svc.Store(ctx, rp, tp.StoragePath(), "artifact", "application/octet-stream", &coord, bytes.NewReader(tgz))
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	doc := NewPackument(p.Package)
	if cur, err := svc.Assets.Get(ctx, rp.ID, p.StoragePath()); err == nil {
		b, err := svc.ReadAll(ctx, cur)
		if err == nil {
			doc, err = ParsePackument(b)
		}
		if err != nil {
			svc.WriteError(w, r, err)
			return
		}
	} else if !errors.Is(err, asset.ErrNotFound) {
		svc.WriteError(w, r, err)
		return
	}
	manifest := pub.Versions[version]
	if dist, ok := manifest["dist"].(map[string]any); ok {
		dist["tarball"] = file // made absolute per request when served
	}
	doc.AddVersion(version, manifest, time.Now())
	for tag, v := range pub.DistTags {
		doc.DistTags[tag] = v
	}
	if _, err := svc.Store(ctx, rp, p.StoragePath(), "metadata", "application/json", nil, bytes.NewReader(doc.Bytes())); err != nil {
		svc.WriteError(w, r, err)
		return
	}
	ev := auth.AuditEntry(r, "content.upload", "asset", rp.Name+tp.StoragePath(), map[string]any{"sha256": a.SHA256, "size": a.Size, "overwrite": exists})
	if err := audit.Write(ctx, svc.Pool, ev); err != nil {
		svc.Log.ErrorContext(ctx, "audit write failed", "err", err)
	}
	httpjson.Write(w, http.StatusCreated, map[string]any{"ok": true, "id": p.Package})
}
