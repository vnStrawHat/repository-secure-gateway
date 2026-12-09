package blob

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// GC deletes blobs untouched for grace that nothing references, then temp
// files older than grace. One transaction per blob; the asset foreign key
// (ON DELETE RESTRICT) is the reference check. Returns blobs deleted.
func (m *Manager) GC(ctx context.Context, grace time.Duration, logf func(string, ...any)) (int, error) {
	deleted, skipped := 0, 0
	var lastStore int64
	lastSHA := ""
	for {
		// Keyset scan of candidates; each is re-checked under lock below.
		rows, err := m.pool.Query(ctx, `SELECT store_id, sha256 FROM blob
			WHERE last_touched < now() - $1 * interval '1 second' AND (store_id, sha256) > ($2, $3)
			ORDER BY store_id, sha256 LIMIT 500`, grace.Seconds(), lastStore, lastSHA)
		if err != nil {
			return deleted, err
		}
		type key struct {
			store int64
			sha   string
		}
		batch, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (key, error) {
			var k key
			return k, r.Scan(&k.store, &k.sha)
		})
		if err != nil {
			return deleted, err
		}
		if len(batch) == 0 {
			break
		}
		for _, k := range batch {
			ok, err := m.gcOne(ctx, k.store, k.sha, grace)
			if err != nil {
				return deleted, fmt.Errorf("gc %d/%s: %w", k.store, k.sha, err)
			}
			if ok {
				deleted++
			} else {
				skipped++
			}
		}
		lastStore, lastSHA = batch[len(batch)-1].store, batch[len(batch)-1].sha
	}
	logf("blobs deleted: %d, kept (referenced or touched): %d", deleted, skipped)
	temps, err := m.cleanTemp(grace)
	logf("stale temp files removed: %d", temps)
	return deleted, err
}

func (m *Manager) gcOne(ctx context.Context, storeID int64, sha string, grace time.Duration) (bool, error) {
	in, ok := m.ByID(storeID)
	if !ok {
		return false, nil // store no longer configured: leave its rows alone
	}
	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	var found bool
	err = tx.QueryRow(ctx, `SELECT true FROM blob WHERE store_id = $1 AND sha256 = $2
		AND last_touched < now() - $3 * interval '1 second' FOR UPDATE SKIP LOCKED`, storeID, sha, grace.Seconds()).Scan(&found)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil // touched again, locked by a writer, or gone
	}
	if err != nil {
		return false, err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM blob WHERE store_id = $1 AND sha256 = $2`, storeID, sha); err != nil {
		var pg *pgconn.PgError
		// Still referenced: RESTRICT raises restrict_violation (23001),
		// NO ACTION raises foreign_key_violation (23503).
		if errors.As(err, &pg) && (pg.Code == "23001" || pg.Code == "23503") {
			return false, nil
		}
		return false, err
	}
	if err = in.Store.Delete(ctx, sha); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

// cleanTemp removes LocalTemp files ("blob-*") older than grace from the
// data directory and from the stores that keep their own (file stores).
func (m *Manager) cleanTemp(grace time.Duration) (int, error) {
	dirs := []string{m.tmpDir}
	for _, in := range m.All() {
		if t, ok := in.Store.(interface{ TempDir() string }); ok {
			dirs = append(dirs, t.TempDir())
		}
	}
	n := 0
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			if dir == m.tmpDir {
				return n, err
			}
			continue // a store's own temp dir: an unreachable store must not stop blob-gc
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasPrefix(e.Name(), "blob-") {
				continue
			}
			if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > grace {
				if os.Remove(filepath.Join(dir, e.Name())) == nil {
					n++
				}
			}
		}
	}
	return n, nil
}
