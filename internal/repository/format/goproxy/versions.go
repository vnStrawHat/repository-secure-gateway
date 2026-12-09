package goproxy

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"rsg/internal/repository/format"
	"rsg/internal/repository/repo"
	"rsg/internal/supplychain/policy"
	"rsg/internal/supplychain/version"
)

// allowed is the merged, policy-filtered version list of p.Module behind
// rc.Repo, highest first.
func allowed(ctx context.Context, rc *format.RequestContext, p Path) ([]string, error) {
	svc := rc.Svc
	leaves, err := svc.Leaves(ctx, rc.Repo)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	found := false
	var unavailable error
	for _, l := range leaves {
		vs, err := leafList(ctx, svc, l, p)
		switch {
		case errors.Is(err, format.ErrNotFound):
			continue
		case errors.Is(err, format.ErrUnavailable):
			unavailable = errors.Join(unavailable, err)
			continue
		case err != nil:
			return nil, err
		}
		found = true
		ds, err := svc.Policy.Filter(ctx, format.Target(l), "", p.Module, vs)
		if err != nil {
			return nil, err
		}
		for _, v := range vs {
			if d, ok := ds[v]; (!ok || d.Action != policy.Block) && !seen[v] {
				seen[v] = true
				out = append(out, v)
			}
		}
	}
	if !found {
		if unavailable != nil {
			return nil, unavailable
		}
		return nil, format.ErrNotFound
	}
	slices.SortFunc(out, func(a, b string) int { return version.CompareSemver(b, a) })
	return out, nil
}

func leafList(ctx context.Context, svc *format.Services, l *repo.Repository, p Path) ([]string, error) {
	a, _, err := svc.Locate(ctx, l, "/"+p.Escaped+"/@v/list", "metadata", nil)
	if err != nil {
		return nil, err
	}
	b, err := svc.ReadAll(ctx, a)
	if err != nil {
		return nil, err
	}
	return strings.Fields(string(b)), nil
}

func (m *Module) list(rc *format.RequestContext, p Path, w http.ResponseWriter, r *http.Request) {
	vs, err := allowed(r.Context(), rc, p)
	if err != nil {
		rc.Svc.WriteError(w, r, err)
		return
	}
	slices.Reverse(vs) // ascending, as upstream proxies answer
	body := strings.Join(vs, "\n")
	if body != "" {
		body += "\n"
	}
	format.ServeBytes(w, r, "text/plain; charset=utf-8", "", time.Time{}, []byte(body))
}

// latest answers the highest allowed release (prereleases only when there is
// no release); with no listed versions, the first allowed upstream @latest.
func (m *Module) latest(rc *format.RequestContext, p Path, w http.ResponseWriter, r *http.Request) {
	ctx, svc := r.Context(), rc.Svc
	vs, err := allowed(ctx, rc, p)
	if err != nil && !errors.Is(err, format.ErrNotFound) {
		svc.WriteError(w, r, err)
		return
	}
	pick := ""
	for _, v := range vs {
		if !version.IsPrerelease(v) {
			pick = v
			break
		}
	}
	if pick == "" && len(vs) > 0 {
		pick = vs[0]
	}
	if pick != "" {
		info := Path{Kind: KindInfo, Module: p.Module, Escaped: p.Escaped, Version: pick}
		rc2 := *rc
		rc2.Path = "/" + p.Escaped + "/@v/" + escape(pick) + ".info"
		m.file(&rc2, info, w, r)
		return
	}
	// Only pseudo-versions: ask each leaf's @latest, keep the first allowed.
	leaves, err := svc.Leaves(ctx, rc.Repo)
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	for _, l := range leaves {
		a, _, err := svc.Locate(ctx, l, rc.Path, "metadata", nil)
		if err != nil {
			continue
		}
		b, err := svc.ReadAll(ctx, a)
		var info struct{ Version string }
		if err != nil || json.Unmarshal(b, &info) != nil || info.Version == "" {
			continue
		}
		d, err := svc.Policy.Check(ctx, format.Target(l), *Path{Module: p.Module, Version: info.Version}.Coord())
		if err != nil || d.Action == policy.Block {
			continue
		}
		format.ServeBytes(w, r, "application/json", "", a.LastVerified, b)
		return
	}
	svc.WriteError(w, r, format.ErrNotFound)
}

// escape applies the proxy case encoding ("X" → "!x").
func escape(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 'A' && r <= 'Z' {
			b.WriteByte('!')
			r += 'a' - 'A'
		}
		b.WriteRune(r)
	}
	return b.String()
}
