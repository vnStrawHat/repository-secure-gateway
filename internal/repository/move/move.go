// Package move moves a repository's content to another blob store (spec 028).
//
// Start points the repository at the target store at once and marks it
// moving: new uploads and cache fills land in the target, reads follow each
// asset's own store. The move job then copies every asset still elsewhere,
// one blob at a time, and finally marks the repository active. Every step is
// idempotent, so a failed or interrupted job is simply run again.
package move

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/platform/task"
	"rsg/internal/repository/repo"
	"rsg/internal/security/audit"
	"rsg/internal/storage/blob"
)

const JobType = "repo-move-blobstore"

var (
	ErrNotFound  = errors.New("repository or blob store not found")
	ErrGroup     = errors.New("a group repository stores nothing")
	ErrSameStore = errors.New("the repository already uses this blob store")
	ErrBusy      = errors.New("the repository is moving to another blob store")
)

type Mover struct {
	pool  *pgxpool.Pool
	blobs *blob.Manager
	repos *repo.Store
}

func New(pool *pgxpool.Pool, blobs *blob.Manager, repos *repo.Store) *Mover {
	return &Mover{pool: pool, blobs: blobs, repos: repos}
}

type payload struct {
	Repository string `json:"repository"`
}

// Start switches the repository to the target store, marks it moving and
// queues the move job. Starting again with the same target while moving
// queues a new job (resume after a failure).
func (m *Mover) Start(ctx context.Context, name, target string, ev audit.Entry) error {
	to, ok := m.blobs.ByName(target)
	if !ok {
		return ErrNotFound
	}
	err := pgx.BeginFunc(ctx, m.pool, func(tx pgx.Tx) error {
		var typ, status string
		var from *int64
		err := tx.QueryRow(ctx, `SELECT type, status, blob_store_id FROM repository WHERE name = $1 FOR UPDATE`, name).Scan(&typ, &status, &from)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrNotFound
		case err != nil:
			return err
		case typ == "group":
			return ErrGroup
		case status == "moving" && *from != to.ID:
			return ErrBusy
		case status != "moving" && *from == to.ID:
			return ErrSameStore
		}
		if _, err := tx.Exec(ctx, `UPDATE repository SET blob_store_id = $2, status = 'moving', updated_at = now() WHERE name = $1`,
			name, to.ID); err != nil {
			return err
		}
		// One job at a time: resuming while a job is queued or running adds none.
		var active bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM job WHERE type = $1 AND status IN ('queued', 'running')
			AND payload->>'repository' = $2)`, JobType, name).Scan(&active); err != nil {
			return err
		}
		if !active {
			if err := task.Enqueue(ctx, tx, JobType, payload{name}); err != nil {
				return err
			}
		}
		ev.Action, ev.TargetType, ev.TargetID = "repository.move", "repository", name
		ev.Details = map[string]any{"blob_store": target, "resume": status == "moving"}
		return audit.Write(ctx, tx, ev)
	})
	if err == nil {
		m.repos.Invalidate()
	}
	return err
}

// Resume queues a move job for every moving repository without a queued one.
// Call it at startup, before workers run: a job left running by the previous
// process is marked interrupted by the runner, not resumed.
func (m *Mover) Resume(ctx context.Context) error {
	_, err := m.pool.Exec(ctx, `INSERT INTO job (type, payload, status)
		SELECT $1, jsonb_build_object('repository', r.name), 'queued' FROM repository r
		WHERE r.status = 'moving' AND NOT EXISTS (SELECT 1 FROM job j WHERE j.type = $1
			AND j.status = 'queued' AND j.payload->>'repository' = r.name)`, JobType)
	return err
}

// Progress is what is left of a move.
type Progress struct {
	Moving         bool   `json:"moving"`
	BlobStore      string `json:"blob_store"`
	RemainingFiles int64  `json:"remaining_files"`
	RemainingBytes int64  `json:"remaining_bytes"`
	Job            *Job   `json:"job"` // latest move job of this repository, if any
}

type Job struct {
	ID     int64   `json:"id"`
	Status string  `json:"status"`
	Error  *string `json:"error"`
}

func (m *Mover) Progress(ctx context.Context, name string) (*Progress, error) {
	var p Progress
	var store *int64
	err := m.pool.QueryRow(ctx, `SELECT r.status = 'moving', r.blob_store_id,
		(SELECT count(*) FROM asset a WHERE a.repo_id = r.id AND a.store_id <> r.blob_store_id),
		(SELECT coalesce(sum(a.size), 0) FROM asset a WHERE a.repo_id = r.id AND a.store_id <> r.blob_store_id)
		FROM repository r WHERE r.name = $1`, name).Scan(&p.Moving, &store, &p.RemainingFiles, &p.RemainingBytes)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if store != nil {
		if in, ok := m.blobs.ByID(*store); ok {
			p.BlobStore = in.Name
		}
	}
	var j Job
	err = m.pool.QueryRow(ctx, `SELECT id, status, error FROM job WHERE type = $1 AND payload->>'repository' = $2
		ORDER BY id DESC LIMIT 1`, JobType, name).Scan(&j.ID, &j.Status, &j.Error)
	if err == nil {
		p.Job = &j
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	return &p, nil
}

// Run is the job handler.
func (m *Mover) Run(ctx context.Context, j *task.Job) error {
	var p payload
	if err := json.Unmarshal(j.Payload, &p); err != nil {
		return err
	}
	var repoID, target int64
	var status string
	if err := m.pool.QueryRow(ctx, `SELECT id, blob_store_id, status FROM repository WHERE name = $1`, p.Repository).
		Scan(&repoID, &target, &status); err != nil {
		return fmt.Errorf("%s: %w", p.Repository, err)
	}
	if status != "moving" {
		j.Logf("%s is not moving; nothing to do", p.Repository)
		return nil
	}
	to, ok := m.blobs.ByID(target)
	if !ok {
		return fmt.Errorf("blob store %d not configured", target)
	}
	var copied, reused, bytes int64
	for {
		rows, _ := m.pool.Query(ctx, `SELECT DISTINCT store_id, sha256 FROM asset WHERE repo_id = $1 AND store_id <> $2 LIMIT 100`, repoID, target)
		type key struct {
			store int64
			sha   string
		}
		batch, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (key, error) {
			var k key
			return k, r.Scan(&k.store, &k.sha)
		})
		if err != nil {
			return err
		}
		if len(batch) == 0 {
			break
		}
		for _, k := range batch {
			n, err := m.one(ctx, repoID, k.store, to, k.sha)
			if err != nil {
				return fmt.Errorf("blob %s: %w", k.sha, err)
			}
			if n > 0 {
				copied, bytes = copied+1, bytes+n
			} else {
				reused++
			}
		}
		j.Logf("%s: %d blobs copied (%d bytes), %d already in %s", p.Repository, copied, bytes, reused, to.Name)
	}
	if _, err := m.pool.Exec(ctx, `UPDATE repository SET status = 'active', updated_at = now() WHERE id = $1 AND status = 'moving'`, repoID); err != nil {
		return err
	}
	m.repos.Invalidate()
	j.Logf("%s: done; blobs left in the old store are removed by blob-gc once unreferenced", p.Repository)
	return nil
}

// one moves the assets of repoID holding (from, sha) to the target store,
// copying the object unless the target has it. It returns the bytes copied.
func (m *Mover) one(ctx context.Context, repoID, from int64, to *blob.Info, sha string) (int64, error) {
	repoint := func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE asset SET store_id = $3 WHERE repo_id = $1 AND store_id = $2 AND sha256 = $4`, repoID, from, to.ID, sha)
		return err
	}
	// Reuse: lock the target row first (GC skips locked rows), then check the object.
	reused := false
	err := pgx.BeginFunc(ctx, m.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE blob SET last_touched = now() WHERE store_id = $1 AND sha256 = $2`, to.ID, sha)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		if ok, err := to.Store.Exists(ctx, sha); err != nil || !ok {
			return err
		}
		reused = true
		return repoint(tx)
	})
	if err != nil || reused {
		return 0, err
	}
	src, ok := m.blobs.ByID(from)
	if !ok {
		return 0, fmt.Errorf("source blob store %d not configured", from)
	}
	r, _, err := src.Store.Open(ctx, sha)
	if err != nil {
		return 0, err
	}
	defer r.Close()
	tw, err := to.Store.Create(ctx)
	if err != nil {
		return 0, err
	}
	defer tw.Abort()
	if _, err := io.Copy(tw, r); err != nil {
		return 0, err
	}
	got, size := tw.Sum()
	if got != sha {
		return 0, fmt.Errorf("source content does not match its sha256 (got %s)", got)
	}
	return size, pgx.BeginFunc(ctx, m.pool, func(tx pgx.Tx) error {
		if _, _, err := m.blobs.Commit(ctx, tx, to.ID, tw); err != nil {
			return err
		}
		return repoint(tx)
	})
}
