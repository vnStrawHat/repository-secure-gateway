package maven

import (
	"net/http"
	"strings"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/format"
)

// Module serves Maven repositories (hosted, proxy, group).
type Module struct{}

// locks are per repo + artifact: the allow_once check and the store are one
// step, and a rebuild does not race them (package level: Rebuild runs
// outside a module).
var locks format.Locks

func New() *Module { return &Module{} }

func (*Module) Name() string { return "maven" }

func (m *Module) Serve(rc *format.RequestContext, w http.ResponseWriter, r *http.Request) {
	p, err := ParsePath(rc.Path)
	if err != nil {
		httpjson.Error(w, http.StatusNotFound, "not a Maven path: "+err.Error(), nil)
		return
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		m.get(rc, p, w, r)
	case http.MethodPut:
		if rc.Repo.Type != "hosted" {
			w.Header().Set("Allow", "GET, HEAD")
			httpjson.Error(w, http.StatusMethodNotAllowed, "only hosted repositories accept uploads", nil)
			return
		}
		m.deploy(rc, p, w, r)
	default:
		w.Header().Set("Allow", "GET, HEAD, PUT")
		httpjson.Error(w, http.StatusMethodNotAllowed, "method not allowed", nil)
	}
}

// contentType of a stored file, by extension.
func contentType(path string) string {
	switch {
	case strings.HasSuffix(path, ".pom"), strings.HasSuffix(path, ".xml"):
		return "application/xml"
	case strings.HasSuffix(path, ".jar"), strings.HasSuffix(path, ".war"), strings.HasSuffix(path, ".ear"):
		return "application/java-archive"
	case strings.HasSuffix(path, ".module"):
		return "application/json"
	case strings.HasSuffix(path, ".md5"), strings.HasSuffix(path, ".sha1"), strings.HasSuffix(path, ".sha256"),
		strings.HasSuffix(path, ".sha512"), strings.HasSuffix(path, ".asc"):
		return "text/plain"
	}
	return "application/octet-stream"
}
