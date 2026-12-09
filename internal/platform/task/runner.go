package task

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/robfig/cron/v3"
)

// Runner owns the scheduler and the worker pool.
type Runner struct {
	pool     *pgxpool.Pool
	log      *slog.Logger
	workers  int
	handlers map[string]Handler

	tick  time.Duration // scheduler period
	poll  time.Duration // idle worker poll period
	drain time.Duration // how long Run waits for handlers after cancel

	total *prometheus.CounterVec
	dur   *prometheus.HistogramVec
}

// New returns a Runner with workers goroutines. Metrics are registered on reg;
// a nil reg leaves them unregistered.
func New(pool *pgxpool.Pool, log *slog.Logger, workers int, reg prometheus.Registerer) *Runner {
	r := &Runner{
		pool: pool, log: log, workers: max(workers, 1), handlers: map[string]Handler{},
		tick: 15 * time.Second, poll: 2 * time.Second, drain: 30 * time.Second,
		total: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "rsg_jobs_total", Help: "Finished jobs by type and status.",
		}, []string{"type", "status"}),
		dur: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "rsg_job_duration_seconds", Help: "Job run time by type.",
			Buckets: prometheus.ExponentialBuckets(0.1, 4, 10), // 0.1 s .. ~7 h
		}, []string{"type"}),
	}
	if reg != nil {
		reg.MustRegister(r.total, r.dur)
	}
	return r
}

// Register sets the handler for jobType. Call it before Run.
func (r *Runner) Register(jobType string, h Handler) { r.handlers[jobType] = h }

var parser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

// EnsureTask creates the named task with schedule, or updates the type and
// config of an existing one. It never changes the schedule or enabled of an
// existing task: administrators own them (spec 034). A new task first runs
// at the next cron time.
func (r *Runner) EnsureTask(ctx context.Context, jobType, name, schedule string, config json.RawMessage) error {
	sched, err := parser.Parse(schedule)
	if err != nil {
		return fmt.Errorf("task %s: schedule %q: %w", name, schedule, err)
	}
	if len(config) == 0 {
		config = json.RawMessage("{}")
	}
	_, err = r.pool.Exec(ctx, `
		INSERT INTO task (type, name, schedule, config, next_run_at) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (name) DO UPDATE SET type = EXCLUDED.type, config = EXCLUDED.config`,
		jobType, name, schedule, config, sched.Next(time.Now()))
	return err
}

// Enqueue inserts a job to run as soon as a worker is free.
func (r *Runner) Enqueue(ctx context.Context, jobType string, payload any) (int64, error) {
	b, err := json.Marshal(payload)
	if err != nil {
		return 0, err
	}
	var id int64
	err = r.pool.QueryRow(ctx,
		`INSERT INTO job (type, payload, status) VALUES ($1, $2, 'queued') RETURNING id`, jobType, b).Scan(&id)
	return id, err
}

// Recover marks every running job interrupted: one process runs jobs (the
// only node, or the leader, spec 054), so they belong to a dead one. Call it
// at startup before anything resumes work from the job table.
func (r *Runner) Recover(ctx context.Context) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE job SET status = 'failed', error = 'interrupted', finished_at = now() WHERE status = 'running'`)
	if err != nil {
		return fmt.Errorf("job runner: %w", err)
	}
	if n := tag.RowsAffected(); n > 0 {
		r.log.Warn("jobs marked interrupted", "count", n)
	}
	return nil
}

// Run starts the scheduler and workers and blocks until ctx is cancelled.
// It then cancels running handlers and waits up to the drain timeout.
func (r *Runner) Run(ctx context.Context) error {
	var wg sync.WaitGroup
	wg.Go(func() { r.schedule(ctx) })
	for range r.workers {
		wg.Go(func() { r.work(ctx) })
	}
	r.log.Info("job runner started", "workers", r.workers)
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()

	<-ctx.Done()
	select {
	case <-done:
	case <-time.After(r.drain):
		r.log.Warn("job runner: handlers still running after drain timeout", "timeout", r.drain)
	}
	return nil
}
