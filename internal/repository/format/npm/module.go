package npm

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/format"
)

// Module serves npm repositories (hosted, proxy, group).
type Module struct{}

// locks are per repo + package: publishes, packument edits and rebuilds are
// serialized (package level: Rebuild runs outside a module).
var locks format.Locks

func New() *Module { return &Module{} }

func (*Module) Name() string { return "npm" }

func (m *Module) Serve(rc *format.RequestContext, w http.ResponseWriter, r *http.Request) {
	path := rc.Path
	if r.Method == http.MethodDelete { // built from the tarball URL's path (spec 035)
		path = strings.TrimPrefix(path, "/repo/"+rc.Repo.Name)
	}
	p, err := ParsePath(path)
	if err != nil {
		httpjson.Error(w, http.StatusNotFound, "not an npm path: "+err.Error(), nil)
		return
	}
	get := r.Method == http.MethodGet || r.Method == http.MethodHead
	hosted := rc.Repo.Type == "hosted"
	switch {
	case p.Kind == KindWhoami && get:
		whoami(rc, w)
	case p.Kind == KindPing && get:
		httpjson.Write(w, http.StatusOK, map[string]any{})
	case p.Kind == KindSearch && get:
		m.search(rc, w, r)
	case p.Kind == KindAudit && r.Method == http.MethodPost:
		m.auditBulk(rc, w, r)
	case p.Kind == KindUser && r.Method == http.MethodPut:
		login(rc, p, w, r)
	case p.Kind == KindToken && r.Method == http.MethodDelete:
		logout(rc, p, w, r)
	case p.Kind == KindDistTags && get:
		m.distTags(rc, p, w, r)
	case p.Kind == KindDistTags && hosted && p.Tag != "" && (r.Method == http.MethodPut || r.Method == http.MethodDelete):
		m.distTag(rc, p, w, r)
	case p.Kind == KindPackument && get && p.Rev == "":
		m.packument(rc, p, w, r)
	case p.Kind == KindTarball && get && p.Rev == "":
		m.tarball(rc, p, w, r)
	case p.Kind == KindPackument && r.Method == http.MethodPut && hosted:
		m.put(rc, p, w, r)
	case (p.Kind == KindPackument || p.Kind == KindTarball) && r.Method == http.MethodDelete && hosted:
		m.unpublish(rc, p, w, r)
	default:
		httpjson.Error(w, http.StatusMethodNotAllowed, r.Method+" is not supported here", nil)
	}
}

// Open lets `npm login` reach the module before the access checks: the
// client sends no credentials with it.
func (*Module) Open(r *http.Request, path string) bool {
	p, err := ParsePath(path)
	return err == nil && p.Kind == KindUser && r.Method == http.MethodPut
}

// put is npm publish (a body with attachments) or a packument update.
func (m *Module) put(rc *format.RequestContext, p Path, w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPublish))
	if err != nil {
		httpjson.Error(w, http.StatusRequestEntityTooLarge, "body too large", nil)
		return
	}
	var probe struct {
		Attachments map[string]json.RawMessage `json:"_attachments"`
	}
	if json.Unmarshal(body, &probe) == nil && len(probe.Attachments) == 0 {
		m.update(rc, p, w, r, body)
		return
	}
	m.publish(rc, p, w, r, body)
}

func whoami(rc *format.RequestContext, w http.ResponseWriter) {
	if rc.Principal == nil || rc.Principal.Anonymous {
		httpjson.Error(w, http.StatusUnauthorized, "not signed in", nil)
		return
	}
	httpjson.Write(w, http.StatusOK, map[string]string{"username": rc.Principal.Username})
}

// tarballURL is the gateway URL of a tarball of pkg in the requested repo.
func tarballURL(rc *format.RequestContext, r *http.Request, pkg string) func(file string) string {
	base := format.BaseURL(r) + "/repo/" + rc.Repo.Name + "/" + pkg + "/-/"
	return func(file string) string { return base + file }
}
