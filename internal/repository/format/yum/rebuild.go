package yum

import (
	"context"
	"errors"
	"io"
	"strconv"
	"strings"

	"rsg/internal/repository/format"
	"rsg/internal/repository/repo"
	"rsg/internal/storage/asset"
	"rsg/internal/storage/blob"
)

// Rebuild makes a repository's index match the packages it stores, with no
// upstream contact (spec 050). Hosted: entries of stored packages the index
// lacks are added (file time: the package's stored time, so a second run
// writes the same bytes; the index created when missing, recreated when it
// has no blob or does not parse), entries whose package is gone dropped,
// the others kept as they are; with a content check (spec 052), a package
// whose content is missing counts as not stored. Proxy: the metadata and
// package checks derived in memory from the stored upstream copies are dropped.
func Rebuild(ctx context.Context, svc *format.Services, rp *repo.Repository, opt format.RebuildOptions, logf func(string, ...any)) error {
	switch rp.Type {
	case "proxy":
		logf("dropped %d derived indexes and package checks", forget(rp.ID))
		return nil
	case "hosted":
	default:
		return errors.New(rp.Name + " is a " + rp.Type + " repository; only hosted and proxy repositories have an index to rebuild")
	}
	defer indexLocks.Lock(strconv.FormatInt(rp.ID, 10))()
	es, idx, err := loadIndex(ctx, svc, rp)
	recreate := errors.Is(err, blob.ErrNotFound) || errors.Is(err, errBadIndex)
	if recreate {
		logf("%s is unreadable (%v): recreating it from the stored packages", indexPath, err)
		err = nil
	}
	if err != nil {
		return err
	}
	dropped := 0
	if idx != nil {
		if dropped, err = dropMissing(ctx, svc, rp); err != nil {
			return err
		}
		if es, idx, err = loadIndex(ctx, svc, rp); err != nil {
			return err
		}
	}
	// listed: the index's entries; false for those dropped as their content is missing.
	listed := make(map[string]bool, len(es))
	kept, lost := es[:0], 0
	for _, e := range es {
		loc := e.Location
		listed[loc] = !opt.IsMissing(ctx, "/"+loc)
		if !listed[loc] {
			logf("dropped /%s: content missing", loc)
			lost++
			continue
		}
		kept = append(kept, e)
	}
	es, dropped = kept, dropped+lost
	checked, added := 0, 0
	for after := ""; ; {
		page, err := svc.Assets.List(ctx, rp.ID, "/Packages/", after, 500)
		if err != nil {
			return err
		}
		for _, a := range page {
			if !strings.HasSuffix(a.Path, ".rpm") {
				continue
			}
			checked++
			if _, ok := listed[a.Path[1:]]; ok {
				continue
			}
			if opt.IsMissing(ctx, a.Path) {
				logf("skipped %s: content missing; not listed", a.Path)
				continue
			}
			e, err := stored(ctx, svc, a)
			if errors.Is(err, errUnreadable) {
				logf("skipped %s: %v", a.Path, err)
				continue
			}
			if errors.Is(err, blob.ErrNotFound) {
				logf("skipped %s: its stored content is missing; not listed", a.Path)
				continue
			}
			if err != nil {
				return err
			}
			es = append(es, e)
			added++
		}
		if len(page) < 500 {
			break
		}
		after = page[len(page)-1].Path
	}
	if added > 0 || lost > 0 || recreate {
		if err := saveIndex(ctx, svc, rp, es); err != nil {
			return err
		}
	}
	logf("%d packages checked, %d entries added, %d entries dropped, index created: %t", checked, added, dropped, idx == nil && (added > 0 || recreate))
	return nil
}

var errUnreadable = errors.New("not an RPM package")

// stored is the index entry of a stored package, as upload makes it.
func stored(ctx context.Context, svc *format.Services, a *asset.Asset) (entry, error) {
	rc, err := svc.Assets.Open(ctx, a)
	if err != nil {
		return entry{}, err
	}
	head, err := io.ReadAll(io.LimitReader(rc, maxHead))
	rc.Close()
	if err != nil {
		return entry{}, err
	}
	pr, err := ReadRPM(head)
	var p *Package
	if err == nil {
		p, err = Metadata(pr)
	}
	if err != nil {
		return entry{}, errors.Join(errUnreadable, err)
	}
	loc := a.Path[1:]
	e := entry{Location: loc, SHA256: a.SHA256, Name: p.Name, Arch: p.Arch, EVR: p.EVR()}
	e.Primary, e.Filelists, e.Other = p.Entries(a.SHA256, loc, a.CreatedAt.Unix(), a.Size)
	return e, nil
}

// forget drops what caches and verifiedPackages derived for repository id,
// whichever upstream keys it was verified with, and returns how many entries went.
func forget(id int64) int {
	s := strconv.FormatInt(id, 10) + ":"
	n := 0
	caches.mu.Lock()
	for k := range caches.repomd {
		if strings.HasPrefix(k, s) {
			delete(caches.repomd, k)
			n++
		}
	}
	for k := range caches.primary {
		if strings.HasPrefix(k, s) {
			delete(caches.primary, k)
			n++
		}
	}
	if _, ok := caches.signed[id]; ok {
		delete(caches.signed, id)
		n++
	}
	caches.mu.Unlock()
	verifiedPackages.Range(func(k, _ any) bool {
		if strings.HasPrefix(k.(string), s) {
			verifiedPackages.Delete(k)
			n++
		}
		return true
	})
	return n
}
