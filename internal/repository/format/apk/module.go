package apk

import (
	"net/http"
	"strings"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/format"
	"rsg/internal/security/authz"
)

// Module serves apk repositories (hosted, proxy, group).
type Module struct{}

func New() *Module { return &Module{} }

func (*Module) Name() string { return "apk" }

const indexFile = "APKINDEX.tar.gz"

func keyFile(key string) string { return key + ".rsa.pub" }

func (m *Module) Serve(rc *format.RequestContext, w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(rc.Path, "/"), "/")
	read := r.Method == http.MethodGet || r.Method == http.MethodHead
	pkgPath := len(parts) == 2 && archRE.MatchString(parts[0]) && strings.HasSuffix(parts[1], ".apk")
	switch {
	case read && len(parts) == 1 && rc.Repo.Signing != nil && parts[0] == keyFile(rc.Repo.Signing.Key):
		servePublicKey(rc, w, r)
	case read && len(parts) == 2 && archRE.MatchString(parts[0]) && parts[1] == indexFile:
		serveIndex(rc, parts[0], w, r)
	case read && pkgPath:
		servePackage(rc, parts[0], parts[1], w, r)
	case read:
		httpjson.Error(w, http.StatusNotFound, "not an apk repository path: /<arch>/"+indexFile+" or /<arch>/<name>-<version>.apk", nil)
	case r.Method != http.MethodPut && r.Method != http.MethodDelete:
		w.Header().Set("Allow", "GET, HEAD, PUT, DELETE")
		httpjson.Error(w, http.StatusMethodNotAllowed, "method not allowed", nil)
	case rc.Repo.Type != "hosted":
		w.Header().Set("Allow", "GET, HEAD")
		httpjson.Error(w, http.StatusMethodNotAllowed, "only hosted repositories accept changes", nil)
	case r.Method == http.MethodPut && (pkgPath || len(parts) == 1 && strings.HasSuffix(parts[0], ".apk")):
		upload(rc, w, r)
	case r.Method == http.MethodDelete && pkgPath:
		remove(rc, parts[0], parts[1], w, r)
	default:
		httpjson.Error(w, http.StatusNotFound, "upload a package with PUT <repository URL>/<file>.apk; delete one at /<arch>/<name>-<version>.apk", nil)
	}
}

func servePublicKey(rc *format.RequestContext, w http.ResponseWriter, r *http.Request) {
	k, err := rc.Svc.SigningKey(r.Context(), rc.Repo.Signing.Key)
	if err != nil {
		rc.Svc.WriteError(w, r, err)
		return
	}
	format.ServeBytes(w, r, "text/plain; charset=utf-8", k.Fingerprint, startTime, []byte(k.Public))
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
