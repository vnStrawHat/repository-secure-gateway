// Package task runs background jobs stored in Postgres: cron tasks create
// jobs, workers claim and run them (spec 007).
package task

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
)

// Handler runs one job. It must return when ctx is cancelled.
type Handler func(ctx context.Context, j *Job) error

// Job is a claimed job handed to its Handler.
type Job struct {
	ID      int64
	Type    string
	TaskID  *int64 // nil for jobs created by Enqueue
	Payload json.RawMessage

	mu  sync.Mutex
	log strings.Builder
}

// Logf appends a line to the job log, written to job.log when the job ends.
func (j *Job) Logf(format string, args ...any) {
	j.mu.Lock()
	defer j.mu.Unlock()
	fmt.Fprintf(&j.log, format, args...)
	if !strings.HasSuffix(j.log.String(), "\n") {
		j.log.WriteByte('\n')
	}
}

func (j *Job) logText() string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.log.String()
}
