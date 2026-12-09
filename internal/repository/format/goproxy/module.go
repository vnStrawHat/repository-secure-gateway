package goproxy

import (
	"net/http"
	"strings"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/format"
	"rsg/internal/supplychain/policy"
)

// Module serves Go module proxy repositories (proxy, group).
type Module struct{}

func New() *Module { return &Module{} }

func (*Module) Name() string { return "go" }

func (m *Module) Serve(rc *format.RequestContext, w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		httpjson.Error(w, http.StatusMethodNotAllowed, "Go repositories are read-only", nil)
		return
	}
	p, err := ParsePath(rc.Path)
	if err != nil {
		httpjson.Error(w, http.StatusNotFound, err.Error(), nil)
		return
	}
	switch p.Kind {
	case KindList:
		m.list(rc, p, w, r)
	case KindLatest:
		m.latest(rc, p, w, r)
	case KindSumDB:
		m.sumdb(rc, p, w, r)
	default:
		m.file(rc, p, w, r)
	}
}

// file serves .info, .mod and .zip from the first
// leaf that has them; .zip goes through the policy.
func (m *Module) file(rc *format.RequestContext, p Path, w http.ResponseWriter, r *http.Request) {
	ctx, svc := r.Context(), rc.Svc
	coord := p.Coord()
	if p.Kind != KindZip {
		coord = nil // only the module zip is a component file (download log, policy)
	}
	a, holder, err := svc.Locate(ctx, rc.Repo, rc.Path, p.StorageKind(rc.Path), coord)
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	if p.Kind == KindZip {
		d, err := svc.Enforce(r, rc, holder, *coord)
		if err != nil {
			svc.WriteError(w, r, err)
			return
		}
		if d.Action == policy.Block {
			httpjson.Error(w, http.StatusForbidden, "blocked by policy: "+strings.Join(d.Reasons, "; "), nil)
			return
		}
	}
	if p.Kind == KindInfo || p.Kind == KindLatest {
		a.ContentType = "application/json"
	}
	svc.ServeAsset(w, r, rc, holder, a)
}
