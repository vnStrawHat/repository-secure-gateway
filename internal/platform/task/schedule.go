package task

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"rsg/internal/security/audit"
)

// ValidSchedule reports whether s is a 5-field cron schedule.
func ValidSchedule(s string) error {
	_, err := parser.Parse(s)
	return err
}

// SetSchedule changes a task's schedule and enabled flag. Features that own
// a task call it inside their own transaction.
func SetSchedule(ctx context.Context, q audit.Execer, name, schedule string, enabled bool) error {
	sched, err := parser.Parse(schedule)
	if err != nil {
		return fmt.Errorf("task %s: schedule %q: %w", name, schedule, err)
	}
	_, err = q.Exec(ctx, `UPDATE task SET schedule = $2, enabled = $3,
		next_run_at = CASE WHEN schedule = $2 THEN next_run_at ELSE $4 END WHERE name = $1`,
		name, schedule, enabled, sched.Next(time.Now()))
	return err
}

// Enqueue inserts a job to run as soon as a worker is free.
func Enqueue(ctx context.Context, q audit.Execer, jobType string, payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `INSERT INTO job (type, payload, status) VALUES ($1, $2, 'queued')`, jobType, b)
	return err
}
