package api

import (
	"context"
	"errors"
	"net/http"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/repo"
	"rsg/internal/security/auth"
	"rsg/internal/security/authz"
)

func repoPerm(typ string, rp *repo.Repository, action string) authz.Perm {
	return authz.Perm{Type: typ, Format: rp.Format, Repo: rp.Name, Action: action}
}

// repoView is a repository as the API returns it.
type repoView struct {
	*repo.Repository
	CanEdit bool `json:"can_edit"`
}

func view(p *auth.Principal, rp *repo.Repository) repoView {
	return repoView{rp, p != nil && p.Can(repoPerm("repo-admin", rp, "edit"))}
}

func canSee(p *auth.Principal, rp *repo.Repository) bool {
	return p.Can(repoPerm("repo", rp, "browse")) || p.Can(repoPerm("repo-admin", rp, "read"))
}

func (a *API) listRepos(w http.ResponseWriter, r *http.Request) {
	p := auth.From(r.Context())
	if p == nil {
		httpjson.Error(w, http.StatusUnauthorized, "sign in required", nil)
		return
	}
	all, err := a.repos.List(r.Context())
	if err != nil {
		a.internal(w, r, err)
		return
	}
	out := []repoView{}
	for _, rp := range all {
		if canSee(p, rp) {
			out = append(out, view(p, rp))
		}
	}
	httpjson.Write(w, http.StatusOK, out)
}

// visible returns the repository, or writes 401/404 (a repo the principal
// cannot see does not exist for it).
func (a *API) visible(w http.ResponseWriter, r *http.Request) (*repo.Repository, bool) {
	p := auth.From(r.Context())
	if p == nil {
		httpjson.Error(w, http.StatusUnauthorized, "sign in required", nil)
		return nil, false
	}
	rp, err := a.repos.Get(r.Context(), r.PathValue("name"))
	if errors.Is(err, repo.ErrNotFound) || (err == nil && !canSee(p, rp)) {
		httpjson.Error(w, http.StatusNotFound, "repository not found", nil)
		return nil, false
	}
	if err != nil {
		a.internal(w, r, err)
		return nil, false
	}
	return rp, true
}

func (a *API) getRepo(w http.ResponseWriter, r *http.Request) {
	if rp, ok := a.visible(w, r); ok {
		httpjson.Write(w, http.StatusOK, view(auth.From(r.Context()), rp))
	}
}

// writeErr maps repo store errors to responses.
func (a *API) writeErr(w http.ResponseWriter, r *http.Request, err error) {
	var ve *repo.ValidationError
	switch {
	case errors.As(err, &ve):
		httpjson.Error(w, http.StatusUnprocessableEntity, "invalid repository", ve.Fields)
	case errors.Is(err, repo.ErrExists):
		httpjson.Error(w, http.StatusConflict, "a repository with this name exists", nil)
	case errors.Is(err, repo.ErrInUse):
		httpjson.Error(w, http.StatusConflict, "repository is a member of a group", nil)
	case errors.Is(err, repo.ErrMoving):
		httpjson.Error(w, http.StatusConflict, "repository is moving between blob stores", nil)
	case errors.Is(err, repo.ErrNotFound):
		httpjson.Error(w, http.StatusNotFound, "repository not found", nil)
	default:
		a.internal(w, r, err)
	}
}

func (a *API) respondRepo(w http.ResponseWriter, r *http.Request, status int, name string) {
	rp, err := a.repos.Get(r.Context(), name)
	if err != nil {
		a.writeErr(w, r, err)
		return
	}
	httpjson.Write(w, status, view(auth.From(r.Context()), rp))
}

func (a *API) createRepo(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("repositories", "edit")) {
		return
	}
	var in repo.Repository
	if !httpjson.Decode(w, r, &in) {
		return
	}
	if err := a.repos.Create(r.Context(), &in, auth.AuditEntry(r, "repository.create", "", "", nil)); err != nil {
		a.writeErr(w, r, err)
		return
	}
	a.loadIntel(r.Context(), &in)
	a.respondRepo(w, r, http.StatusCreated, in.Name)
}

func (a *API) updateRepo(w http.ResponseWriter, r *http.Request) {
	rp, ok := a.visible(w, r)
	if !ok || !need(w, r, repoPerm("repo-admin", rp, "edit")) {
		return
	}
	var in repo.Repository
	if !httpjson.Decode(w, r, &in) {
		return
	}
	if err := a.repos.Update(r.Context(), rp.Name, &in, auth.AuditEntry(r, "repository.update", "", "", nil)); err != nil {
		a.writeErr(w, r, err)
		return
	}
	a.closedToAnonymous(rp.Anonymous && !in.Anonymous)
	a.loadIntel(r.Context(), &in)
	a.respondRepo(w, r, http.StatusOK, rp.Name)
}

func (a *API) setRepoStatus(w http.ResponseWriter, r *http.Request) {
	rp, ok := a.visible(w, r)
	if !ok || !need(w, r, repoPerm("repo-admin", rp, "edit")) {
		return
	}
	var in struct {
		Status string `json:"status"`
	}
	if !httpjson.Decode(w, r, &in) {
		return
	}
	if in.Status != "active" && in.Status != "offline" {
		httpjson.Error(w, http.StatusUnprocessableEntity, "invalid status", map[string]string{"status": `must be "active" or "offline"`})
		return
	}
	if err := a.repos.SetOnline(r.Context(), rp.Name, in.Status == "active", auth.AuditEntry(r, "repository.status", "", "", nil)); err != nil {
		a.writeErr(w, r, err)
		return
	}
	a.respondRepo(w, r, http.StatusOK, rp.Name)
}

func (a *API) deleteRepo(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("repositories", "edit")) {
		return
	}
	old, _ := a.repos.Get(r.Context(), r.PathValue("name"))
	if err := a.repos.Delete(r.Context(), r.PathValue("name"), auth.AuditEntry(r, "repository.delete", "", "", nil)); err != nil {
		a.writeErr(w, r, err)
		return
	}
	a.closedToAnonymous(old != nil && old.Anonymous)
	w.WriteHeader(http.StatusNoContent)
}

// closedToAnonymous ends anonymous registry tokens when a repository stops
// allowing anonymous access (spec 049): they carry the auth generation.
func (a *API) closedToAnonymous(closed bool) {
	if closed && a.auth != nil {
		a.auth.Bump()
	}
}

// loadIntel queues the first load of the distribution ecosystem a
// repository names (spec 046); scheduled syncs keep it current.
func (a *API) loadIntel(ctx context.Context, rp *repo.Repository) {
	if eco := rp.IntelEcosystem(); eco != "" && a.intel != nil {
		if err := a.intel.EnsureLoaded(ctx, eco); err != nil {
			a.log.ErrorContext(ctx, "intel: queueing first load", "ecosystem", eco, "err", err)
		}
	}
}
