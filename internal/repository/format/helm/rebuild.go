package helm

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"rsg/internal/repository/format"
	"rsg/internal/repository/repo"
	"rsg/internal/storage/asset"
	"rsg/internal/storage/blob"
)

// Rebuild makes a repository's index match the charts it stores (spec 050).
// Hosted: entries of stored charts the index lacks are added, entries
// without a chart (or, with opt.Missing, whose chart lost its content)
// dropped, other entries kept as they are; the index is written only when it
// changed, and recreated when it has no blob or does not parse. Proxy: the
// parsed upstream index is dropped and parsed again from the stored copy on
// the next request.
func Rebuild(ctx context.Context, svc *format.Services, rp *repo.Repository, opt format.RebuildOptions, logf func(string, ...any)) error {
	switch rp.Type {
	case "proxy":
		logf("dropped %d parsed index(es) of %s", forget(rp.ID), rp.Name)
		return nil
	case "hosted":
	default:
		return fmt.Errorf("%s is a %s repository: it has no index to rebuild", rp.Name, rp.Type)
	}
	defer indexLocks.Lock(strconv.FormatInt(rp.ID, 10))()
	_, err := svc.Assets.Get(ctx, rp.ID, indexPath)
	exists := err == nil
	if err != nil && !errors.Is(err, asset.ErrNotFound) {
		return err
	}
	idx, err := loadHosted(ctx, svc, rp)
	if errors.Is(err, blob.ErrNotFound) || errors.Is(err, errBadIndex) {
		logf("%s: %s is unreadable (%v): recreating it from the stored charts", rp.Name, indexPath, err)
		idx, err, exists = Index{}, nil, false
	}
	if err != nil {
		return err
	}
	before := entries(idx)
	if exists {
		if err := dropMissing(ctx, svc, rp); err != nil {
			return err
		}
		if idx, err = loadHosted(ctx, svc, rp); err != nil {
			return err
		}
	}
	// A chart whose content opt reports missing counts as not stored (spec 052).
	gone := map[string]bool{}
	for name, list := range idx {
		var keep []*Entry
		for _, e := range list {
			if p := chartPath(name, e.Version); opt.IsMissing(ctx, p) {
				gone[p] = true
				logf("dropped %s: content missing", p)
			} else {
				keep = append(keep, e)
			}
		}
		if len(keep) == 0 {
			delete(idx, name)
		} else {
			idx[name] = keep
		}
	}
	dropped := before - entries(idx)
	checked, added := 0, 0
	for after := ""; ; {
		page, err := svc.Assets.List(ctx, rp.ID, "/charts/", after, 500)
		if err != nil {
			return err
		}
		for _, a := range page {
			name, ver, ok := parseChartPath(a.Path)
			if !ok || a.Kind != "artifact" {
				continue
			}
			checked++
			if idx.find(name, ver) != nil || gone[a.Path] {
				continue
			}
			if opt.IsMissing(ctx, a.Path) {
				logf("skipped %s: content missing; not listed", a.Path)
				continue
			}
			b, err := svc.ReadAll(ctx, a)
			if errors.Is(err, blob.ErrNotFound) {
				logf("skipped %s: its stored content is missing; not listed", a.Path)
				continue
			}
			if err != nil {
				return err
			}
			fields, err := ReadChart(b)
			if err != nil || fields["name"] != name || fields["version"] != ver {
				logf("skipped %s: not a readable chart %s %s", a.Path, name, ver)
				continue
			}
			fields["created"], fields["digest"] = a.CreatedAt.UTC().Format(time.RFC3339), a.SHA256
			idx[name] = append(idx[name], &Entry{Name: name, Version: ver, URLs: []string{a.Path[1:]}, Digest: a.SHA256, Fields: fields})
			added++
		}
		if len(page) < 500 {
			break
		}
		after = page[len(page)-1].Path
	}
	if added > 0 || !exists || len(gone) > 0 {
		if err := saveHosted(ctx, svc, rp, idx); err != nil {
			return err
		}
	}
	created := 0
	if !exists {
		created = 1
	}
	logf("%s: %d charts checked, %d entries added, %d dropped, %d index created", rp.Name, checked, added, dropped, created)
	return nil
}

func entries(idx Index) int {
	n := 0
	for _, list := range idx {
		n += len(list)
	}
	return n
}

// forget drops a repository's parsed index; it returns how many it dropped.
func forget(repoID int64) int {
	parsed.mu.Lock()
	defer parsed.mu.Unlock()
	_, ok := parsed.m[repoID]
	delete(parsed.m, repoID)
	if ok {
		return 1
	}
	return 0
}
