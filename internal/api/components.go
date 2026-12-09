package api

import (
	"context"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/browse"
	"rsg/internal/repository/format"
	"rsg/internal/repository/repo"
	"rsg/internal/security/auth"
	"rsg/internal/storage/asset"
	"rsg/internal/supplychain/intel"
	"rsg/internal/supplychain/policy"
)

// leaves returns the hosted and proxy repositories behind rp.
func (a *API) leaves(ctx context.Context, rp *repo.Repository) ([]*repo.Repository, error) {
	return (&format.Services{Repos: a.repos}).Leaves(ctx, rp)
}

// stored lists the versions of a component stored in the leaves, with the
// leaf that holds each (first in lookup order).
func (a *API) stored(ctx context.Context, leaves []*repo.Repository, sc browse.Scope, ns, name string) ([]string, map[string]*repo.Repository, error) {
	holder := map[string]*repo.Repository{}
	var versions []string
	for _, l := range leaves {
		rows, _ := a.pool.Query(ctx, `SELECT version FROM component c WHERE c.repo_id = $1 AND c.namespace = $2 AND c.name = $3 AND `+
			browse.Visible("c", 4), append([]any{l.ID, ns, name}, sc.Args()...)...)
		vs, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return nil, nil, err
		}
		for _, v := range vs {
			if holder[v] == nil {
				holder[v] = l
				versions = append(versions, v)
			}
		}
	}
	return versions, holder, nil
}

// pickLeaf is the leaf a version is evaluated for: the one storing it, else
// the first proxy (where a client would get it), else the first leaf.
func pickLeaf(leaves []*repo.Repository, holder *repo.Repository) *repo.Repository {
	if holder != nil {
		return holder
	}
	for _, l := range leaves {
		if l.Type == "proxy" {
			return l
		}
	}
	if len(leaves) > 0 {
		return leaves[0]
	}
	return nil
}

