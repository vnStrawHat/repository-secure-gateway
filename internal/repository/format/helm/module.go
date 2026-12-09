package helm

import (
	"net/http"
	"strings"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/format"
	"rsg/internal/security/authz"
)

// Module serves Helm repositories (hosted, proxy, group).
type Module struct{}

func New() *Module { return &Module{} }

func (*Module) Name() string { return "helm" }

// parseChartPath splits /charts/<name>/<name>-<version>.tgz.
func parseChartPath(p string) (name, ver string, ok bool) {
	parts := strings.Split(p, "/")
	if len(parts) != 4 || parts[0] != "" || parts[1] != "charts" || !nameRE.MatchString(parts[2]) {
		return "", "", false
	}
	name = parts[2]
	ver, ok = strings.CutPrefix(parts[3], name+"-")
	if !ok {
		return "", "", false
	}
	ver, ok = strings.CutSuffix(ver, ".tgz")
	return name, ver, ok && ver != ""
}

func (m *Module) Serve(rc *format.RequestContext, w http.ResponseWriter, r *http.Request) {
	name, ver, chart := parseChartPath(rc.Path)
	read := r.Method == http.MethodGet || r.Method == http.MethodHead
	switch {
	case read && rc.Path == "/index.yaml":
		serveIndex(rc, w, r)
	case read && chart:
		serveChart(rc, name, ver, w, r)
	case read:
		httpjson.Error(w, http.StatusNotFound, "not a chart repository path: /index.yaml or /charts/<name>/<name>-<version>.tgz", nil)
	case r.Method != http.MethodPut && r.Method != http.MethodDelete:
		w.Header().Set("Allow", "GET, HEAD, PUT, DELETE")
		httpjson.Error(w, http.StatusMethodNotAllowed, "method not allowed", nil)
	case rc.Repo.Type != "hosted":
		w.Header().Set("Allow", "GET, HEAD")
		httpjson.Error(w, http.StatusMethodNotAllowed, "only hosted repositories accept changes", nil)
	case r.Method == http.MethodPut && strings.HasSuffix(rc.Path, ".tgz") && (chart || strings.Count(rc.Path, "/") == 1):
		upload(rc, w, r)
	case r.Method == http.MethodDelete && chart:
		remove(rc, name, ver, w, r)
	default:
		httpjson.Error(w, http.StatusNotFound, "upload a packaged chart with PUT <repository URL>/<file>.tgz; delete one at /charts/<name>/<name>-<version>.tgz", nil)
	}
}

// can checks an action on the chart path the request resolves to (content scopes see it).
func can(rc *format.RequestContext, action, path string) bool {
	return rc.Principal.Can(authz.Perm{Type: "repo", Format: rc.Repo.Format, Repo: rc.Repo.Name, Action: action, Path: path})
}

// denied writes 401 or 403 when the principal may not act on path; it reports whether it did.
func denied(rc *format.RequestContext, w http.ResponseWriter, action, path string) bool {
	if can(rc, action, path) {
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
