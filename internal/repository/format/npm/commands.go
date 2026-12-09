package npm

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"time"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/format"
	"rsg/internal/security/audit"
	"rsg/internal/security/auth"
	"rsg/internal/storage/asset"
)

// Hosted write commands other than publish (spec 035): unpublish,
// deprecate and dist-tag. They act on the versions the client sees: a
// version the policy blocks is neither listed to the client nor removed.

// allowed checks a write on the package path; on refusal it writes the
// response.
func allowed(rc *format.RequestContext, w http.ResponseWriter, p Path, action string) bool {
	c := *rc
	c.Path = "/" + p.Package
	switch {
	case !c.Can(action) && (rc.Principal == nil || rc.Principal.Anonymous):
		w.Header().Set("WWW-Authenticate", `Basic realm="rsg"`)
		httpjson.Error(w, http.StatusUnauthorized, "authentication required", nil)
	case !c.Can(action):
		httpjson.Error(w, http.StatusForbidden, "missing permission to "+action+" in "+rc.Repo.Name, nil)
	case rc.Repo.Hosted.WritePolicy == "deny":
		httpjson.Error(w, http.StatusForbidden, rc.Repo.Name+" is read-only", nil)
	default:
		return true
	}
	return false
}

// hostedDoc is the stored packument of a hosted package with the versions
// the client may see.
type hostedDoc struct {
	doc     *Packument
	visible map[string]bool
}

