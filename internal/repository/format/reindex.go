package format

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"rsg/internal/repository/cleanup"
	"rsg/internal/repository/repo"
	"rsg/internal/storage/asset"
)

// Reindexer rewrites the indexes of a repository after a cleanup run removed
// components from it (specs 034, 036).
type Reindexer func(ctx context.Context, svc *Services, repository string, removed cleanup.Removed) error

// StoredVersions returns the versions a repository still holds of a component.
func (s *Services) StoredVersions(ctx context.Context, repoID int64, namespace, name string) (map[string]bool, error) {
	rows, _ := s.Pool.Query(ctx, `SELECT version FROM component WHERE repo_id = $1 AND namespace = $2 AND name = $3`, repoID, namespace, name)
	vs, err := pgx.CollectRows(rows, pgx.RowTo[string])
	out := make(map[string]bool, len(vs))
	for _, v := range vs {
		out[v] = true
	}
	return out, err
}

// DeleteIfStored removes the asset at path; a missing one is not an error.
func (s *Services) DeleteIfStored(ctx context.Context, repoID int64, path string) error {
	if err := s.Assets.Delete(ctx, repoID, path); err != nil && !errors.Is(err, asset.ErrNotFound) {
		return err
	}
	return nil
}

// Rebuilder makes the indexes of a hosted or proxy repository match the
// artifacts it stores, with no upstream contact (spec 050). Hosted: entries
// for stored artifacts are added, entries without one dropped, a missing
// index created, and what only the client knew kept. Proxy: indexes derived
// in memory from the stored upstream copies are dropped.
type Rebuilder func(ctx context.Context, svc *Services, rp *repo.Repository, opt RebuildOptions, logf func(string, ...any)) error

// RebuildOptions of a Rebuilder.
type RebuildOptions struct {
	// Missing, when set (a content check, spec 052), reports whether the
	// stored artifact at path has lost its content; such an artifact counts
	// as not stored. It checks again, so content uploaded since is kept.
	Missing func(ctx context.Context, path string) bool
}

// IsMissing reports o.Missing(ctx, path); false without a content check.
func (o RebuildOptions) IsMissing(ctx context.Context, path string) bool {
	return o.Missing != nil && o.Missing(ctx, path)
}
