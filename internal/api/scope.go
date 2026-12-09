package api

import (
	"rsg/internal/repository/browse"
	"rsg/internal/repository/repo"
	"rsg/internal/security/auth"
	"rsg/internal/security/authz"
)

// seePerms are the permissions that make a repository visible (canSee) and
// its paths readable (the format router).
func seePerms(rp *repo.Repository) []authz.Perm {
	return []authz.Perm{repoPerm("repo", rp, "browse"), repoPerm("repo", rp, "read"), repoPerm("repo-admin", rp, "read")}
}

// canSeePath reports whether p may browse or read path in rp (spec 024).
func canSeePath(p *auth.Principal, rp *repo.Repository, path string) bool {
	for _, perm := range seePerms(rp) {
		perm.Path = path
		if p.Can(perm) {
			return true
		}
	}
	return false
}

// scopes collects, per leaf id, the content scopes of the repositories the
// caller sees it through (spec 034).
type scopes map[int64]*struct {
	all   bool
	paths []string
}

// add records that leaf is seen through via.
func (sc scopes) add(p *auth.Principal, leaf, via *repo.Repository) {
	e := sc[leaf.ID]
	if e == nil {
		e = &struct {
			all   bool
			paths []string
		}{}
		sc[leaf.ID] = e
	}
	paths, all := authz.Scope(p.Privs, seePerms(via)...)
	e.all = e.all || all
	e.paths = append(e.paths, paths...)
}

func (sc scopes) browse() browse.Scope {
	out := browse.Scope{IDs: []int64{}, Res: []string{}}
	for id, e := range sc {
		if !e.all {
			out.IDs = append(out.IDs, id)
			out.Res = append(out.Res, authz.PathsRegex(e.paths))
		}
	}
	return out
}

// scopeOf is the scope of the caller over leaves seen through rp.
func scopeOf(p *auth.Principal, rp *repo.Repository, leaves []*repo.Repository) browse.Scope {
	sc := scopes{}
	for _, l := range leaves {
		sc.add(p, l, rp)
	}
	return sc.browse()
}
