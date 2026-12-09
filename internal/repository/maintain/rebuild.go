package maintain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"rsg/internal/platform/task"
	"rsg/internal/repository/format"
	"rsg/internal/repository/repo"
	"rsg/internal/security/audit"
)

// JobType rebuilds the indexes of one repository.
const JobType = "repo-rebuild-metadata"

type payload struct {
	Repository   string `json:"repository"`
	CheckContent bool   `json:"check_content,omitempty"` // hosted (spec 052)
}

// Rebuildable: every proxy, and hosted repositories of a format with an index.
func (s *Service) Rebuildable(rp *repo.Repository) bool {
	_, ok := s.rebuilders[rp.Format]
	return rp.Type == "proxy" || rp.Type == "hosted" && ok
}

// StartRebuild queues the rebuild of a repository's indexes, with a check
// of the stored content (hosted, spec 052), and audits it; while one is
// queued or running for it, none is added. It returns the job and whether
// that job checks content.
func (s *Service) StartRebuild(ctx context.Context, name string, checkContent bool, ev audit.Entry) (int64, bool, error) {
	rp, err := s.repos.Get(ctx, name)
	if errors.Is(err, repo.ErrNotFound) {
		return 0, false, ErrNotFound
	}
	if err != nil {
		return 0, false, err
	}
	if !s.Rebuildable(rp) || checkContent && rp.Type != "hosted" {
		return 0, false, ErrNotApplicable
	}
	var id int64
	var checks bool
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// The row lock serializes concurrent requests: one job per repository.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM repository WHERE name = $1 FOR UPDATE`, name); err != nil {
			return err
		}
		var active bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM job WHERE type = $1 AND status IN ('queued', 'running')
			AND payload->>'repository' = $2)`, JobType, name).Scan(&active); err != nil {
			return err
		}
		if !active {
			if err := task.Enqueue(ctx, tx, JobType, payload{name, checkContent}); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(ctx, `SELECT id, coalesce((payload->>'check_content')::bool, false) FROM job
			WHERE type = $1 AND status IN ('queued', 'running') AND payload->>'repository' = $2
			ORDER BY id DESC LIMIT 1`, JobType, name).Scan(&id, &checks); err != nil {
			return err
		}
		ev.Action, ev.TargetType, ev.TargetID = "repository.rebuild-metadata", "repository", name
		ev.Details = map[string]any{"job": id, "already_queued": active, "check_content": checks}
		return audit.Write(ctx, tx, ev)
	})
	return id, checks, err
}

// RunRebuild is the job handler.
func (s *Service) RunRebuild(ctx context.Context, j *task.Job) error {
	var p payload
	if err := json.Unmarshal(j.Payload, &p); err != nil {
		return err
	}
	rp, err := s.repos.Get(ctx, p.Repository)
	if err != nil {
		return fmt.Errorf("%s: %w", p.Repository, err)
	}
	re := s.rebuilders[rp.Format]
	if re == nil {
		j.Logf("%s: nothing is derived from the stored copies of a %s proxy", rp.Name, rp.Format)
		return nil
	}
	var opt format.RebuildOptions
	if p.CheckContent && rp.Type == "hosted" {
		missing, err := s.checkContent(ctx, rp, j.Logf)
		if err != nil {
			return err
		}
		if len(missing) > 0 {
			opt.Missing = s.stillMissing(rp, missing)
		}
	}
	return re(ctx, s.svc, rp, opt, j.Logf)
}
