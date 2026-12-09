package pypi

import (
	"net/http"
	"strings"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/format"
)

const jsonType = "application/vnd.pypi.simple.v1+json"

// Module serves PyPI repositories (hosted, proxy, group).
type Module struct{}

// Package level: Rebuild runs outside a module.
var (
	locks format.Locks // per repo + project: uploads and rebuilds are serialized
	roots rootCaches   // root index (spec 034)
)

func New() *Module { return &Module{} }

func (*Module) Name() string { return "pypi" }

func (m *Module) Serve(rc *format.RequestContext, w http.ResponseWriter, r *http.Request) {
	p := rc.Path
	read := r.Method == http.MethodGet || r.Method == http.MethodHead
	switch {
	case r.Method == http.MethodPost && (p == "/" || p == "/legacy" || p == "/legacy/"):
		if rc.Repo.Type != "hosted" {
			httpjson.Error(w, http.StatusMethodNotAllowed, "only hosted repositories accept uploads", nil)
			return
		}
		m.upload(rc, w, r)
	case read && p == "/simple/":
		m.root(rc, w, r)
	case read && p == "/simple":
		http.Redirect(w, r, "/repo/"+rc.Repo.Name+"/simple/", http.StatusMovedPermanently)
	case read && strings.HasPrefix(p, "/simple/"):
		m.page(rc, w, r)
	case read && strings.HasPrefix(p, "/packages/"):
		m.file(rc, w, r)
	case read:
		httpjson.Error(w, http.StatusNotFound, "not found", nil)
	default:
		httpjson.Error(w, http.StatusMethodNotAllowed, r.Method+" is not supported here", nil)
	}
}

// gatewayURLs gives the gateway URL of a file of project in the requested repo.
func gatewayURLs(rc *format.RequestContext, r *http.Request, project string) func(File) string {
	base := format.BaseURL(r) + "/repo/" + rc.Repo.Name + "/packages/" + project + "/"
	return func(f File) string { return base + f.Filename }
}
