package task

import (
	"context"
	"errors"
	"testing"
	"time"

	"rsg/internal/platform/dbtest"
	"rsg/internal/security/audit"
)

// TestUpdateAndCancel: schedules are editable, jobs can be cancelled (spec 034).
func TestUpdateAndCancel(t *testing.T) {
	pool := dbtest.Pool(t)
	r := newRunner(pool, 1)
	ctx := context.Background()
	e := audit.Entry{Actor: "test"}
	if err := r.EnsureTask(ctx, "gc", "blob-gc", "30 3 * * *", nil); err != nil {
		t.Fatal(err)
	}
	if err := UpdateTask(ctx, pool, "blob-gc", "not a cron", true, e); err == nil {
		t.Fatal("bad schedule accepted")
	}
	if err := UpdateTask(ctx, pool, "nope", "0 4 * * *", true, e); !errors.Is(err, ErrNoTask) {
		t.Fatalf("missing task: %v", err)
	}
	if err := UpdateTask(ctx, pool, "intel-sync:osv", "0 4 * * *", true, e); !errors.Is(err, ErrOwned) {
		t.Fatalf("intel task: %v", err)
	}
	if err := UpdateTask(ctx, pool, "blob-gc", "0 4 * * *", false, e); err != nil {
		t.Fatal(err)
	}
	if err := r.EnsureTask(ctx, "gc", "blob-gc", "30 3 * * *", nil); err != nil { // a restart keeps the edit
		t.Fatal(err)
	}
	if n := count(t, pool, `SELECT count(*) FROM task WHERE name = 'blob-gc' AND schedule = '0 4 * * *' AND NOT enabled`); n != 1 {
		t.Fatal("the edited schedule did not survive EnsureTask")
	}
	if n := count(t, pool, `SELECT count(*) FROM audit_log WHERE action = '' AND target_type = 'task'`); n != 1 {
		t.Fatalf("task audit rows: %d", n)
	}

	// A queued job is cancelled at once.
	queued, _ := r.Enqueue(ctx, "slow", nil)
	if err := CancelJob(ctx, pool, queued, e); err != nil {
		t.Fatal(err)
	}
	if err := CancelJob(ctx, pool, queued, e); !errors.Is(err, ErrFinished) {
		t.Fatalf("cancel twice: %v", err)
	}
	if err := CancelJob(ctx, pool, 999999, e); !errors.Is(err, ErrNoJob) {
		t.Fatalf("missing job: %v", err)
	}

	// A running job sees its context cancelled and ends cancelled, with its log.
	started := make(chan struct{})
	r.Register("slow", func(ctx context.Context, j *Job) error {
		j.Logf("working")
		close(started)
		<-ctx.Done()
		return ctx.Err()
	})
	start(t, r)
	running, _ := r.Enqueue(ctx, "slow", nil)
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("job did not start")
	}
	if err := CancelJob(ctx, pool, running, e); err != nil {
		t.Fatal(err)
	}
	if j := waitJob(t, pool, running); j.status != "cancelled" || j.log != "working\n" {
		t.Fatalf("running job: %s %q", j.status, j.log)
	}
	if j := waitJob(t, pool, queued); j.status != "cancelled" {
		t.Fatalf("queued job ran: %s", j.status)
	}
}
