package npm

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha1"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"rsg/internal/repository/format"
	"rsg/internal/repository/repo"
	"rsg/internal/storage/asset"
	"rsg/internal/storage/blob"
)

// Rebuild makes a hosted repository's packuments match its stored tarballs
// (spec 050): versions with a tarball but no entry are added (manifest from
// package/package.json, time from the tarball's stored time), versions
// without a tarball are dropped, a missing packument is created and one
// without tarballs deleted. dist-tags, deprecations and every other field
// already in a packument are kept. A packument whose blob is missing or that
// does not parse is recreated like a missing one (spec 051); other storage
// errors fail the job. The log names each recreated packument and each
// re-added version. With a content check (spec 052) a tarball whose content
// is missing counts as not stored. Proxies derive nothing from their copies.
func Rebuild(ctx context.Context, svc *format.Services, rp *repo.Repository, opt format.RebuildOptions, logf func(string, ...any)) error {
	switch rp.Type {
	case "proxy":
		logf("nothing is derived from the stored copies")
		return nil
	case "hosted":
	default:
		return fmt.Errorf("npm: a %s repository has no index to rebuild", rp.Type)
	}
	// ponytail: the seen set holds every package name of the repository;
	// page over distinct names in SQL if repositories outgrow memory.
	seen := map[string]bool{}
	var added, dropped, created int
	for after := ""; ; {
		page, err := svc.Assets.List(ctx, rp.ID, "/", after, 1000)
		if err != nil {
			return err
		}
		for _, a := range page {
			p, err := ParsePath(a.Path)
			if err != nil || seen[p.Package] {
				continue
			}
			seen[p.Package] = true
			add, drop, made, err := rebuildPackage(ctx, svc, rp, p.Package, opt, logf)
			if err != nil {
				return fmt.Errorf("%s: %w", p.Package, err)
			}
			added, dropped = added+add, dropped+drop
			if made {
				created++
			}
		}
		if len(page) < 1000 {
			break
		}
		after = page[len(page)-1].Path
	}
	logf("%d packages checked, %d entries added, %d entries dropped, %d indexes created", len(seen), added, dropped, created)
	return nil
}

