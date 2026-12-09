package task

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
)

func (r *Runner) work(ctx context.Context) {
	for {
		j, err := r.claim(ctx)
		if err != nil && ctx.Err() == nil {
			r.log.Error("job claim", "err", err)
		}
		if j != nil {
			r.runJob(ctx, j)
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(r.poll):
		}
	}
}

// claim marks the oldest due queued job running; nil when there is none.
func (r *Runner) claim(ctx context.Context) (*Job, error) {
	j := &Job{}
	err := r.pool.QueryRow(ctx, `
		UPDATE job SET status = 'running', started_at = now()
		WHERE id = (SELECT id FROM job WHERE status = 'queued' AND run_at <= now()
		            ORDER BY run_at, id FOR UPDATE SKIP LOCKED LIMIT 1)
		RETURNING id, type, task_id, payload`).Scan(&j.ID, &j.Type, &j.TaskID, &j.Payload)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return j, nil
}

func (r *Runner) runJob(ctx context.Context, j *Job) {
	start := time.Now()
	jctx, cancel := context.WithCancel(ctx)
	var cancelled atomic.Bool
	watched := make(chan struct{})
	go func() { // an administrator's cancel (spec 034)
		defer close(watched)
		for {
			select {
			case <-jctx.Done():
				return
			case <-time.After(r.poll):
			}
			var asked bool
			if err := r.pool.QueryRow(jctx, `SELECT cancel_requested_at IS NOT NULL FROM job WHERE id = $1`, j.ID).Scan(&asked); err == nil && asked {
				cancelled.Store(true)
				cancel()
				return
			}
		}
	}()
	err := r.call(jctx, j)
	cancel()
	<-watched
	d := time.Since(start)

	status, errText := "succeeded", (*string)(nil)
	switch {
	case cancelled.Load():
		status, errText = "cancelled", new("cancelled by an administrator")
	case err != nil:
		status, errText = "failed", new(err.Error())
	}
	r.total.WithLabelValues(j.Type, status).Inc()
	r.dur.WithLabelValues(j.Type).Observe(d.Seconds())
	r.log.Info("job finished", "id", j.ID, "type", j.Type, "status", status, "duration", d, "err", err)

	// The run ctx may be cancelled already; the result must still be saved.
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if _, err := r.pool.Exec(wctx,
		`UPDATE job SET status = $2, error = $3, log = $4, finished_at = now() WHERE id = $1`,
		j.ID, status, errText, j.logText()); err != nil {
		r.log.Error("job result not saved", "id", j.ID, "err", err)
	}
}

func (r *Runner) call(ctx context.Context, j *Job) (err error) {
	h, ok := r.handlers[j.Type]
	if !ok {
		return fmt.Errorf("no handler registered for job type %q", j.Type)
	}
	defer func() {
		if p := recover(); p != nil {
			r.log.Error("job panic", "id", j.ID, "type", j.Type, "panic", p, "stack", string(debug.Stack()))
			err = fmt.Errorf("panic: %v", p)
		}
	}()
	return h(ctx, j)
}
