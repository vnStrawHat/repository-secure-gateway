package npm

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/format"
	"rsg/internal/repository/repo"
	"rsg/internal/repository/upstream"
	"rsg/internal/supplychain/policy"
)

// packument serves a package document (see document). Hosted copies carry
// a _rev, which the client copies into write URLs (spec 035).
func (m *Module) packument(rc *format.RequestContext, p Path, w http.ResponseWriter, r *http.Request) {
	doc, newest, err := m.document(rc, p, r)
	if err != nil {
		rc.Svc.WriteError(w, r, err)
		return
	}
	doc.RewriteTarballs(tarballURL(rc, r, p.Package))
	body := doc.Bytes()
	sum := sha256.Sum256(body)
	if rc.Repo.Type == "hosted" {
		doc.Raw["_rev"], _ = json.Marshal("1-" + hex.EncodeToString(sum[:16]))
		body = doc.Bytes()
	}
	format.ServeBytes(w, r, "application/json", hex.EncodeToString(sum[:]), newest, body)
}

// document builds the package document a client sees: each holding
// repository's copy is filtered by that repository's policy and copies are
// merged (groups). Tarball URLs are left as stored.
func (m *Module) document(rc *format.RequestContext, p Path, r *http.Request) (*Packument, time.Time, error) {
	ctx, svc := r.Context(), rc.Svc
	var newest time.Time
	leaves, err := svc.Leaves(ctx, rc.Repo)
	if err != nil {
		return nil, newest, err
	}
	var docs []*Packument
	var unavailable error
	for _, l := range leaves {
		a, _, err := svc.Locate(ctx, l, p.StoragePath(), "metadata", nil)
		if errors.Is(err, format.ErrNotFound) {
			continue
		}
		if errors.Is(err, format.ErrUnavailable) {
			unavailable = errors.Join(unavailable, err)
			continue
		}
		if err != nil {
			return nil, newest, err
		}
		b, err := svc.ReadAll(ctx, a)
		if err != nil {
			return nil, newest, err
		}
		doc, err := ParsePackument(b)
		if err != nil {
			continue // a broken copy must not hide the others
		}
		visible, err := visibleVersions(ctx, svc, l, p, doc)
		if err != nil {
			return nil, newest, err
		}
		doc.Filter(func(v string) bool { return visible[v] })
		docs = append(docs, doc)
		if a.LastVerified.After(newest) {
			newest = a.LastVerified
		}
	}
	if len(docs) == 0 {
		if unavailable != nil {
			return nil, newest, unavailable
		}
		return nil, newest, format.ErrNotFound
	}
	if len(docs) == 1 {
		return docs[0], newest, nil
	}
	return Merge(docs), newest, nil
}

// visibleVersions are the versions of doc the policy of l does not block.
func visibleVersions(ctx context.Context, svc *format.Services, l *repo.Repository, p Path, doc *Packument) (map[string]bool, error) {
	versions := make([]string, 0, len(doc.Versions))
	for v := range doc.Versions {
		versions = append(versions, v)
	}
	ds, err := svc.Policy.Filter(ctx, format.Target(l), p.Scope, p.Name, versions)
	out := make(map[string]bool, len(versions))
	for _, v := range versions {
		d, ok := ds[v]
		out[v] = !ok || d.Action != policy.Block
	}
	return out, err
}

func (m *Module) tarball(rc *format.RequestContext, p Path, w http.ResponseWriter, r *http.Request) {
	ctx, svc := r.Context(), rc.Svc
	coord := p.Coord()
	a, holder, err := svc.LocateVerified(ctx, rc.Repo, p.StoragePath(), "artifact", &coord, upstream.Check{Expect: m.distOf(svc, p)})
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	d, err := svc.Enforce(r, rc, holder, coord)
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	if d.Action == policy.Block {
		httpjson.Error(w, http.StatusForbidden, "blocked by policy: "+strings.Join(d.Reasons, "; "), nil)
		return
	}
	svc.ServeAsset(w, r, rc, holder, a)
}