func (m *Module) loadHosted(rc *format.RequestContext, p Path, r *http.Request) (*hostedDoc, error) {
	ctx, svc := r.Context(), rc.Svc
	a, err := svc.Assets.Get(ctx, rc.Repo.ID, p.StoragePath())
	if errors.Is(err, asset.ErrNotFound) {
		return nil, format.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	b, err := svc.ReadAll(ctx, a)
	if err != nil {
		return nil, err
	}
	doc, err := ParsePackument(b)
	if err != nil {
		return nil, err
	}
	visible, err := visibleVersions(ctx, svc, rc.Repo, p, doc)
	return &hostedDoc{doc, visible}, err
}

// save stores the packument, or deletes it when no version is left.
func (h *hostedDoc) save(rc *format.RequestContext, p Path, r *http.Request) error {
	ctx, svc := r.Context(), rc.Svc
	if len(h.doc.Versions) == 0 {
		return svc.DeleteIfStored(ctx, rc.Repo.ID, p.StoragePath())
	}
	h.doc.Time["modified"] = time.Now().UTC().Format(timeLayout)
	_, err := svc.Store(ctx, rc.Repo, p.StoragePath(), "metadata", "application/json", nil, bytes.NewReader(h.doc.Bytes()))
	return err
}

// remove deletes versions: their tarballs (and so their components) and
// their packument entries; dist-tags are repaired.
func (h *hostedDoc) remove(rc *format.RequestContext, p Path, r *http.Request, versions []string) error {
	for _, v := range versions {
		file := Path{Kind: KindTarball, Package: p.Package, File: p.Name + "-" + v + ".tgz"}
		if err := rc.Svc.DeleteIfStored(r.Context(), rc.Repo.ID, file.StoragePath()); err != nil {
			return err
		}
		delete(h.doc.Versions, v)
		delete(h.doc.Time, v)
	}
	h.doc.repairTags()
	return nil
}

func (m *Module) audit(rc *format.RequestContext, r *http.Request, action string, p Path, details map[string]any) {
	ev := auth.AuditEntry(r, action, "component", "npm:"+rc.Repo.Name+"/"+p.Package, details)
	if err := audit.Write(r.Context(), rc.Svc.Pool, ev); err != nil {
		rc.Svc.Log.ErrorContext(r.Context(), "audit write failed", "err", err)
	}
}

// update applies a PUT of a whole packument without attachments: npm
// unpublish of one version (versions dropped) and npm deprecate (the
// deprecated field of versions). Adding versions needs npm publish.
func (m *Module) update(rc *format.RequestContext, p Path, w http.ResponseWriter, r *http.Request, body []byte) {
	in, err := ParsePackument(body)
	if err != nil || (in.Name() != "" && in.Name() != p.Package) {
		httpjson.Error(w, http.StatusBadRequest, "body is not the packument of "+p.Package, nil)
		return
	}
	defer locks.Lock(strconv.FormatInt(rc.Repo.ID, 10) + "/" + p.Package)()
	h, err := m.loadHosted(rc, p, r)
	if err != nil {
		rc.Svc.WriteError(w, r, err)
		return
	}
	var removed, deprecated []string
	for v := range h.doc.Versions {
		if !h.visible[v] {
			continue
		}
		got, ok := in.Versions[v]
		if !ok {
			removed = append(removed, v)
			continue
		}
		msg, _ := got["deprecated"].(string)
		if old, _ := h.doc.Versions[v]["deprecated"].(string); msg != old {
			deprecated = append(deprecated, v)
		}
	}
	for v := range in.Versions {
		if !h.visible[v] {
			httpjson.Error(w, http.StatusBadRequest, "version "+v+" is not published; use npm publish", nil)
			return
		}
	}
	tags := map[string]string{}
	for tag, v := range in.DistTags {
		if _, ok := in.Versions[v]; ok {
			tags[tag] = v
		}
	}
	for tag, v := range h.doc.DistTags {
		if !h.visible[v] { // the client could not see this tag
			tags[tag] = v
		}
	}
	retag := !maps.Equal(tags, h.doc.DistTags)
	if len(removed) == 0 && len(deprecated) == 0 && !retag {
		httpjson.Write(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	if (len(removed) > 0 && !allowed(rc, w, p, "delete")) || ((len(deprecated) > 0 || retag) && !allowed(rc, w, p, "edit")) {
		return
	}
	slices.Sort(removed)
	slices.Sort(deprecated)
	for _, v := range deprecated {
		if msg, _ := in.Versions[v]["deprecated"].(string); msg != "" {
			h.doc.Versions[v]["deprecated"] = msg
		} else {
			delete(h.doc.Versions[v], "deprecated")
		}
	}
	h.doc.DistTags = tags
	err = h.remove(rc, p, r, removed)
	if err == nil {
		err = h.save(rc, p, r)
	}
	if err != nil {
		rc.Svc.WriteError(w, r, err)
		return
	}
	if len(removed) > 0 {
		m.audit(rc, r, "content.delete", p, map[string]any{"versions": removed})
	}
	if len(deprecated) > 0 || retag {
		m.audit(rc, r, "content.update", p, map[string]any{"deprecated": deprecated, "dist_tags": h.doc.DistTags})
	}
	httpjson.Write(w, http.StatusOK, map[string]any{"ok": true})
}

// unpublish handles DELETE of the packument (all versions the client sees)
// or of one tarball (its version). A tarball already gone answers 200: the
// client deletes it after a PUT that removed its version.
func (m *Module) unpublish(rc *format.RequestContext, p Path, w http.ResponseWriter, r *http.Request) {
	pkg := Path{Kind: KindPackument, Package: p.Package, Scope: p.Scope, Name: p.Name}
	if !allowed(rc, w, pkg, "delete") {
		return
	}
	defer locks.Lock(strconv.FormatInt(rc.Repo.ID, 10) + "/" + p.Package)()
	h, err := m.loadHosted(rc, pkg, r)
	if errors.Is(err, format.ErrNotFound) && p.Kind == KindTarball {
		httpjson.Write(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	if err != nil {
		rc.Svc.WriteError(w, r, err)
		return
	}
	var versions []string
	for v := range h.doc.Versions {
		if h.visible[v] && (p.Kind == KindPackument || v == p.Version) {
			versions = append(versions, v)
		}
	}
	if len(versions) == 0 {
		httpjson.Write(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	slices.Sort(versions)
	if err := h.remove(rc, pkg, r, versions); err != nil {
		rc.Svc.WriteError(w, r, err)
		return
	}
	if err := h.save(rc, pkg, r); err != nil {
		rc.Svc.WriteError(w, r, err)
		return
	}
	m.audit(rc, r, "content.delete", pkg, map[string]any{"versions": versions})
	httpjson.Write(w, http.StatusOK, map[string]any{"ok": true})
}

// distTags lists the dist-tags of the document the client sees (any
// repository type).
func (m *Module) distTags(rc *format.RequestContext, p Path, w http.ResponseWriter, r *http.Request) {
	doc, _, err := m.document(rc, Path{Kind: KindPackument, Package: p.Package, Scope: p.Scope, Name: p.Name}, r)
	if err != nil {
		rc.Svc.WriteError(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, doc.DistTags)
}

// distTag adds (PUT, body: the version as a JSON string) or removes (DELETE)
// a dist-tag of a hosted package.
func (m *Module) distTag(rc *format.RequestContext, p Path, w http.ResponseWriter, r *http.Request) {
	pkg := Path{Kind: KindPackument, Package: p.Package, Scope: p.Scope, Name: p.Name}
	if !allowed(rc, w, pkg, "edit") {
		return
	}
	var version string
	if r.Method == http.MethodPut {
		b, _ := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
		if json.Unmarshal(b, &version) != nil || version == "" {
			httpjson.Error(w, http.StatusBadRequest, "body must be the version as a JSON string", nil)
			return
		}
	} else if p.Tag == "latest" {
		httpjson.Error(w, http.StatusBadRequest, "the latest tag cannot be removed", nil)
		return
	}
	defer locks.Lock(strconv.FormatInt(rc.Repo.ID, 10) + "/" + p.Package)()
	h, err := m.loadHosted(rc, pkg, r)
	if err != nil {
		rc.Svc.WriteError(w, r, err)
		return
	}
	if r.Method == http.MethodPut {
		if !h.visible[version] {
			httpjson.Error(w, http.StatusBadRequest, "version "+version+" is not published", nil)
			return
		}
		h.doc.DistTags[p.Tag] = version
	} else {
		if _, ok := h.doc.DistTags[p.Tag]; !ok {
			httpjson.Error(w, http.StatusNotFound, "no dist-tag "+p.Tag, nil)
			return
		}
		delete(h.doc.DistTags, p.Tag)
	}
	if err := h.save(rc, pkg, r); err != nil {
		rc.Svc.WriteError(w, r, err)
		return
	}
	m.audit(rc, r, "content.update", pkg, map[string]any{"dist_tags": h.doc.DistTags})
	httpjson.Write(w, http.StatusOK, map[string]any{"ok": true})
}
