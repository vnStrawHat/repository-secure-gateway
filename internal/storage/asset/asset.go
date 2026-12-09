// Package asset stores repository content: assets (one per path) pointing at
// blobs, grouped into components by coordinate (spec 009).
package asset

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/storage/blob"
)

// Coord identifies a component inside a repository.
type Coord struct{ Namespace, Name, Version string }

// Asset is one stored path of a repository.
type Asset struct {
	ID, RepoID     int64
	Path           string
	ComponentID    *int64
	Kind           string // metadata | artifact
	StoreID        int64
	SHA256         string
	Size           int64
	ContentType    string
	CreatedAt      time.Time
	LastVerified   time.Time
	LastDownloaded *time.Time
	// Upstream validators of a proxy asset (spec 051): ETag and
	// Last-Modified of the answer it was stored from; "" = none.
	UpstreamETag, UpstreamModified string
}

var ErrNotFound = errors.New("asset not found")

// Store reads and writes assets and components.
type Store struct {
	pool  *pgxpool.Pool
	blobs *blob.Manager
}

func NewStore(pool *pgxpool.Pool, blobs *blob.Manager) *Store {
	return &Store{pool: pool, blobs: blobs}
}

const cols = `id, repo_id, path, component_id, kind, store_id, sha256, size, content_type, created_at, last_verified, last_downloaded, upstream_etag, upstream_modified`

func scan(row pgx.Row) (*Asset, error) {
	var a Asset
	err := row.Scan(&a.ID, &a.RepoID, &a.Path, &a.ComponentID, &a.Kind, &a.StoreID, &a.SHA256,
		&a.Size, &a.ContentType, &a.CreatedAt, &a.LastVerified, &a.LastDownloaded, &a.UpstreamETag, &a.UpstreamModified)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *Store) Get(ctx context.Context, repoID int64, path string) (*Asset, error) {
	return scan(s.pool.QueryRow(ctx, `SELECT `+cols+` FROM asset WHERE repo_id = $1 AND path = $2`, repoID, path))
}

// Put stores tw's content at path in one transaction: blob row and store
// commit, component upsert (when coord is set), asset upsert. An overwrite
// points the asset at the new blob; the old blob is left for GC.
func (s *Store) Put(ctx context.Context, repoID, storeID int64, path, kind, contentType string, coord *Coord, tw blob.TempWriter) (a *Asset, err error) {
	var tx pgx.Tx
	defer func() {
		if err != nil {
			if tx != nil {
				tx.Rollback(ctx)
			}
			tw.Abort()
		}
	}()
	if tx, err = s.pool.Begin(ctx); err != nil {
		return nil, err
	}
	sha, size, err := s.blobs.Commit(ctx, tx, storeID, tw)
	if err != nil {
		return nil, err
	}
	var compID *int64
	if coord != nil {
		compID = new(int64)
		if err = tx.QueryRow(ctx, `INSERT INTO component (repo_id, namespace, name, version) VALUES ($1, $2, $3, $4)
			ON CONFLICT (repo_id, namespace, name, version) DO UPDATE SET name = EXCLUDED.name RETURNING id`,
			repoID, coord.Namespace, coord.Name, coord.Version).Scan(compID); err != nil {
			return nil, err
		}
	}
	if a, err = scan(tx.QueryRow(ctx, `INSERT INTO asset (repo_id, path, component_id, kind, store_id, sha256, size, content_type)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (repo_id, path) DO UPDATE SET component_id = EXCLUDED.component_id, kind = EXCLUDED.kind,
			store_id = EXCLUDED.store_id, sha256 = EXCLUDED.sha256, size = EXCLUDED.size,
			content_type = EXCLUDED.content_type, last_verified = now(), upstream_etag = '', upstream_modified = ''
		RETURNING `+cols, repoID, path, compID, kind, storeID, sha, size, contentType)); err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return a, nil
}

// Delete removes the asset at path, and its component when no asset is left.
func (s *Store) Delete(ctx context.Context, repoID int64, path string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var compID *int64
	err = tx.QueryRow(ctx, `DELETE FROM asset WHERE repo_id = $1 AND path = $2 RETURNING component_id`, repoID, path).Scan(&compID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if compID != nil {
		// Lock the component first, then check for assets in a separate
		// statement: it gets a fresh snapshot, so an asset a concurrent Put
		// just added (it held this row lock) is seen and not cascaded away.
		if _, err = tx.Exec(ctx, `SELECT 1 FROM component WHERE id = $1 FOR UPDATE`, *compID); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `DELETE FROM component WHERE id = $1
			AND NOT EXISTS (SELECT 1 FROM asset WHERE component_id = $1)`, *compID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// MarkVerified records that upstream confirmed the asset now (proxy TTL),
// with the validators of that answer (spec 051).
func (s *Store) MarkVerified(ctx context.Context, a *Asset, etag, modified string) error {
	err := s.pool.QueryRow(ctx, `UPDATE asset SET last_verified = now(), upstream_etag = $2, upstream_modified = $3
		WHERE id = $1 RETURNING last_verified`, a.ID, etag, modified).Scan(&a.LastVerified)
	if err == nil {
		a.UpstreamETag, a.UpstreamModified = etag, modified
	}
	return err
}

// Open reads the asset's content through its blob store.
func (s *Store) Open(ctx context.Context, a *Asset) (io.ReadSeekCloser, error) {
	in, ok := s.blobs.ByID(a.StoreID)
	if !ok {
		return nil, fmt.Errorf("asset %d: blob store %d not configured", a.ID, a.StoreID)
	}
	r, _, err := in.Store.Open(ctx, a.SHA256)
	return r, err
}

// RecordDownload logs a download and sets last_downloaded.
func (s *Store) RecordDownload(ctx context.Context, a *Asset, userID *int64, clientIP string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `INSERT INTO download_log (repo_id, component_id, asset_id, user_id, client_ip)
		VALUES ($1, $2, $3, $4, $5)`, a.RepoID, a.ComponentID, a.ID, userID, clientIP); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE asset SET last_downloaded = now() WHERE id = $1`, a.ID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
