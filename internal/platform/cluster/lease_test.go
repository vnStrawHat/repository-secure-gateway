package cluster

import (
	"context"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/platform/dbtest"
)

// replica is a lease on its own pool (as another process would have),
// with a short TTL and a lost hook that records instead of exiting.
type replica struct {
	*Lease
	pool *pgxpool.Pool
	lost atomic.Int64 // unix nanos of the first lost call
}

func newReplica(t *testing.T, dsn, name string) *replica {
	t.Helper()
	l, err := Open(context.Background(), dsn, slog.New(slog.NewTextHandler(io.Discard, nil)), name, "http://"+name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Close)
	r := &replica{Lease: l, pool: l.pool}
	// Short, yet a renewal has 1.2 s and the leader 8 s before it fences itself: the
	// test database is shared with every other package of a full run.
	r.ttl, r.poll = 12*time.Second, 100*time.Millisecond
	r.Lease.lost = func() { r.lost.CompareAndSwap(0, time.Now().UnixNano()) }
	return r
}

func TestLease(t *testing.T) {
	ctx := context.Background()
	base := dbtest.Pool(t)
	if err := Setup(ctx, base); err != nil {
		t.Fatal(err)
	}
	if err := Setup(ctx, base); err != nil { // idempotent
		t.Fatal(err)
	}
	dsn := base.Config().ConnString()
	a, b := newReplica(t, dsn, "a"), newReplica(t, dsn, "b")

	if err := a.Wait(ctx, true, func(string) {}); err != nil {
		t.Fatal(err)
	}
	a.Hold()

	// b follows a and cannot lead while a renews.
	var followed atomic.Value
	bLeads := make(chan time.Time, 1)
	go func() {
		if b.Wait(ctx, true, func(addr string) { followed.Store(addr) }) == nil {
			bLeads <- time.Now()
		}
	}()
	select {
	case <-bLeads:
		t.Fatal("b took a held lease")
	case <-time.After(a.ttl + a.ttl/2):
	}
	if followed.Load() != "http://a" || a.lost.Load() != 0 {
		t.Fatalf("followed %v, a lost %d", followed.Load(), a.lost.Load())
	}

	// Blips: the lease connections are dropped, then the table is locked for
	// a while (renewals time out and are retried): a keeps leading.
	if _, err := base.Exec(ctx, `SELECT pg_terminate_backend(pid) FROM pg_stat_activity
		WHERE application_name = 'rsg-lease' AND datname = current_database()`); err != nil {
		t.Fatal(err)
	}
	tx, err := base.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `LOCK TABLE cluster_leader IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	time.Sleep(a.ttl / 4)
	tx.Rollback(ctx)
	time.Sleep(a.ttl)
	if a.lost.Load() != 0 {
		t.Fatal("a blip fenced the leader")
	}

	// a loses the database: it fences itself before b can lead.
	a.pool.Close()
	var took time.Time
	select {
	case took = <-bLeads:
	case <-time.After(3 * a.ttl):
		t.Fatal("b never led")
	}
	lost := a.lost.Load()
	if lost == 0 || time.Unix(0, lost).After(took) {
		t.Fatalf("a fenced at %v, b led at %v", time.Unix(0, lost), took)
	}

	// b releases on shutdown: c leads at once, without waiting for expiry.
	b.Hold()
	c := newReplica(t, dsn, "c")
	if err := b.Release(ctx); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := c.Wait(ctx, true, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > c.ttl/2 {
		t.Fatalf("takeover after release took %v", d)
	}
	if b.lost.Load() != 0 {
		t.Fatal("a released lease called lost")
	}

	// A leader whose lease was taken over fences on its next renewal.
	c.Hold()
	if _, err := base.Exec(ctx, `UPDATE cluster_leader SET holder = 'intruder'`); err != nil {
		t.Fatal(err)
	}
	time.Sleep(c.ttl)
	if c.lost.Load() == 0 {
		t.Fatal("c kept leading after losing the lease")
	}
}
