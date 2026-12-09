package docker

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"rsg/internal/security/audit"
	"rsg/internal/security/auth"
	"rsg/internal/storage/asset"
)

const maxManifest = 4 << 20

func (q *request) base() string { return "/v2/" + q.p.Repo + "/" + q.p.Image }

// readOnly answers pushes to a repository whose write policy is deny.
func readOnly(q *request, w http.ResponseWriter) bool {
	if q.Repo.Hosted.WritePolicy == "deny" {
		WriteError(w, http.StatusForbidden, "DENIED", q.Repo.Name+" is read-only", nil)
		return true
	}
	return false
}

// startUpload: POST .../blobs/uploads/ — mount, monolithic, or a session.
func (m *Module) startUpload(q *request, w http.ResponseWriter, r *http.Request) {
	if readOnly(q, w) {
		return
	}
	qs := r.URL.Query()
	if d := qs.Get("mount"); IsDigest(d) && m.mount(q, w, r, d, qs.Get("from")) {
		return
	}
	if d := qs.Get("digest"); d != "" {
		if !IsDigest(d) {
			WriteError(w, http.StatusBadRequest, "DIGEST_INVALID", "unsupported digest", nil)
			return
		}
		m.finish(q, w, r, d, r.Body)
		return
	}
	s, err := m.uploads.start(q.Repo.ID, q.p.Image, q.claims.UID)
	if err != nil {
		m.internal(w, r, err)
		return
	}
	m.progress(q, w, s, http.StatusAccepted)
}

// mount links a blob the user can pull from another repository on the same
// blob store; false falls back to a normal upload.
func (m *Module) mount(q *request, w http.ResponseWriter, r *http.Request, digest, from string) bool {
	ctx := r.Context()
	srcRepo, srcImage, ok := strings.Cut(from, "/")
	if !ok || !q.claims.Allows(from, "pull") {
		return false
	}
	src, err := m.svc.Repos.Get(ctx, srcRepo)
	if err != nil || src.Format != "docker" || src.Type == "group" || src.BlobStoreID != q.Repo.BlobStoreID {
		return false
	}
	a, err := m.svc.Assets.Get(ctx, src.ID, "/"+srcImage+"/blobs/"+digest)
	if err != nil {
		return false
	}
	if _, err := m.svc.Assets.Link(ctx, q.Repo.ID, a.StoreID, "/"+q.p.Image+"/blobs/"+digest, "artifact", "application/octet-stream", a.SHA256, a.Size); err != nil {
		return false
	}
	m.created(q, w, "/blobs/"+digest, digest)
	return true
}

// session handles PATCH, PUT, GET and DELETE on an upload session.
func (m *Module) session(q *request, w http.ResponseWriter, r *http.Request) {
	s := m.uploads.get(q.p.Ref, q.Repo.ID, q.p.Image, q.claims.UID)
	if s == nil {
		WriteError(w, http.StatusNotFound, "BLOB_UPLOAD_UNKNOWN", "upload unknown", nil)
		return
	}
	switch r.Method {
	case http.MethodGet:
		s.mu.Lock()
		m.progress(q, w, s, http.StatusNoContent)
		s.mu.Unlock()
	case http.MethodDelete:
		m.uploads.remove(s)
		w.WriteHeader(http.StatusNoContent)
	case http.MethodPatch:
		s.mu.Lock()
		defer s.mu.Unlock()
		if !m.appendTo(w, r, s) {
			return
		}
		m.progress(q, w, s, http.StatusAccepted)
	case http.MethodPut:
		d := r.URL.Query().Get("digest")
		if !IsDigest(d) {
			WriteError(w, http.StatusBadRequest, "DIGEST_INVALID", "digest query parameter required", nil)
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if !m.appendTo(w, r, s) {
			return
		}
		f, err := os.Open(s.file)
		if err != nil {
			m.internal(w, r, err)
			return
		}
		defer f.Close()
		if m.finish(q, w, r, d, f) {
			m.uploads.remove(s)
		}
	default:
		WriteError(w, http.StatusMethodNotAllowed, "UNSUPPORTED", r.Method+" is not supported here", nil)
	}
}

// appendTo writes the request body at the end of the session file; a
// Content-Range that does not start at the current size → 416.
func (m *Module) appendTo(w http.ResponseWriter, r *http.Request, s *session) bool {
	if cr := r.Header.Get("Content-Range"); cr != "" {
		start, _, _ := strings.Cut(strings.TrimPrefix(cr, "bytes="), "-")
		if n, err := strconv.ParseInt(start, 10, 64); err != nil || n != s.size {
			w.Header().Set("Range", rangeHeader(s.size))
			WriteError(w, http.StatusRequestedRangeNotSatisfiable, "BLOB_UPLOAD_INVALID", "chunk out of order", nil)
			return false
		}
	}
	f, err := os.OpenFile(s.file, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		m.internal(w, r, err)
		return false
	}
	n, err := io.Copy(f, r.Body)
	s.size += n
	s.touch()
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		WriteError(w, http.StatusBadRequest, "BLOB_UPLOAD_INVALID", "reading the chunk failed", nil)
		return false
	}
	return true
}

func rangeHeader(size int64) string {
	if size == 0 {
		return "0-0"
	}
	return "0-" + strconv.FormatInt(size-1, 10)
}

