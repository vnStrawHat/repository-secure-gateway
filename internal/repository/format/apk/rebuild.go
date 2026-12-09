package apk

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"rsg/internal/repository/format"
	"rsg/internal/repository/repo"
	"rsg/internal/storage/asset"
	"rsg/internal/storage/blob"
)

// Rebuild makes a repository's indexes match the packages it stores (spec
// 050). Hosted: per architecture with a stored package or index, records of
// stored packages the index lacks are added, records without a package (or,
// with opt.Missing, whose package lost its content) dropped, other records
// kept as they are; an index is written only when it changed, and recreated
// when it has no blob (junk records go). Proxy: the verified upstream
// records and signed archives are dropped and derived again from the stored
// copies on the next request.
func Rebuild(ctx context.Context, svc *format.Services, rp *repo.Repository, opt format.RebuildOptions, logf func(string, ...any)) error {
	switch rp.Type {
	case "proxy":
		logf("dropped %d derived index(es) of %s and the package checks of every repository", forget(rp.ID), rp.Name)
		return nil
	case "hosted":
	default:
		return fmt.Errorf("%s is a %s repository: it has no index to rebuild", rp.Name, rp.Type)
	}
	defer indexLocks.Lock(strconv.FormatInt(rp.ID, 10))()
	arches := map[string]bool{}
	err := pages(ctx, svc, rp, "/", func(a *asset.Asset) error {
		parts := strings.Split(a.Path[1:], "/")
		if len(parts) == 2 && archRE.MatchString(parts[0]) && (parts[1] == "APKINDEX" || strings.HasSuffix(parts[1], ".apk")) {
			arches[parts[0]] = true
		}
		return nil
	})
	if err != nil {
		return err
	}
	checked, added, dropped, created := 0, 0, 0, 0
	for _, arch := range slices.Sorted(maps.Keys(arches)) {
		rs, ia, err := loadText(ctx, svc, rp, arch)
		if errors.Is(err, blob.ErrNotFound) {
			logf("%s: %s is unreadable (%v): recreating it from the stored packages", rp.Name, textPath(arch), err)
			rs, ia, err = nil, nil, nil
		}
		if err != nil {
			return err
		}
		before := len(rs)
		if ia != nil {
			if err := dropMissing(ctx, svc, rp, arch); err != nil {
				return err
			}
			if rs, _, err = loadText(ctx, svc, rp, arch); err != nil {
				return err
			}
		}
		// A package whose content opt reports missing counts as not stored (spec 052).
		prefix := "/" + arch + "/"
		gone := map[string]bool{}
		var keep []Record
		for _, rec := range rs {
			if p := prefix + rec.File(); opt.IsMissing(ctx, p) {
				gone[rec.File()] = true
				logf("dropped %s: content missing", p)
			} else {
				keep = append(keep, rec)
			}
		}
		rs = keep
		dropped += before - len(rs)
		have := map[string]bool{}
		for _, rec := range rs {
			have[rec.File()] = true
		}
		n := 0
		err = pages(ctx, svc, rp, prefix, func(a *asset.Asset) error {
			file := strings.TrimPrefix(a.Path, prefix)
			if a.Kind != "artifact" || strings.Contains(file, "/") || !strings.HasSuffix(file, ".apk") {
				return nil
			}
			checked++
			if have[file] || gone[file] {
				return nil
			}
			if opt.IsMissing(ctx, a.Path) {
				logf("skipped %s: content missing; not listed", a.Path)
				return nil
			}
			b, err := svc.ReadAll(ctx, a)
			if errors.Is(err, blob.ErrNotFound) {
				logf("skipped %s: its stored content is missing; not listed", a.Path)
				return nil
			}
			if err != nil {
				return err
			}
			p, err := ReadPackage(b)
			if err != nil || p.Arch != arch || p.Record.File() != file {
				logf("skipped %s: not a readable package named by its path", a.Path)
				return nil
			}
			rs = append(rs, p.Record)
			n++
			return nil
		})
		if err != nil {
			return err
		}
		if n > 0 || ia == nil || len(gone) > 0 {
			if err := saveText(ctx, svc, rp, arch, rs); err != nil {
				return err
			}
		}
		if ia == nil {
			created++
		}
		added += n
	}
	logf("%s: %d packages checked, %d records added, %d dropped, %d indexes created", rp.Name, checked, added, dropped, created)
	return nil
}

// pages calls fn with every asset under prefix, 500 at a time.
func pages(ctx context.Context, svc *format.Services, rp *repo.Repository, prefix string, fn func(*asset.Asset) error) error {
	for after := ""; ; {
		page, err := svc.Assets.List(ctx, rp.ID, prefix, after, 500)
		if err != nil {
			return err
		}
		for _, a := range page {
			if err := fn(a); err != nil {
				return err
			}
		}
		if len(page) < 500 {
			return nil
		}
		after = page[len(page)-1].Path
	}
}

// forget drops what was derived for a repository: its verified records and
// signed archives per architecture. It returns how many it dropped.
// ponytail: verifiedPackages is keyed by package digest, not repository, so
// every repository's checks are dropped; key it by repository if re-checking
// after a rebuild shows up in download latency.
func forget(repoID int64) int {
	verifiedPackages.Clear()
	prefix := strconv.FormatInt(repoID, 10) + "/"
	caches.mu.Lock()
	defer caches.mu.Unlock()
	n := 0
	for k := range caches.records {
		if strings.HasPrefix(k, prefix) {
			delete(caches.records, k)
			n++
		}
	}
	for k := range caches.archives {
		if strings.HasPrefix(k, prefix) {
			delete(caches.archives, k)
			n++
		}
	}
	return n
}