// rebuildPackage reconciles one packument under the publish lock.
func rebuildPackage(ctx context.Context, svc *format.Services, rp *repo.Repository, pkg string, opt format.RebuildOptions, logf func(string, ...any)) (added, dropped int, created bool, err error) {
	defer locks.Lock(strconv.FormatInt(rp.ID, 10) + "/" + pkg)()
	pp, err := ParsePath("/" + pkg)
	if err != nil {
		return 0, 0, false, err
	}
	path := pp.StoragePath()
	tarballs := map[string]*asset.Asset{}
	for after := ""; ; {
		page, err := svc.Assets.List(ctx, rp.ID, "/"+pkg+"/-/", after, 1000)
		if err != nil {
			return 0, 0, false, err
		}
		for _, a := range page {
			if tp, err := ParsePath(a.Path); err == nil && tp.Kind == KindTarball && tp.Package == pkg {
				tarballs[tp.Version] = a
			}
		}
		if len(page) < 1000 {
			break
		}
		after = page[len(page)-1].Path
	}
	for v, a := range tarballs {
		if opt.IsMissing(ctx, a.Path) {
			logf("%s@%s: content missing; not listed", pkg, v)
			delete(tarballs, v)
		}
	}

	var doc *Packument
	stored := false // a packument asset exists, readable or not
	cur, err := svc.Assets.Get(ctx, rp.ID, path)
	switch {
	case errors.Is(err, asset.ErrNotFound):
	case err != nil:
		return 0, 0, false, err
	default:
		stored = true
		b, err := svc.ReadAll(ctx, cur)
		if err == nil {
			doc, err = ParsePackument(b)
		} else if !errors.Is(err, blob.ErrNotFound) {
			return 0, 0, false, err // transient: never overwrite
		}
		if err != nil {
			logf("%s: unreadable packument (%v); treated as missing", pkg, err)
		}
	}
	if len(tarballs) == 0 {
		if !stored {
			return 0, 0, false, nil
		}
		if doc != nil {
			dropped = len(doc.Versions)
		}
		return 0, dropped, false, svc.DeleteIfStored(ctx, rp.ID, path)
	}
	created = doc == nil
	if created {
		doc = NewPackument(pkg)
		logf("%s: recreated: dist-tags other than latest and deprecations could not be recovered", pkg)
	}
	tags := maps.Clone(doc.DistTags)
	// Add first: dropping repairs dist-tags, which must see the added versions.
	for _, v := range slices.Sorted(maps.Keys(tarballs)) {
		if _, ok := doc.Versions[v]; ok {
			continue
		}
		a := tarballs[v]
		m, readable, err := manifestOf(ctx, svc, a, pkg, v)
		if errors.Is(err, blob.ErrNotFound) {
			logf("%s@%s: its stored content is missing; not listed", pkg, v)
			continue
		}
		if err != nil {
			return 0, 0, false, err
		}
		if !readable {
			logf("%s@%s: no package.json in the tarball; listed with name and version only", pkg, v)
		}
		ts := a.CreatedAt.UTC().Format(timeLayout)
		modified := doc.Time["modified"]
		doc.AddVersion(v, m, a.CreatedAt)
		doc.Time["created"] = min(doc.Time["created"], ts)
		doc.Time["modified"] = max(modified, ts)
		logf("%s@%s: re-added from its tarball", pkg, v)
		added++
	}
	n := len(doc.Versions)
	if _, ok := doc.DistTags["latest"]; !ok {
		doc.DistTags["latest"] = "" // absent version: Filter points it at the highest release
	}
	doc.Filter(func(v string) bool { return tarballs[v] != nil })
	dropped = n - len(doc.Versions)
	if created && len(doc.Versions) == 0 { // every tarball's content is gone: nothing to list
		return 0, 0, false, nil
	}
	if !created && added == 0 && dropped == 0 && maps.Equal(tags, doc.DistTags) {
		return 0, 0, false, nil
	}
	_, err = svc.Store(ctx, rp, path, "metadata", "application/json", nil, bytes.NewReader(doc.Bytes()))
	return added, dropped, created, err
}

// manifestOf builds the version manifest of a stored tarball: its
// package.json (readable false when there is none) with name, version and
// dist (tarball file, sha1 shasum, sha512 integrity) set.
func manifestOf(ctx context.Context, svc *format.Services, a *asset.Asset, pkg, v string) (m map[string]any, readable bool, err error) {
	f, err := svc.Assets.Open(ctx, a)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	h1, h512 := sha1.New(), sha512.New()
	r := io.TeeReader(f, io.MultiWriter(h1, h512))
	m = packageJSON(r)
	if _, err := io.Copy(io.Discard, r); err != nil { // the rest of the hashes
		return nil, false, err
	}
	readable = m != nil
	if m == nil {
		m = map[string]any{}
	}
	m["name"], m["version"] = pkg, v
	m["dist"] = map[string]any{
		"tarball":   a.Path[strings.LastIndex(a.Path, "/")+1:], // made absolute per request when served
		"shasum":    hex.EncodeToString(h1.Sum(nil)),
		"integrity": "sha512-" + base64.StdEncoding.EncodeToString(h512.Sum(nil)),
	}
	return m, readable, nil
}

// packageJSON reads <top directory>/package.json from a gzipped tarball;
// nil when there is none or it does not parse.
func packageJSON(r io.Reader) map[string]any {
	zr, err := gzip.NewReader(r)
	if err != nil {
		return nil
	}
	tr := tar.NewReader(zr)
	for {
		h, err := tr.Next()
		if err != nil {
			return nil
		}
		dir, file, _ := strings.Cut(strings.TrimPrefix(h.Name, "./"), "/")
		if dir == "" || file != "package.json" {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(tr, 16<<20))
		var m map[string]any
		if err != nil || decode(b, &m) != nil {
			return nil
		}
		return m
	}
}
