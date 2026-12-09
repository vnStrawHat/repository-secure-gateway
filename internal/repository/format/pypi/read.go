package pypi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/format"
	"rsg/internal/repository/repo"
	"rsg/internal/repository/upstream"
	"rsg/internal/storage/asset"
	"rsg/internal/supplychain/policy"
)

// page serves a project page: each holding repository's page filtered by
// its policy, pages merged, file URLs pointing at the requested repo.
func (m *Module) page(rc *format.RequestContext, w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(rc.Path, "/simple/")
	name := strings.TrimSuffix(rest, "/")
	if name == "" || strings.Contains(name, "/") {
		httpjson.Error(w, http.StatusNotFound, "not found", nil)
		return
	}
	norm := Normalize(name)
	if name != norm || !strings.HasSuffix(rest, "/") {
		http.Redirect(w, r, "/repo/"+rc.Repo.Name+"/simple/"+norm+"/", http.StatusMovedPermanently)
		return
	}
	ctx, svc := r.Context(), rc.Svc
	leaves, err := svc.Leaves(ctx, rc.Repo)
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	var pages []*Page
	var newest time.Time
	var unavailable error
	for _, l := range leaves {
		pg, a, err := leafPage(ctx, svc, l, norm)
		switch {
		case errors.Is(err, format.ErrNotFound):
			continue
		case errors.Is(err, format.ErrUnavailable):
			unavailable = errors.Join(unavailable, err)
			continue
		case err != nil:
			svc.WriteError(w, r, err)
			return
		}
		ds, err := svc.Policy.Filter(ctx, format.Target(l), "", norm, pg.Versions())
		if err != nil {
			svc.WriteError(w, r, err)
			return
		}
		pg.Filter(func(v string) bool { d, ok := ds[v]; return !ok || d.Action != policy.Block })
		pages = append(pages, pg)
		if a.LastVerified.After(newest) {
			newest = a.LastVerified
		}
	}
	if len(pages) == 0 {
		if unavailable != nil {
			err = unavailable
		} else {
			err = format.ErrNotFound
		}
		svc.WriteError(w, r, err)
		return
	}
	pg := Merge(pages)
	urls := gatewayURLs(rc, r, norm)
	var body []byte
	ct := "text/html; charset=utf-8"
	switch accept := r.Header.Get("Accept"); {
	case strings.Contains(accept, jsonType):
		body, ct = pg.JSON(urls), jsonType
	case strings.Contains(accept, "application/vnd.pypi.simple.v1+html"):
		body, ct = pg.HTML(urls), "application/vnd.pypi.simple.v1+html"
	default:
		body = pg.HTML(urls)
	}
	w.Header().Set("Vary", "Accept")
	sum := sha256.Sum256(body)
	format.ServeBytes(w, r, ct, hex.EncodeToString(sum[:]), newest, body)
}

// leafPage is the unfiltered project page held by one hosted or proxy repo.
func leafPage(ctx context.Context, svc *format.Services, l *repo.Repository, norm string) (*Page, *asset.Asset, error) {
	a, _, err := svc.Locate(ctx, l, "/simple/"+norm+"/", "metadata", nil)
	if err != nil {
		return nil, nil, err
	}
	b, err := svc.ReadAll(ctx, a)
	if err != nil {
		return nil, nil, err
	}
	pg, err := Parse(a.ContentType, b, norm)
	if err != nil {
		return nil, nil, format.ErrNotFound // a broken copy must not hide the others
	}
	return pg, a, nil
}

// file serves /packages/<project>/<filename> from the first leaf holding it.
func (m *Module) file(rc *format.RequestContext, w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(rc.Path, "/packages/"), "/")
	if len(parts) != 2 {
		httpjson.Error(w, http.StatusNotFound, "not found", nil)
		return
	}
	project, filename := parts[0], parts[1]
	dist, err := ParseFilename(filename)
	if err != nil || dist.Project != project {
		httpjson.Error(w, http.StatusNotFound, "not a distribution file of "+project, nil)
		return
	}
	ctx, svc := r.Context(), rc.Svc
	coord := asset.Coord{Name: project, Version: dist.Version}
	leaves, err := svc.Leaves(ctx, rc.Repo)
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	var found *asset.Asset
	var holder *repo.Repository
	var unavailable error
	for _, l := range leaves {
		a, err := m.leafFile(ctx, svc, l, project, filename, &coord)
		if errors.Is(err, format.ErrUnavailable) {
			unavailable = errors.Join(unavailable, err)
			continue
		}
		if err != nil && !errors.Is(err, format.ErrNotFound) {
			svc.WriteError(w, r, err)
			return
		}
		if a != nil {
			found, holder = a, l
			break
		}
	}
	if found == nil {
		if unavailable != nil {
			err = unavailable
		} else {
			err = format.ErrNotFound
		}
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
	svc.ServeAsset(w, r, rc, holder, found)
}

// leafFile finds a file in one leaf. A proxy fetches it from the URL its
// project page lists and checks the sha256 the page declares.
func (m *Module) leafFile(ctx context.Context, svc *format.Services, l *repo.Repository, project, filename string, coord *asset.Coord) (*asset.Asset, error) {
	path := "/packages/" + project + "/" + filename
	if l.Type == "hosted" {
		a, err := svc.Assets.Get(ctx, l.ID, path)
		if errors.Is(err, asset.ErrNotFound) {
			return nil, format.ErrNotFound
		}
		return a, err
	}
	pg, _, err := leafPage(ctx, svc, l, project)
	if err != nil {
		return nil, err
	}
	var f *File
	for i := range pg.Files {
		if pg.Files[i].Filename == filename {
			f = &pg.Files[i]
		}
	}
	if f == nil {
		return nil, format.ErrNotFound
	}
	pageURL, _ := url.Parse(strings.TrimRight(l.Proxy.URL, "/") + "/simple/" + project + "/")
	ref, err := url.Parse(f.URL)
	if err != nil {
		return nil, format.ErrNotFound
	}
	res, err := svc.Fetcher.Fetch(ctx, upstream.Request{Repo: l, Path: path, Kind: "artifact", Coord: coord, URL: pageURL.ResolveReference(ref).String(),
		Check: upstream.Check{Want: upstream.Digests{SHA256: strings.ToLower(f.Hashes["sha256"])}}})
	switch {
	case errors.Is(err, upstream.ErrNotFound), errors.Is(err, upstream.ErrBlocked):
		return nil, format.ErrNotFound
	case err != nil:
		return nil, err
	}
	if want := f.Hashes["sha256"]; want != "" && !strings.EqualFold(want, res.Asset.SHA256) {
		svc.Log.WarnContext(ctx, "upstream file does not match its index hash; discarded", "repo", l.Name, "path", path)
		if err := svc.Assets.Delete(ctx, l.ID, path); err != nil {
			svc.Log.ErrorContext(ctx, "discarding mismatched file failed", "err", err)
		}
		return nil, &upstream.Unavailable{Repo: l.Name, Reason: "content does not match its index hash"}
	}
	return res.Asset, nil
}
