package task

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/security/audit"
)

// Errors of RunNow, UpdateTask and CancelJob.
var (
	ErrNoTask   = errors.New("task not found")
	ErrRunning  = errors.New("a job of this task is already queued or running")
	ErrOwned    = errors.New("this schedule is set on the intel source")
	ErrNoJob    = errors.New("job not found")
	ErrFinished = errors.New("the job has finished")
)

// UpdateTask sets a task's schedule and enabled flag (spec 034). A changed
// schedule, or enabling, starts from the next cron time.
func UpdateTask(ctx context.Context, pool *pgxpool.Pool, name, schedule string, enabled bool, e audit.Entry) error {
	if strings.HasPrefix(name, "intel-sync:") {
		return ErrOwned
	}
	sched, err := parser.Parse(schedule)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE task SET schedule = $2, enabled = $3,
			next_run_at = CASE WHEN schedule = $2 AND enabled = $3 THEN next_run_at ELSE $4 END WHERE name = $1`,
			name, schedule, enabled, sched.Next(time.Now()))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNoTask
		}
		e.TargetType, e.TargetID, e.Details = "task", name, map[string]any{"schedule": schedule, "enabled": enabled}
		return audit.Write(ctx, tx, e)
	})
}

// CancelJob cancels a queued job at once and asks the worker of a running
// one to cancel it (spec 034).
func CancelJob(ctx context.Context, pool *pgxpool.Pool, id int64, e audit.Entry) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var status, typ string
		err := tx.QueryRow(ctx, `SELECT status, type FROM job WHERE id = $1 FOR UPDATE`, id).Scan(&status, &typ)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoJob
		}
		if err != nil {
			return err
		}
		switch status {
		case "queued":
			_, err = tx.Exec(ctx, `UPDATE job SET status = 'cancelled', error = 'cancelled by an administrator', finished_at = now(),
				cancel_requested_at = now() WHERE id = $1`, id)
		case "running":
			_, err = tx.Exec(ctx, `UPDATE job SET cancel_requested_at = coalesce(cancel_requested_at, now()) WHERE id = $1`, id)
		default:
			return ErrFinished
		}
		if err != nil {
			return err
		}
		e.TargetType, e.TargetID, e.Details = "job", strconv.FormatInt(id, 10), map[string]any{"type": typ, "status": status}
		return audit.Write(ctx, tx, e)
	})
}

// LastJob is the newest job of a task.
type LastJob struct {
	ID         int64      `json:"id"`
	Status     string     `json:"status"`
	FinishedAt *time.Time `json:"finished_at"`
}

// Info describes a scheduled task.
type Info struct {
	Name      string     `json:"name"`
	Type      string     `json:"type"`
	Schedule  string     `json:"schedule"`
	Enabled   bool       `json:"enabled"`
	NextRunAt *time.Time `json:"next_run_at"`
	Last      *LastJob   `json:"last"`
}

// JobInfo is one row of the job history. Log is set only by JobByID.
type JobInfo struct {
	ID         int64      `json:"id"`
	Task       *string    `json:"task"`
	Type       string     `json:"type"`
	Status     string     `json:"status"`
	RunAt      time.Time  `json:"run_at"`
	StartedAt  *time.Time `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
	Error      *string    `json:"error"`
	Log        *string    `json:"log,omitempty"`
}

// JobFilter selects job history rows; Before is an id cursor (0 = newest).
type JobFilter struct {
	Task, Status string
	// Q is looked for, ignoring case, in the task name, the job type and the error; a job id matches too.
	Q      string
	Before int64
	Limit  int
}

// Tasks lists the scheduled tasks with their newest job.
func Tasks(ctx context.Context, pool *pgxpool.Pool) ([]Info, error) {
	rows, _ := pool.Query(ctx, `
		SELECT t.name, t.type, t.schedule, t.enabled, t.next_run_at, j.id, j.status, j.finished_at
		FROM task t
		LEFT JOIN LATERAL (SELECT id, status, finished_at FROM job WHERE task_id = t.id ORDER BY id DESC LIMIT 1) j ON true
		ORDER BY t.name`)
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Info, error) {
		var t Info
		var id *int64
		var status *string
		var fin *time.Time
		err := row.Scan(&t.Name, &t.Type, &t.Schedule, &t.Enabled, &t.NextRunAt, &id, &status, &fin)
		if id != nil {
			t.Last = &LastJob{ID: *id, Status: *status, FinishedAt: fin}
		}
		return t, err
	})
}

// RunNow queues a job for the named task unless one is already queued or running.
func RunNow(ctx context.Context, pool *pgxpool.Pool, name string, e audit.Entry) (int64, error) {
	var jobID int64
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `SELECT id FROM task WHERE name = $1 FOR UPDATE`, name).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoTask
		}
		if err != nil {
			return err
		}
		var busy bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM job WHERE task_id = $1 AND status IN ('queued', 'running'))`, id).Scan(&busy); err != nil {
			return err
		}
		if busy {
			return ErrRunning
		}
		if err := tx.QueryRow(ctx, `INSERT INTO job (task_id, type, payload, status)
			SELECT id, type, config, 'queued' FROM task WHERE id = $1 RETURNING id`, id).Scan(&jobID); err != nil {
			return err
		}
		e.TargetType, e.TargetID, e.Details = "task", name, map[string]any{"job": jobID}
		return audit.Write(ctx, tx, e)
	})
	return jobID, err
}

const jobCols = `j.id, t.name, j.type, j.status, j.run_at, j.started_at, j.finished_at, j.error`

func scanJob(row pgx.CollectableRow) (JobInfo, error) {
	var j JobInfo
	return j, row.Scan(&j.ID, &j.Task, &j.Type, &j.Status, &j.RunAt, &j.StartedAt, &j.FinishedAt, &j.Error)
}

// Jobs lists job history, newest first.
func Jobs(ctx context.Context, pool *pgxpool.Pool, f JobFilter) ([]JobInfo, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	rows, _ := pool.Query(ctx, `SELECT `+jobCols+` FROM job j LEFT JOIN task t ON t.id = j.task_id
		WHERE ($1 = '' OR t.name = $1) AND ($2 = '' OR j.status = $2) AND ($3 = 0 OR j.id < $3)
			AND ($5 = '' OR j.id::text = $5
				OR position(lower($5) in lower(coalesce(t.name, '') || ' ' || j.type || ' ' || coalesce(j.error, ''))) > 0)
		ORDER BY j.id DESC LIMIT $4`, f.Task, f.Status, f.Before, f.Limit, strings.TrimSpace(f.Q))
	return pgx.CollectRows(rows, scanJob)
}

// JobByID returns one job with its log, or nil when it does not exist.
func JobByID(ctx context.Context, pool *pgxpool.Pool, id int64) (*JobInfo, error) {
	rows, _ := pool.Query(ctx, `SELECT `+jobCols+`, j.log FROM job j LEFT JOIN task t ON t.id = j.task_id WHERE j.id = $1`, id)
	j, err := pgx.CollectExactlyOneRow(rows, func(row pgx.CollectableRow) (JobInfo, error) {
		var j JobInfo
		var log string
		err := row.Scan(&j.ID, &j.Task, &j.Type, &j.Status, &j.RunAt, &j.StartedAt, &j.FinishedAt, &j.Error, &log)
		j.Log = &log
		return j, err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &j, err
}
