package apt

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"slices"
	"strings"
	"time"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/format"
	"rsg/internal/security/authz"
)

// Module serves apt repositories (hosted, proxy, group).
type Module struct{}

func New() *Module { return &Module{} }

func (*Module) Name() string { return "apt" }

var startTime = time.Now()

func keyFile(key string) string { return key + ".asc" }

func (m *Module) Serve(rc *format.RequestContext, w http.ResponseWriter, r *http.Request) {
	p := strings.TrimPrefix(rc.Path, "/")
	read := r.Method == http.MethodGet || r.Method == http.MethodHead
	suite, rest, dists := distsPath(p)
	switch {
	case read && rc.Repo.Signing != nil && p == keyFile(rc.Repo.Signing.Key):
		servePublicKey(rc, w, r)
	case read && (strings.HasSuffix(p, ".deb") || strings.HasSuffix(p, ".udeb")):
		// Wherever the index puts it (some archives use dists/<suite>/pool/):
		// proxies serve only files a verified index lists.
		servePackage(rc, p, w, r)
	case read && dists:
		serveDists(rc, suite, rest, w, r)
	case read:
		httpjson.Error(w, http.StatusNotFound, "not an apt repository path: dists/<suite>/... or pool/.../<file>.deb", nil)
	case r.Method != http.MethodPut && r.Method != http.MethodDelete:
		w.Header().Set("Allow", "GET, HEAD, PUT, DELETE")
		httpjson.Error(w, http.StatusMethodNotAllowed, "method not allowed", nil)
	case rc.Repo.Type != "hosted":
		w.Header().Set("Allow", "GET, HEAD")
		httpjson.Error(w, http.StatusMethodNotAllowed, "only hosted repositories accept changes", nil)
	case r.Method == http.MethodPut && strings.HasSuffix(p, ".deb"):
		upload(rc, w, r)
	case r.Method == http.MethodDelete && strings.HasPrefix(p, "pool/") && strings.HasSuffix(p, ".deb"):
		remove(rc, p, w, r)
	default:
		httpjson.Error(w, http.StatusNotFound, "upload a package with PUT <repository URL>/<file>.deb; delete one at its pool/ path", nil)
	}
}

// distsPath splits "dists/<suite>/<rest>".
func distsPath(p string) (suite, rest string, ok bool) {
	after, found := strings.CutPrefix(p, "dists/")
	if !found {
		return "", "", false
	}
	suite, rest, ok = strings.Cut(after, "/")
	if !ok || suite == "" || rest == "" || slices.Contains(strings.Split(rest, "/"), "..") {
		return "", "", false
	}
	return suite, rest, true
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

func sha256hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func gz(b []byte) []byte {
	var out bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&out, gzip.BestCompression)
	zw.Write(b)
	zw.Close()
	return out.Bytes()
}

func sortedKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}

func contentType(name string) string {
	switch {
	case strings.HasSuffix(name, ".gz"):
		return "application/gzip"
	case strings.HasSuffix(name, ".xz"):
		return "application/x-xz"
	case strings.HasSuffix(name, ".zst"):
		return "application/zstd"
	case strings.HasSuffix(name, ".deb"):
		return "application/vnd.debian.binary-package"
	}
	return "text/plain; charset=utf-8"
}
