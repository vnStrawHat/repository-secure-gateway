package maintain

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"

	"rsg/internal/security/audit"
)

// InvalidateCache makes the metadata a proxy fetched, or every proxy behind
// a group (nested groups and offline members included), stale: the next
// request for it goes upstream. Not-found answers are forgotten with the
// repository records. It returns the proxies, sorted.
func (s *Service) InvalidateCache(ctx context.Context, name string, ev audit.Entry) ([]string, error) {
	var proxies []string
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var typ string
		err := tx.QueryRow(ctx, `SELECT type FROM repository WHERE name = $1`, name).Scan(&typ)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrNotFound
		case err != nil:
			return err
		case typ == "hosted":
			return ErrNotApplicable
		}
		// now(): the clock last_verified is written with.
		rows, _ := tx.Query(ctx, `WITH RECURSIVE m(id) AS (
				SELECT id FROM repository WHERE name = $1
				UNION SELECT gm.member_id FROM group_member gm JOIN m ON gm.group_id = m.id)
			UPDATE repository r SET cache_invalidated_at = now() FROM m
			WHERE r.id = m.id AND r.type = 'proxy' RETURNING r.name`, name)
		if proxies, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}
		slices.Sort(proxies)
		ev.Action, ev.TargetType, ev.TargetID = "repository.invalidate-cache", "repository", name
		ev.Details = map[string]any{"proxies": proxies}
		return audit.Write(ctx, tx, ev)
	})
	if err == nil {
		s.repos.Invalidate()
	}
	return proxies, err
}
