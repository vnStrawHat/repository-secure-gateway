package docker

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"rsg/internal/repository/format"
	"rsg/internal/repository/repo"
	"rsg/internal/storage/asset"
	"rsg/internal/supplychain/policy"
)

func (m *Module) getManifest(q *request, w http.ResponseWriter, r *http.Request) {
	ctx, p := r.Context(), q.p
	path := "/" + p.Image + "/manifests/" + p.Ref
	kind, digest := "artifact", p.Ref
	var coord *asset.Coord
	if !IsDigest(p.Ref) {
		kind, digest, coord = "metadata", "", &asset.Coord{Name: p.Image, Version: p.Ref}
	}
	a, holder, err := m.locate(ctx, q.Repo, p.Image, path, kind, digest, coord)
	if err != nil {
		m.notFound(w, r, err, "MANIFEST_UNKNOWN", "manifest unknown")
		return
	}
	if !q.claims.Scan {
		var d policy.Decision
		if coord != nil {
			d, err = m.svc.Enforce(r, &q.RequestContext, holder, *coord)
		} else {
			d, err = m.digestDecision(r, q, holder, p.Image, p.Ref)
		}
		if err != nil {
			m.internal(w, r, err)
			return
		}
		if d.Action == policy.Block {
			WriteError(w, http.StatusForbidden, "DENIED", "blocked by policy: "+strings.Join(d.Reasons, "; "), nil)
			return
		}
	}
	d, err := m.checkImage(r, q, holder, p.Image, a)
	if err != nil {
		m.internal(w, r, err)
		return
	}
	if d.Action == policy.Block {
		WriteError(w, http.StatusForbidden, "DENIED", "blocked by policy: "+strings.Join(d.Reasons, "; "), nil)
		return
	}
	w.Header().Set("Docker-Content-Digest", "sha256:"+a.SHA256)
	m.svc.ServeAsset(w, r, &q.RequestContext, holder, a)
}

// digestDecision decides a manifest pulled by digest (spec 034). It passes
// when the digest itself passes (no whitelist, an image listed for all tags),
// or when a tag of the image in holder that passes points at the digest,
// directly or through an index. Otherwise the digest check is enforced
// (audited, 403).
func (m *Module) digestDecision(r *http.Request, q *request, holder *repo.Repository, image, digest string) (policy.Decision, error) {
	ctx, t := r.Context(), format.Target(holder)
	d, err := m.svc.Policy.Check(ctx, t, asset.Coord{Name: image, Version: digest})
	if err != nil || d.Action != policy.Block {
		return d, err
	}
	hex, prefix := strings.TrimPrefix(digest, "sha256:"), "/"+image+"/manifests/"
	for after := ""; ; {
		page, err := m.svc.Assets.List(ctx, holder.ID, prefix, after, 1000)
		if err != nil {
			return d, err
		}
		for _, a := range page {
			tag := strings.TrimPrefix(a.Path, prefix)
			if !IsTag(tag) || (a.SHA256 != hex && isImage(a.ContentType)) {
				continue
			}
			td, err := m.svc.Policy.Check(ctx, t, asset.Coord{Name: image, Version: tag})
			if err != nil {
				return d, err
			}
			if td.Action == policy.Block {
				continue
			}
			if a.SHA256 == hex {
				return td, nil
			}
			b, err := m.svc.ReadAll(ctx, a)
			if err != nil {
				return d, err
			}
			if mf, err := ParseManifest(a.ContentType, b); err == nil && slices.Contains(mf.Manifests, digest) {
				return td, nil
			}
		}
		if len(page) < 1000 {
			break
		}
		after = page[len(page)-1].Path
	}
	return m.svc.Enforce(r, &q.RequestContext, holder, asset.Coord{Name: image, Version: digest})
}

func (m *Module) getBlob(q *request, w http.ResponseWriter, r *http.Request) {
	p := q.p
	a, holder, err := m.locate(r.Context(), q.Repo, p.Image, "/"+p.Image+"/blobs/"+p.Ref, "artifact", p.Ref, nil)
	if err != nil {
		m.notFound(w, r, err, "BLOB_UNKNOWN", "blob unknown")
		return
	}
	w.Header().Set("Docker-Content-Digest", p.Ref)
	m.svc.ServeAsset(w, r, &q.RequestContext, holder, a)
}

// notFound maps a lookup error to the registry response.
func (m *Module) notFound(w http.ResponseWriter, r *http.Request, err error, code, msg string) {
	switch {
	case errors.Is(err, format.ErrNotFound):
		WriteError(w, http.StatusNotFound, code, msg, nil)
	case errors.Is(err, format.ErrUnavailable):
		m.svc.Log.WarnContext(r.Context(), "upstream unavailable", "path", r.URL.Path, "err", err)
		WriteError(w, http.StatusBadGateway, "UNAVAILABLE", format.UnavailableText(err), nil)
	default:
		m.internal(w, r, err)
	}
}

// tags lists the tags of an image: hosted from stored tag assets, proxies
// from their upstream, groups merged; `n` and `last` paginate.
func (m *Module) tags(q *request, w http.ResponseWriter, r *http.Request) {
	ctx, p := r.Context(), q.p
	leaves, err := m.svc.Leaves(ctx, q.Repo)
	if err != nil {
		m.internal(w, r, err)
		return
	}
	set := map[string]bool{}
	found := false
	for _, l := range leaves {
		var tags []string
		if l.Type == "hosted" {
			// ponytail: one page of 10000 tag assets per image; paginate the scan if images grow past that.
			as, err := m.svc.Assets.List(ctx, l.ID, "/"+p.Image+"/manifests/", "", 10000)
			if err != nil {
				m.internal(w, r, err)
				return
			}
			for _, a := range as {
				if t := a.Path[strings.LastIndex(a.Path, "/")+1:]; IsTag(t) {
					tags = append(tags, t)
				}
			}
		} else {
			a, err := m.leaf(ctx, l, p.Image, "/"+p.Image+"/tags/list", "metadata", "", nil)
			if errors.Is(err, format.ErrNotFound) || errors.Is(err, format.ErrUnavailable) {
				continue
			}
			if err != nil {
				m.internal(w, r, err)
				return
			}
			b, err := m.svc.ReadAll(ctx, a)
			var doc struct{ Tags []string }
			if err != nil || json.Unmarshal(b, &doc) != nil {
				continue
			}
			tags = doc.Tags
		}
		if len(tags) > 0 {
			found = true
		}
		for _, t := range tags {
			set[t] = true
		}
	}
	if !found {
		WriteError(w, http.StatusNotFound, "NAME_UNKNOWN", "no tags for "+p.Image, nil)
		return
	}
	all := make([]string, 0, len(set))
	for t := range set {
		all = append(all, t)
	}
	slices.Sort(all)
	if last := r.URL.Query().Get("last"); last != "" {
		i, _ := slices.BinarySearch(all, last)
		for i < len(all) && all[i] <= last {
			i++
		}
		all = all[i:]
	}
	if n, err := strconv.Atoi(r.URL.Query().Get("n")); err == nil && n > 0 && n < len(all) {
		all = all[:n]
		w.Header().Set("Link", `</v2/`+p.Repo+"/"+p.Image+"/tags/list?n="+strconv.Itoa(n)+"&last="+all[len(all)-1]+`>; rel="next"`)
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"name": p.Repo + "/" + p.Image, "tags": all})
}
