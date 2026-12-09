package yum

import (
	"net/http"
	"strings"
	"time"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/format"
	"rsg/internal/security/authz"
)

// Module serves yum repositories (hosted, proxy, group).
type Module struct{}

func New() *Module { return &Module{} }

func (*Module) Name() string { return "yum" }

var startTime = time.Now()

const repomdPath = "repodata/repomd.xml"

func (m *Module) Serve(rc *format.RequestContext, w http.ResponseWriter, r *http.Request) {
	p := strings.TrimPrefix(rc.Path, "/")
	read := r.Method == http.MethodGet || r.Method == http.MethodHead
	switch {
	case read && rc.Repo.Signing != nil && p == rc.Repo.Signing.Key+".asc":
		servePublicKey(rc, w, r)
	case read && (p == repomdPath || p == repomdPath+".asc"):
		serveRepomd(rc, p == repomdPath+".asc", w, r)
	case read && strings.HasPrefix(p, "repodata/"):
		serveMeta(rc, p, w, r)
	case read && strings.HasSuffix(p, ".rpm") && validLocation(p):
		servePackage(rc, p, w, r)
	case read:
		httpjson.Error(w, http.StatusNotFound, "not a yum repository path: repodata/... or <location>.rpm", nil)
	case r.Method != http.MethodPut && r.Method != http.MethodDelete:
		w.Header().Set("Allow", "GET, HEAD, PUT, DELETE")
		httpjson.Error(w, http.StatusMethodNotAllowed, "method not allowed", nil)
	case rc.Repo.Type != "hosted":
		w.Header().Set("Allow", "GET, HEAD")
		httpjson.Error(w, http.StatusMethodNotAllowed, "only hosted repositories accept changes", nil)
	case r.Method == http.MethodPut && strings.HasSuffix(p, ".rpm"):
		upload(rc, w, r)
	case r.Method == http.MethodDelete && strings.HasSuffix(p, ".rpm") && validLocation(p):
		remove(rc, p, w, r)
	default:
		httpjson.Error(w, http.StatusNotFound, "upload a package with PUT <repository URL>/<file>.rpm; delete one at its Packages/ path", nil)
	}
}

// validLocation accepts a relative path without "..", schemes or backslashes.
func validLocation(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, "://") || strings.Contains(p, "\\") {
		return false
	}
	for _, s := range strings.Split(p, "/") {
		if s == "" || s == "." || s == ".." {
			return false
		}
	}
	return true
}

func servePublicKey(rc *format.RequestContext, w http.ResponseWriter, r *http.Request) {
	k, err := rc.Svc.SigningKey(r.Context(), rc.Repo.Signing.Key)
	if err != nil {
		rc.Svc.WriteError(w, r, err)
		return
	}
	format.ServeBytes(w, r, "application/pgp-keys", k.Fingerprint, startTime, []byte(k.Public))
}

// denied writes 401 or 403 when the principal may not act on path; it reports whether it did.
func denied(rc *format.RequestContext, w http.ResponseWriter, action, path string) bool {
	if rc.Principal.Can(authz.Perm{Type: "repo", Format: rc.Repo.Format, Repo: rc.Repo.Name, Action: action, Path: path}) {
		return false
	}
	if rc.Principal == nil || rc.Principal.Anonymous {
		w.Header().Set("WWW-Authenticate", `Basic realm="rsg"`)
		httpjson.Error(w, http.StatusUnauthorized, "authentication required", nil)
	} else {
		httpjson.Error(w, http.StatusForbidden, "missing permission to "+action+" "+path+" in "+rc.Repo.Name, nil)
	}
	return true
}

func contentType(name string) string {
	switch {
	case strings.HasSuffix(name, ".rpm"):
		return "application/x-rpm"
	case strings.HasSuffix(name, ".asc"):
		return "application/pgp-signature"
	case strings.HasSuffix(name, ".gz"):
		return "application/gzip"
	case strings.HasSuffix(name, ".xz"):
		return "application/x-xz"
	case strings.HasSuffix(name, ".zst"):
		return "application/zstd"
	case strings.HasSuffix(name, ".bz2"):
		return "application/x-bzip2"
	case strings.HasSuffix(name, ".xml"):
		return "application/xml"
	}
	return "application/octet-stream"
}
