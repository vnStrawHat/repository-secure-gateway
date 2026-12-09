package apt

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
// lacks are added (the index created when missing, recreated when it has no
// blob), entries whose package is gone (or junk) dropped, the others
// kept as they are; with a content check (spec 052), a package whose content
// is missing counts as not stored. Proxy: the indexes derived in memory from
// the stored upstream copies are dropped.
func Rebuild(ctx context.Context, svc *format.Services, rp *repo.Repository, opt format.RebuildOptions, logf func(string, ...any)) error {
	switch rp.Type {
	case "proxy":
		logf("dropped %d derived indexes", forget(rp.ID))
		return nil
	case "hosted":
	default:
		return errors.New(rp.Name + " is a " + rp.Type + " repository; only hosted and proxy repositories have an index to rebuild")
	}
	defer indexLocks.Lock(strconv.FormatInt(rp.ID, 10))()
	ps, idx, err := loadIndex(ctx, svc, rp)
	recreate := errors.Is(err, blob.ErrNotFound)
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
		if ps, idx, err = loadIndex(ctx, svc, rp); err != nil {
			return err
		}
	}
	// listed: the index's entries; false for those dropped as their content is missing.
	listed := make(map[string]bool, len(ps))
	kept, lost := ps[:0], 0
	for _, p := range ps {
		loc := p.Get("Filename")
		listed[loc] = !opt.IsMissing(ctx, "/"+loc)
		if !listed[loc] {
			logf("dropped /%s: content missing", loc)
			lost++
			continue
		}
		kept = append(kept, p)
	}
	ps, dropped = kept, dropped+lost
	checked, added := 0, 0
	err = eachAsset(ctx, svc, rp, "/pool/", func(a *asset.Asset) error {
		if !strings.HasSuffix(a.Path, ".deb") {
			return nil
		}
		checked++
		if _, ok := listed[a.Path[1:]]; ok {
			return nil
		}
		if opt.IsMissing(ctx, a.Path) {
			logf("skipped %s: content missing; not listed", a.Path)
			return nil
		}
		head, err := readHead(ctx, svc, a)
		if errors.Is(err, blob.ErrNotFound) {
			logf("skipped %s: its stored content is missing; not listed", a.Path)
			return nil
		}
		if err != nil {
			return err
		}
		p, err := ReadDeb(head)
		if err != nil {
			logf("skipped %s: %v", a.Path, err)
			return nil
		}
		ps = append(ps, append(Paragraph{}, p.Control...).
			Set("Filename", a.Path[1:]).Set("Size", strconv.FormatInt(a.Size, 10)).Set("SHA256", a.SHA256))
		added++
		return nil
	})
	if err != nil {
		return err
	}
	if added > 0 || lost > 0 || recreate {
		if err := saveIndex(ctx, svc, rp, ps); err != nil {
			return err
		}
	}
	logf("%d packages checked, %d entries added, %d entries dropped, index created: %t", checked, added, dropped, idx == nil && (added > 0 || recreate))
	return nil
}

// readHead returns the first bytes of a stored package, where its control member is.
func readHead(ctx context.Context, svc *format.Services, a *asset.Asset) ([]byte, error) {
	rc, err := svc.Assets.Open(ctx, a)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, maxHead))
}

// forget drops what caches derived for repository id, whichever upstream
// keys it was verified with, and returns how many entries went.
func forget(id int64) int {
	s := strconv.FormatInt(id, 10)
	n := 0
	caches.mu.Lock()
	defer caches.mu.Unlock()
	for k := range caches.releases {
		if strings.HasPrefix(k, s+":") {
			delete(caches.releases, k)
			n++
		}
	}
	for k, m := range caches.indexes {
		if strings.HasPrefix(k, s+":") {
			delete(caches.indexes, k)
			n += len(m)
		}
	}
	for k := range caches.signed {
		if strings.HasPrefix(k, s+"/") {
			delete(caches.signed, k)
			n++
		}
	}
	return n
}