// checkVersion explains the decision for one version (the why panel).
func (a *API) checkVersion(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	r.SetPathValue("name", q.Get("repository"))
	rp, ok := a.visible(w, r)
	if !ok {
		return
	}
	if q.Get("name") == "" || q.Get("version") == "" {
		httpjson.Error(w, http.StatusUnprocessableEntity, "name and version are required", nil)
		return
	}
	ctx := r.Context()
	leaves, err := a.leaves(ctx, rp)
	if err != nil {
		a.internal(w, r, err)
		return
	}
	c := asset.Coord{Namespace: q.Get("namespace"), Name: q.Get("name"), Version: q.Get("version")}
	_, holder, err := a.stored(ctx, leaves, browse.Scope{}, c.Namespace, c.Name) // a policy question, not stored content
	if err != nil {
		a.internal(w, r, err)
		return
	}
	leaf := pickLeaf(leaves, holder[c.Version])
	if leaf == nil {
		httpjson.Error(w, http.StatusNotFound, "no hosted or proxy member", nil)
		return
	}
	x, err := a.policy.Explain(ctx, format.Target(leaf), c)
	if err != nil {
		a.internal(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, map[string]any{"action": x.Action, "reasons": nonNil(x.Reasons), "steps": x.Steps,
		"advisories": x.Advisories, "package": packageKey(rp.Format, c), "repository": leaf.Name})
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func packageKey(fmt string, c asset.Coord) string {
	if fmt == "docker" || fmt == "helm" || fmt == "raw" || fmt == "apk" || fmt == "apt" || fmt == "yum" {
		return c.Name
	}
	return intel.PackageKey(fmt, c)
}

type versionView struct {
	Version    string   `json:"version"`
	Action     string   `json:"action"`
	Reasons    []string `json:"reasons"`
	Repository string   `json:"repository"`
}

type advisoryView struct {
	intel.Match
	Versions []string `json:"versions"`
	// Ranges are the version ranges of the package the advisory affects;
	// Listed counts the versions it names one by one (spec 070).
	Ranges []rangeView `json:"ranges"`
	Listed int         `json:"listed"`
}

// rangeView is one stretch of affected versions: from Introduced ("0": from
// the first version) up to, not including, Fixed or Limit, or up to and
// including LastAffected; open when none is set.
type rangeView struct {
	Introduced   string `json:"introduced"`
	Fixed        string `json:"fixed,omitempty"`
	LastAffected string `json:"last_affected,omitempty"`
	Limit        string `json:"limit,omitempty"`
}

// rangesOf flattens the affected entries of one advisory, their events in the
// order of the match (policy.Engine.Affected): each "introduced" event opens
// a stretch and the next closing event ends it. Equal stretches
// of several entries count once.
func rangesOf(entries []intel.Affected) (out []rangeView, listed int) {
	out = []rangeView{}
	add := func(r rangeView) {
		if !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	for _, e := range entries {
		listed += len(e.Versions)
		for _, r := range e.Ranges {
			var cur *rangeView
			for _, ev := range r.Events {
				switch {
				case ev.Introduced != "":
					if cur != nil {
						add(*cur)
					}
					cur = &rangeView{Introduced: ev.Introduced}
				case cur == nil:
				case ev.Fixed != "":
					cur.Fixed = ev.Fixed
				case ev.LastAffected != "":
					cur.LastAffected = ev.LastAffected
				case ev.Limit != "" && ev.Limit != "*": // "*" bounds nothing
					cur.Limit = ev.Limit
				}
				if cur != nil && *cur != (rangeView{Introduced: cur.Introduced}) {
					add(*cur)
					cur = nil
				}
			}
			if cur != nil {
				add(*cur)
			}
		}
	}
	return out, listed
}

// components lists the stored versions of a component with their decision
// and the advisories that affect them.
func (a *API) components(w http.ResponseWriter, r *http.Request) {
	rp, ok := a.visible(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	if q.Get("name") == "" {
		httpjson.Error(w, http.StatusUnprocessableEntity, "name is required", nil)
		return
	}
	ctx := r.Context()
	leaves, err := a.leaves(ctx, rp)
	if err != nil {
		a.internal(w, r, err)
		return
	}
	versions, holder, err := a.stored(ctx, leaves, scopeOf(auth.From(ctx), rp, leaves), q.Get("namespace"), q.Get("name"))
	if err != nil {
		a.internal(w, r, err)
		return
	}
	slices.SortFunc(versions, func(x, y string) int { return policy.Compare(rp.Format, y, x) })
	out := []versionView{}
	advs := []*advisoryView{}
	byID := map[string]*advisoryView{}
	// The affected entries of the package, by the member they were looked up for.
	affected := map[string]map[string][]intel.Affected{}
	for _, v := range versions {
		c := asset.Coord{Namespace: q.Get("namespace"), Name: q.Get("name"), Version: v}
		x, err := a.policy.Explain(ctx, format.Target(holder[v]), c)
		if err != nil {
			a.internal(w, r, err)
			return
		}
		if len(x.Advisories) > 0 && affected[holder[v].Name] == nil {
			if affected[holder[v].Name], err = a.policy.Affected(ctx, format.Target(holder[v]), c); err != nil {
				a.internal(w, r, err)
				return
			}
		}
		out = append(out, versionView{Version: v, Action: x.Action, Reasons: nonNil(x.Reasons), Repository: holder[v].Name})
		for _, m := range x.Advisories {
			av := byID[m.ID]
			if av == nil {
				av = &advisoryView{Match: m}
				av.Ranges, av.Listed = rangesOf(affected[holder[v].Name][m.ID])
				// Oldest stretch first, in the format's own version order.
				slices.SortStableFunc(av.Ranges, func(x, y rangeView) int { return policy.Compare(rp.Format, x.Introduced, y.Introduced) })
				byID[m.ID] = av
				advs = append(advs, av)
			}
			av.Versions = append(av.Versions, v)
		}
	}
	wl := false
	for _, l := range leaves {
		if got, err := a.policy.GetWhitelist(ctx, l.Name); err == nil && got.Enabled {
			wl = true
		}
	}
	httpjson.Write(w, http.StatusOK, map[string]any{"repository": rp.Name, "format": rp.Format, "namespace": q.Get("namespace"),
		"name": q.Get("name"), "package": packageKey(rp.Format, asset.Coord{Namespace: q.Get("namespace"), Name: q.Get("name")}),
		"whitelist_enabled": wl, "versions": out, "advisories": advs})
}
