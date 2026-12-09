package asset

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

// List returns up to limit assets of a repository whose path starts with
// prefix and sorts after after, in path order.
func (s *Store) List(ctx context.Context, repoID int64, prefix, after string, limit int) ([]*Asset, error) {
	like := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(prefix) + "%"
	rows, err := s.pool.Query(ctx, `SELECT `+cols+` FROM asset
		WHERE repo_id = $1 AND path LIKE $2 AND path > $3 ORDER BY path LIMIT $4`, repoID, like, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Asset
	for rows.Next() {
		a, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ErrNoBlob is returned by Link when the blob is not (or no longer) stored.
var ErrNoBlob = errors.New("blob not stored")

// Link creates or repoints the asset at path to an already stored blob,
// without copying bytes (registry blob mounts). A blob removed by GC in the
// meantime fails the foreign key: ErrNoBlob.
func (s *Store) Link(ctx context.Context, repoID, storeID int64, path, kind, contentType, sha256 string, size int64) (*Asset, error) {
	a, err := scan(s.pool.QueryRow(ctx, `INSERT INTO asset (repo_id, path, kind, store_id, sha256, size, content_type)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (repo_id, path) DO UPDATE SET store_id = $4, sha256 = $5, size = $6, content_type = $7, created_at = now()
		RETURNING `+cols, repoID, path, kind, storeID, sha256, size, contentType))
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23503" {
		return nil, ErrNoBlob
	}
	return a, err
}
