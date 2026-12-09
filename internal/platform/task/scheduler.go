package task

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

func (r *Runner) schedule(ctx context.Context) {
	t := time.NewTicker(r.tick)
	defer t.Stop()
	for {
		if err := r.scheduleDue(ctx); err != nil && ctx.Err() == nil {
			r.log.Error("job scheduler", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// scheduleDue inserts one job per due task and advances its next_run_at.
func (r *Runner) scheduleDue(ctx context.Context) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		type due struct {
			id            int64
			typ, schedule string
			config        []byte
		}
		rows, _ := tx.Query(ctx, `
			SELECT id, type, schedule, config FROM task
			WHERE enabled AND (next_run_at IS NULL OR next_run_at <= now())
			FOR UPDATE SKIP LOCKED`)
		tasks, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (due, error) {
			var d due
			return d, row.Scan(&d.id, &d.typ, &d.schedule, &d.config)
		})
		if err != nil {
			return err
		}
		for _, d := range tasks {
			sched, err := parser.Parse(d.schedule)
			if err != nil { // edited by hand; EnsureTask rejects bad schedules
				r.log.Error("job scheduler: bad schedule", "task", d.id, "schedule", d.schedule, "err", err)
				continue
			}
			if _, err := tx.Exec(ctx,
				`INSERT INTO job (task_id, type, payload, status) VALUES ($1, $2, $3, 'queued')`,
				d.id, d.typ, d.config); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE task SET next_run_at = $2 WHERE id = $1`,
				d.id, sched.Next(time.Now())); err != nil {
				return err
			}
		}
		return nil
	})
}
