package task

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/platform/dbtest"
)

func newRunner(pool *pgxpool.Pool, workers int) *Runner {
	r := New(pool, slog.New(slog.NewTextHandler(io.Discard, nil)), workers, nil)
	r.tick, r.poll, r.drain = 20*time.Millisecond, 10*time.Millisecond, 5*time.Second
	return r
}

// start runs r until the test ends and returns a stop func that waits for Run.
func start(t *testing.T, r *Runner) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()
	stop = sync.OnceFunc(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Run: %v", err)
		}
	})
	t.Cleanup(stop)
	return stop
}

type jobRow struct {
	status string
	err    *string
	log    string
}

// waitJob polls until job id is finished.
func waitJob(t *testing.T, pool *pgxpool.Pool, id int64) jobRow {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var j jobRow
		if err := pool.QueryRow(context.Background(), `SELECT status, error, log FROM job WHERE id = $1`, id).
			Scan(&j.status, &j.err, &j.log); err != nil {
			t.Fatal(err)
		}
		if j.status == "succeeded" || j.status == "failed" || j.status == "cancelled" {
			return j
		}
		if time.Now().After(deadline) {
			t.Fatalf("job %d still %s", id, j.status)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func count(t *testing.T, pool *pgxpool.Pool, q string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestEnsureTask(t *testing.T) {
	pool := dbtest.Pool(t)
	r := newRunner(pool, 1)
	ctx := context.Background()

	if err := r.EnsureTask(ctx, "gc", "blob-gc", "not a cron", nil); err == nil {
		t.Fatal("bad schedule accepted")
	}
	if err := r.EnsureTask(ctx, "gc", "blob-gc", "30 3 * * *", nil); err != nil {
		t.Fatal(err)
	}
	pool.Exec(ctx, `UPDATE task SET enabled = false`)
	if err := r.EnsureTask(ctx, "gc2", "blob-gc", "0 4 * * *", []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	var typ, sched, cfg string
	var enabled bool
	var next *time.Time
	if err := pool.QueryRow(ctx, `SELECT type, schedule, config::text, enabled, next_run_at FROM task WHERE name = 'blob-gc'`).
		Scan(&typ, &sched, &cfg, &enabled, &next); err != nil {
		t.Fatal(err)
	}
	// The schedule and enabled of an existing task are the administrator's (spec 034).
	if typ != "gc2" || sched != "30 3 * * *" || cfg != `{"a": 1}` || enabled || next == nil || next.Minute() != 30 {
		t.Fatalf("got %s %q %s enabled=%v next=%v", typ, sched, cfg, enabled, next)
	}
	if n := count(t, pool, `SELECT count(*) FROM task WHERE type NOT LIKE 'intel-%' AND type <> 'scanner-db-sync'`); n != 1 {
		t.Fatalf("%d tasks", n)
	}
}

func TestScheduler(t *testing.T) {
	pool := dbtest.Pool(t)
	r := newRunner(pool, 1)
	ran := make(chan struct{}, 10)
	r.Register("gc", func(ctx context.Context, j *Job) error { ran <- struct{}{}; return nil })
	ctx := context.Background()
	if err := r.EnsureTask(ctx, "gc", "due", "0 0 1 1 *", nil); err != nil {
		t.Fatal(err)
	}
	if err := r.EnsureTask(ctx, "gc", "off", "0 0 1 1 *", nil); err != nil {
		t.Fatal(err)
	}
	pool.Exec(ctx, `UPDATE task SET next_run_at = NULL`)
	pool.Exec(ctx, `UPDATE task SET enabled = false WHERE name = 'off'`)

	start(t, r)
	<-ran
	time.Sleep(100 * time.Millisecond) // several more scheduler ticks
	if n := count(t, pool, `SELECT count(*) FROM job j JOIN task t ON t.id = j.task_id WHERE t.name = 'due'`); n != 1 {
		t.Fatalf("due task created %d jobs", n)
	}
	if n := count(t, pool, `SELECT count(*) FROM job j JOIN task t ON t.id = j.task_id WHERE t.name = 'off'`); n != 0 {
		t.Fatalf("disabled task created %d jobs", n)
	}
	if n := count(t, pool, `SELECT count(*) FROM task WHERE name = 'due' AND next_run_at > now()`); n != 1 {
		t.Fatal("next_run_at not advanced")
	}
}

func TestJobResults(t *testing.T) {
	pool := dbtest.Pool(t)
	r := newRunner(pool, 1) // one worker: the job after the panic proves it survived
	r.Register("ok", func(ctx context.Context, j *Job) error {
		j.Logf("payload %s", j.Payload)
		return nil
	})
	r.Register("fail", func(ctx context.Context, j *Job) error { j.Logf("trying"); return errors.New("boom") })
	r.Register("panic", func(ctx context.Context, j *Job) error { panic("kaput") })
	ctx := context.Background()
	enqueue := func(typ string, payload any) int64 {
		id, err := r.Enqueue(ctx, typ, payload)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	panicID := enqueue("panic", nil)
	failID := enqueue("fail", nil)
	unknownID := enqueue("nope", nil)
	okID := enqueue("ok", map[string]int{"n": 7})
	start(t, r)

	if j := waitJob(t, pool, panicID); j.status != "failed" || j.err == nil || !strings.Contains(*j.err, "kaput") {
		t.Errorf("panic job: %+v", j)
	}
	if j := waitJob(t, pool, failID); j.status != "failed" || j.err == nil || *j.err != "boom" || j.log != "trying\n" {
		t.Errorf("fail job: %+v", j)
	}
	if j := waitJob(t, pool, unknownID); j.status != "failed" || j.err == nil || !strings.Contains(*j.err, "no handler") {
		t.Errorf("unknown job: %+v", j)
	}
	if j := waitJob(t, pool, okID); j.status != "succeeded" || j.err != nil || j.log != "payload {\"n\": 7}\n" {
		t.Errorf("ok job: %+v", j)
	}

	// Q is looked for in the type and the error, ignoring case; a job id matches; "%" is text, not a pattern.
	for q, want := range map[string][]int64{"BOOM": {failID}, " kaput ": {panicID}, "nope": {unknownID}, "%": nil} {
		got, err := Jobs(ctx, pool, JobFilter{Q: q})
		if err != nil {
			t.Fatal(err)
		}
		ids := []int64{}
		for _, j := range got {
			ids = append(ids, j.ID)
		}
		if !slices.Equal(ids, append([]int64{}, want...)) {
			t.Errorf("Jobs(Q=%q) = %v, want %v", q, ids, want)
		}
	}
	got, err := Jobs(ctx, pool, JobFilter{Q: strconv.FormatInt(okID, 10)})
	if err != nil || !slices.ContainsFunc(got, func(j JobInfo) bool { return j.ID == okID }) {
		t.Errorf("Jobs by id: %v, %v", got, err)
	}
}

func TestConcurrentClaim(t *testing.T) {
	pool := dbtest.Pool(t)
	const runners, workers, jobs = 3, 4, 200
	var mu sync.Mutex
	runs := map[int64]int{}
	for range runners {
		r := newRunner(pool, workers)
		r.Register("x", func(ctx context.Context, j *Job) error {
			mu.Lock()
			runs[j.ID]++
			mu.Unlock()
			return nil
		})
		start(t, r)
	}
	r := newRunner(pool, 1)
	var ids []int64
	for range jobs {
		id, err := r.Enqueue(context.Background(), "x", nil)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	for _, id := range ids {
		if j := waitJob(t, pool, id); j.status != "succeeded" {
			t.Fatalf("job %d: %+v", id, j)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	for _, id := range ids {
		if runs[id] != 1 {
			t.Errorf("job %d ran %d times", id, runs[id])
		}
	}
}

func TestInterruptedAndShutdown(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	var stale int64
	if err := pool.QueryRow(ctx, `INSERT INTO job (type, status, started_at) VALUES ('x', 'running', now()) RETURNING id`).
		Scan(&stale); err != nil {
		t.Fatal(err)
	}

	r := newRunner(pool, 1)
	running := make(chan struct{})
	r.Register("block", func(ctx context.Context, j *Job) error {
		close(running)
		<-ctx.Done()
		return ctx.Err()
	})
	id, err := r.Enqueue(ctx, "block", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	stop := start(t, r)

	if j := waitJob(t, pool, stale); j.status != "failed" || j.err == nil || *j.err != "interrupted" {
		t.Errorf("stale job: %+v", j)
	}
	<-running
	t0 := time.Now()
	stop()
	if d := time.Since(t0); d > 2*time.Second {
		t.Errorf("Run took %v to return", d)
	}
	if j := waitJob(t, pool, id); j.status != "failed" || j.err == nil || *j.err != context.Canceled.Error() {
		t.Errorf("blocked job: %+v", j)
	}
}
