package maintain

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/sync/errgroup"

	"rsg/internal/repository/repo"
)

// maxListed caps the missing paths written to the job log.
const maxListed = 100

// checkContent returns the artifacts of rp whose content (blob) is gone
// (spec 052): their blob store is asked, s.workers at a time and once per
// blob, outside any index lock. A storage error stops it.
// ponytail: holds every artifact path of the repository in memory (a few
// MB per 100k files); page the check if repositories reach millions.
func (s *Service) checkContent(ctx context.Context, rp *repo.Repository, logf func(string, ...any)) (map[string]time.Time, error) {
	start := time.Now()
	type blobRef struct {
		store int64
		sha   string
	}
	byBlob := map[blobRef][]string{}
	verified := map[string]time.Time{} // last_verified of each path, as checked
	files := 0
	for after := ""; ; {
		rows, err := s.pool.Query(ctx, `SELECT path, store_id, sha256, last_verified FROM asset
			WHERE repo_id = $1 AND kind = 'artifact' AND path > $2 ORDER BY path LIMIT 5000`, rp.ID, after)
		if err != nil {
			return nil, err
		}
		var path, sha string
		var store int64
		var at time.Time
		n := 0
		if _, err := pgx.ForEachRow(rows, []any{&path, &store, &sha, &at}, func() error {
			k := blobRef{store, sha}
			byBlob[k] = append(byBlob[k], path)
			verified[path] = at
			after = path
			n++
			return nil
		}); err != nil {
			return nil, err
		}
		files += n
		if n < 5000 {
			break
		}
	}
	var mu sync.Mutex
	missing := map[string]time.Time{}
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(s.workers)
	for k, paths := range byBlob {
		if gctx.Err() != nil {
			break // cancelled, or a check failed
		}
		g.Go(func() error {
			in, ok := s.svc.Blobs.ByID(k.store)
			if !ok {
				return fmt.Errorf("blob store %d is not configured", k.store)
			}
			ok, err := in.Store.Exists(gctx, k.sha)
			if err != nil {
				return fmt.Errorf("checking %s: %w", paths[0], err)
			}
			if !ok {
				mu.Lock()
				for _, p := range paths {
					missing[p] = verified[p]
				}
				mu.Unlock()
			}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	logf("content check: %d files (%d blobs) checked in %s with %d workers, %d with content missing",
		files, len(byBlob), time.Since(start).Round(time.Millisecond), s.workers, len(missing))
	sorted := slices.Sorted(func(yield func(string) bool) {
		for p := range missing {
			if !yield(p) {
				return
			}
		}
	})
	for i, p := range sorted {
		if i == maxListed {
			logf("... and %d more", len(sorted)-maxListed)
			break
		}
		logf("content missing: %s (upload it again)", p)
	}
	return missing, nil
}

// stillMissing is RebuildOptions.Missing over the paths checkContent
// found. A path written since the check (last_verified moved: uploaded
// again) is asked of the store again; the others cost one row read, so a
// rebuild after a bad restore does not hold the index lock for a store
// call per lost file.
func (s *Service) stillMissing(rp *repo.Repository, set map[string]time.Time) func(context.Context, string) bool {
	return func(ctx context.Context, path string) bool {
		at, ok := set[path]
		if !ok {
			return false
		}
		a, err := s.svc.Assets.Get(ctx, rp.ID, path)
		if err != nil {
			return false // gone, or unreadable: the rebuild's own checks decide
		}
		if a.LastVerified.Equal(at) {
			return true
		}
		in, ok := s.svc.Blobs.ByID(a.StoreID)
		if !ok {
			return false
		}
		ok, err = in.Store.Exists(ctx, a.SHA256)
		return err == nil && !ok
	}
}