func (m *Module) progress(q *request, w http.ResponseWriter, s *session, status int) {
	h := w.Header()
	h.Set("Location", q.base()+"/blobs/uploads/"+s.id)
	h.Set("Docker-Upload-UUID", s.id)
	h.Set("Range", rangeHeader(s.size))
	h.Set("Content-Length", "0")
	w.WriteHeader(status)
}

func (m *Module) created(q *request, w http.ResponseWriter, suffix, digest string) {
	w.Header().Set("Location", q.base()+suffix)
	w.Header().Set("Docker-Content-Digest", digest)
	w.Header().Set("Content-Length", "0")
	w.WriteHeader(http.StatusCreated)
}

// finish stores body as the blob digest and verifies it; false when a
// response other than 201 was written.
func (m *Module) finish(q *request, w http.ResponseWriter, r *http.Request, digest string, body io.Reader) bool {
	ctx := r.Context()
	path := "/" + q.p.Image + "/blobs/" + digest
	a, err := m.svc.Store(ctx, q.Repo, path, "artifact", "application/octet-stream", nil, body)
	if err != nil {
		m.internal(w, r, err)
		return false
	}
	if "sha256:"+a.SHA256 != digest {
		if err := m.svc.Assets.Delete(ctx, q.Repo.ID, path); err != nil {
			m.svc.Log.ErrorContext(ctx, "removing a corrupt blob failed", "err", err)
		}
		WriteError(w, http.StatusBadRequest, "DIGEST_INVALID", "content does not match the digest", nil)
		return false
	}
	m.created(q, w, "/blobs/"+digest, digest)
	return true
}

// putManifest stores a manifest whose references all exist in this image,
// by digest and, for a tag, under the tag (spec 016 "Push").
func (m *Module) putManifest(q *request, w http.ResponseWriter, r *http.Request) {
	if readOnly(q, w) {
		return
	}
	ctx, p := r.Context(), q.p
	body, err := io.ReadAll(io.LimitReader(r.Body, maxManifest+1))
	if err != nil || len(body) > maxManifest {
		WriteError(w, http.StatusBadRequest, "MANIFEST_INVALID", "manifest too large or unreadable", nil)
		return
	}
	mf, err := ParseManifest(r.Header.Get("Content-Type"), body)
	if err != nil {
		WriteError(w, http.StatusBadRequest, "MANIFEST_INVALID", err.Error(), nil)
		return
	}
	digest := Digest(body)
	if IsDigest(p.Ref) && p.Ref != digest {
		WriteError(w, http.StatusBadRequest, "DIGEST_INVALID", "manifest does not match the digest in the URL", nil)
		return
	}
	for kind, ds := range map[string][]string{"blobs": mf.Blobs, "manifests": mf.Manifests} {
		for _, d := range ds {
			if _, err := m.svc.Assets.Get(ctx, q.Repo.ID, "/"+p.Image+"/"+kind+"/"+d); err != nil {
				WriteError(w, http.StatusBadRequest, "MANIFEST_BLOB_UNKNOWN", "referenced content not pushed: "+d, map[string]string{"digest": d})
				return
			}
		}
	}
	tag := ""
	if !IsDigest(p.Ref) {
		tag = p.Ref
		defer m.locks.Lock(strconv.FormatInt(q.Repo.ID, 10) + "/" + p.Image + ":" + tag)()
		cur, err := m.svc.Assets.Get(ctx, q.Repo.ID, "/"+p.Image+"/manifests/"+tag)
		if err != nil && !errors.Is(err, asset.ErrNotFound) {
			m.internal(w, r, err)
			return
		}
		if cur != nil && q.Repo.Hosted.WritePolicy == "allow_once" && "sha256:"+cur.SHA256 != digest {
			WriteError(w, http.StatusForbidden, "DENIED", "tag "+tag+" is immutable in "+q.Repo.Name, nil)
			return
		}
	}
	if _, err := m.svc.Store(ctx, q.Repo, "/"+p.Image+"/manifests/"+digest, "artifact", mf.MediaType, nil, bytes.NewReader(body)); err != nil {
		m.internal(w, r, err)
		return
	}
	if tag != "" {
		coord := &asset.Coord{Name: p.Image, Version: tag}
		if _, err := m.svc.Store(ctx, q.Repo, "/"+p.Image+"/manifests/"+tag, "metadata", mf.MediaType, coord, bytes.NewReader(body)); err != nil {
			m.internal(w, r, err)
			return
		}
		ev := auth.AuditEntry(r, "content.upload", "asset", q.Repo.Name+"/"+p.Image+":"+tag, map[string]any{"digest": digest})
		if err := audit.Write(ctx, m.svc.Pool, ev); err != nil {
			m.svc.Log.ErrorContext(ctx, "audit write failed", "err", err)
		}
	}
	if isImage(mf.MediaType) {
		if err := m.QueueScan(context.WithoutCancel(ctx), q.Repo, strings.TrimPrefix(digest, "sha256:")); err != nil {
			m.svc.Log.ErrorContext(ctx, "queueing image scan failed", "err", err)
		}
	}
	m.created(q, w, "/manifests/"+digest, digest)
}
