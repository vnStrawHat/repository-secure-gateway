// Package format routes /repo/{repo}/{path...} to the module of the
// repository's format (spec 009). Modules own their protocol (002 §3).
package format

import (
	"errors"
	"log/slog"
	"net/http"

	"rsg/internal/platform/db"
	"rsg/internal/platform/httpjson"
	"rsg/internal/platform/server"
	"rsg/internal/repository/repo"
	"rsg/internal/security/auth"
	"rsg/internal/security/authz"
)

// RequestContext is what a module gets for one request. Shared services are
// added here as modules start to need them.
type RequestContext struct {
	Repo      *repo.Repository
	Principal *auth.Principal
	Path      string // inside the repo, starts with "/"
	Svc       *Services
	NoRecord  bool // the gateway's own image scanner: no download log
}

type Module interface {
	Name() string // repository format
	Serve(rc *RequestContext, w http.ResponseWriter, r *http.Request)
}

// opener is a module with requests it serves before the access checks: the
// client sends no credentials with them (npm login, spec 035).
type opener interface {
	Open(r *http.Request, path string) bool
}

type Router struct {
	log     *slog.Logger
	repos   *repo.Store
	auth    *auth.Service
	svc     *Services
	modules map[string]Module
}

func NewRouter(svc *Services, authn *auth.Service, mods ...Module) *Router {
	rt := &Router{log: svc.Log, repos: svc.Repos, auth: authn, svc: svc, modules: map[string]Module{}}
	for _, m := range mods {
		rt.modules[m.Name()] = m
	}
	return rt
}

func (rt *Router) Routes(mux server.Mux) {
	mux.Handle("/repo/{repo}/{path...}", rt.auth.Middleware(true)(http.HandlerFunc(rt.serve)))
}

// challenge asks the client for credentials (CLIs only send them after a 401).
func challenge(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Basic realm="rsg"`)
	httpjson.Error(w, http.StatusUnauthorized, "authentication required", nil)
}

func (rt *Router) serve(w http.ResponseWriter, r *http.Request) {
	p := auth.From(r.Context())
	rp, err := rt.repos.Get(r.Context(), r.PathValue("repo"))
	if errors.Is(err, repo.ErrNotFound) {
		if p == nil {
			challenge(w) // do not reveal which repositories exist
			return
		}
		httpjson.Error(w, http.StatusNotFound, "repository not found", nil)
		return
	}
	if err != nil {
		rt.log.ErrorContext(r.Context(), "repository lookup failed", "err", err)
		httpjson.Error(w, db.Status(err), "internal error", nil)
		return
	}
	path := "/" + r.PathValue("path")
	if o, ok := rt.modules[rp.Format].(opener); ok && rp.Status != "offline" && o.Open(r, path) {
		o.(Module).Serve(&RequestContext{Repo: rp, Principal: p, Path: path, Svc: rt.svc}, w, r)
		return
	}
	perm := func(action string) authz.Perm {
		return authz.Perm{Type: "repo", Format: rp.Format, Repo: rp.Name, Action: action}
	}
	scoped := func(action string) bool {
		pm := perm(action)
		pm.Path = path
		return p.Can(pm)
	}
	if !p.Can(perm("browse")) && !p.Can(perm("read")) {
		if p == nil || p.Anonymous {
			challenge(w)
		} else {
			httpjson.Error(w, http.StatusForbidden, "no access to this repository", nil)
		}
		return
	}
	// Content scope (spec 024) on reads; modules check writes against the path they resolve.
	read := r.Method == http.MethodGet || r.Method == http.MethodHead
	if read && !scoped("browse") && !scoped("read") {
		if p == nil || p.Anonymous {
			challenge(w)
		} else {
			httpjson.Error(w, http.StatusForbidden, "no access to this path", nil)
		}
		return
	}
	if rp.Status == "offline" {
		httpjson.Error(w, http.StatusServiceUnavailable, "repository is offline", nil)
		return
	}
	m, ok := rt.modules[rp.Format]
	if !ok {
		httpjson.Error(w, http.StatusNotImplemented, "format "+rp.Format+" is not available yet", nil)
		return
	}
	m.Serve(&RequestContext{Repo: rp, Principal: p, Path: path, Svc: rt.svc}, w, r)
}
