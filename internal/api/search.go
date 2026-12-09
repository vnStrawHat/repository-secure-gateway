package api

import (
	"cmp"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/browse"
	"rsg/internal/repository/format"
	"rsg/internal/repository/repo"
	"rsg/internal/security/auth"
	"rsg/internal/storage/asset"
)

func ids(rs []*repo.Repository) []int64 {
	out := make([]int64, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.ID)
	}
	return out
}

// search: GET /api/v1/search (spec 022). Covers the visible hosted and proxy repositories.
func (a *API) search(w http.ResponseWriter, r *http.Request) {
	p := auth.From(r.Context())
	if p == nil {
		httpjson.Error(w, http.StatusUnauthorized, "sign in required", nil)
		return
	}
	q := r.URL.Query()
	text := strings.TrimSpace(q.Get("q"))
	if len([]rune(text)) < 3 { // trigram index needs three characters
		httpjson.Error(w, http.StatusUnprocessableEntity, "invalid query", map[string]string{"q": "must have at least 3 characters"})
		return
	}
	ctx := r.Context()
	all, err := a.repos.List(ctx)
	if err != nil {
		a.internal(w, r, err)
		return
	}
	// Searchable: visible leaves and the members of visible groups. A member the
	// caller cannot open is shown as (and links through) the first visible group holding it.
	// Each leaf is filtered by the content scopes it is seen through (spec 034).
	shown := map[string]string{}
	var visible []*repo.Repository
	byName := map[string]*repo.Repository{}
	sc := scopes{}
	for _, rp := range all {
		byName[rp.Name] = rp
		if rp.Type != "group" && canSee(p, rp) {
			shown[rp.Name] = rp.Name
			visible = append(visible, rp)
			sc.add(p, rp, rp)
		}
	}
	for _, rp := range all {
		if rp.Type != "group" || !canSee(p, rp) {
			continue
		}
		leaves, err := a.leaves(ctx, rp)
		if err != nil {
			a.internal(w, r, err)
			return
		}
		for _, l := range leaves {
			if _, ok := shown[l.Name]; !ok {
				shown[l.Name] = rp.Name
				visible = append(visible, byName[l.Name])
			}
			sc.add(p, l, rp)
		}
	}
	scope := visible
	if name := q.Get("repository"); name != "" {
		scope = nil
		for _, rp := range all {
			if rp.Name != name || !canSee(p, rp) {
				continue
			}
			if scope, err = a.leaves(ctx, rp); err != nil {
				a.internal(w, r, err)
				return
			}
		}
	}
	res, err := browse.Search(ctx, a.pool, browse.Query{Q: text, Format: q.Get("format"), Repos: ids(scope), AllRepos: ids(visible), Scope: sc.browse(),
		Limit: int(intParam(q.Get("limit"))), Offset: int(intParam(q.Get("offset")))})
	if err != nil {
		a.internal(w, r, err)
		return
	}
	for i := range res.Items {
		res.Items[i].Repository = shown[res.Items[i].Repository]
	}
	if res.File != nil {
		res.File.Repository = shown[res.File.Repository]
	}
	res.Facets["repository"] = mergeFacet(res.Facets["repository"], shown)
	httpjson.Write(w, http.StatusOK, res)
}

// mergeFacet renames facet values through shown and adds up the counts of
// values that now share a name, largest first.
func mergeFacet(in []browse.Facet, shown map[string]string) []browse.Facet {
	sum := map[string]int64{}
	var order []string
	for _, f := range in {
		v := shown[f.Value]
		if _, ok := sum[v]; !ok {
			order = append(order, v)
		}
		sum[v] += f.Count
	}
	out := make([]browse.Facet, 0, len(order))
	for _, v := range order {
		out = append(out, browse.Facet{Value: v, Count: sum[v]})
	}
	slices.SortStableFunc(out, func(x, y browse.Facet) int { return cmp.Compare(y.Count, x.Count) })
	return out
}

// node reads the tree address from the query.
func nodeAt(r *http.Request) browse.At {
	q := r.URL.Query()
	at := browse.At{HasNS: q.Has("namespace"), Namespace: q.Get("namespace"), Name: q.Get("name"), Version: q.Get("version")}
	if at.Name != "" {
		at.HasNS = true
	}
	if at.Name == "" {
		at.Version = ""
	}
	return at
}

// visibleLeaves are the leaves of the visible repository and the caller's
// content scope over them.
func (a *API) visibleLeaves(w http.ResponseWriter, r *http.Request) ([]*repo.Repository, browse.Scope, bool) {
	rp, ok := a.visible(w, r)
	if !ok {
		return nil, browse.Scope{}, false
	}
	leaves, err := a.leaves(r.Context(), rp)
	if err != nil {
		a.internal(w, r, err)
		return nil, browse.Scope{}, false
	}
	return leaves, scopeOf(auth.From(r.Context()), rp, leaves), true
}

// tree: GET /api/v1/repositories/{name}/tree.
func (a *API) tree(w http.ResponseWriter, r *http.Request) {
	leaves, sc, ok := a.visibleLeaves(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	page, err := browse.Children(r.Context(), a.pool, ids(leaves), sc, nodeAt(r), q.Get("filter"),
		int(intParam(q.Get("limit"))), int(intParam(q.Get("offset"))))
	if err != nil {
		a.internal(w, r, err)
		return
	}
	// A version's decision in the member that holds it: the check of the component view (spec 070).
	// Not where it would mislead: a raw file has no policy, and a Docker pull also answers to the image's scan.
	for i := range page.Nodes {
		n := &page.Nodes[i]
		at := slices.IndexFunc(leaves, func(l *repo.Repository) bool { return l.Name == n.Repository })
		if n.Level != "version" || at < 0 || leaves[at].Format == "raw" || leaves[at].Format == "docker" {
			continue
		}
		d, err := a.policy.Check(r.Context(), format.Target(leaves[at]), asset.Coord{Namespace: n.Namespace, Name: n.Name, Version: n.Version})
		if err != nil {
			a.internal(w, r, err)
			return
		}
		n.Action = d.Action
	}
	if page.Nodes == nil {
		page.Nodes = []browse.Node{}
	}
	httpjson.Write(w, http.StatusOK, page)
}

// node: GET /api/v1/repositories/{name}/node.
func (a *API) node(w http.ResponseWriter, r *http.Request) {
	leaves, sc, ok := a.visibleLeaves(w, r)
	if !ok {
		return
	}
	at := nodeAt(r)
	path := r.URL.Query().Get("path")
	if !at.HasNS && path == "" {
		httpjson.Error(w, http.StatusUnprocessableEntity, "namespace, name, version or path is required", nil)
		return
	}
	// The browser's offset from UTC, for the days of a file's downloads; a value no zone has is UTC.
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if offset < -12*60 || offset > 14*60 {
		offset = 0
	}
	d, err := browse.NodeDetail(r.Context(), a.pool, ids(leaves), sc, at, path, offset)
	switch {
	case errors.Is(err, browse.ErrNotFound):
		httpjson.Error(w, http.StatusNotFound, "nothing stored here", nil)
	case err != nil:
		a.internal(w, r, err)
	default:
		// Who downloaded what is security data (as in Malware exposure).
		if !auth.From(r.Context()).Can(sysPerm("policy", "read")) {
			d.Recent = nil
		}
		if d.Level == "file" {
			if holder, err := a.repos.Get(r.Context(), d.Repository); err == nil {
				d.CanDelete = deletable(holder) && auth.From(r.Context()).Can(deletePerm(holder, d.Path))
			}
		}
		httpjson.Write(w, http.StatusOK, d)
	}
}
