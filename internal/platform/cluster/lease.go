// Package cluster runs several replicas on one database with one leader at
// a time (spec 054). The leader holds a lease row timed by the database
// clock and renews it; when it cannot renew in time it exits before the
// lease can expire, so a standby never leads while it still works.
package cluster

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// TTL is how long a lease lasts without renewal.
	TTL = 15 * time.Second
	// PollEvery is how often a standby tries to take the lease.
	PollEvery = 2 * time.Second
)

// Lease is this replica's claim on leadership.
type Lease struct {
	pool *pgxpool.Pool
	log  *slog.Logger
	// Holder is the node name plus a per-process suffix: two replicas
	// misconfigured with the same name still never share the lease.
	Holder string
	addr   string
	ttl    time.Duration
	poll   time.Duration
	lost   func() // leadership may be lost: default exits the process
	epoch  int64
	start  time.Time // when the last successful acquire or renewal began
	stop   chan struct{}
	done   chan struct{}
}

// Open returns the lease of a replica reachable at addr (its advertise
// URL). It has its own two connections, so renewals never queue behind
// request or job traffic; Close releases them.
func Open(ctx context.Context, dsn string, log *slog.Logger, node, addr string) (*Lease, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns, cfg.MinConns = 2, 1
	cfg.ConnConfig.RuntimeParams["application_name"] = "rsg-lease"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	l := &Lease{pool: pool, log: log, Holder: node + "/" + rand.Text()[:8], addr: addr, ttl: TTL, poll: PollEvery}
	l.lost = func() {
		log.Error("cluster: lease not renewed in time; exiting so another replica can lead", "holder", l.Holder)
		os.Exit(1)
	}
	return l, nil
}

// Close releases the lease's connections.
func (l *Lease) Close() { l.pool.Close() }

// Setup creates the lease table. It lives outside the migrations: the
// lease decides who runs them.
func Setup(ctx context.Context, pool *pgxpool.Pool) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(54054054)`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS cluster_leader (
			id int PRIMARY KEY CHECK (id = 1),
			holder text NOT NULL DEFAULT '',
			address text NOT NULL DEFAULT '',
			epoch bigint NOT NULL DEFAULT 0,
			expires_at timestamptz NOT NULL DEFAULT '-infinity');
			INSERT INTO cluster_leader (id) VALUES (1) ON CONFLICT DO NOTHING`)
		return err
	})
}

// tryAcquire takes the lease when it is free or expired.
func (l *Lease) tryAcquire(ctx context.Context) (bool, error) {
	start := time.Now()
	err := l.pool.QueryRow(ctx, `UPDATE cluster_leader SET holder = $1, address = $2, epoch = epoch + 1,
		expires_at = now() + make_interval(secs => $3) WHERE id = 1 AND expires_at < now() RETURNING epoch`,
		l.Holder, l.addr, l.ttl.Seconds()).Scan(&l.epoch)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	l.start = start
	return true, nil
}

// leader returns the current leader's address, "" when none holds the lease.
func (l *Lease) leader(ctx context.Context) (string, error) {
	var addr string
	err := l.pool.QueryRow(ctx, `SELECT address FROM cluster_leader WHERE id = 1 AND expires_at > now()`).Scan(&addr)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return addr, err
}

// Wait polls until this replica holds the lease, reporting the current
// leader's address to follow on every poll. With lead false it only follows,
// until ctx ends. Call Hold right after it returns nil.
func (l *Lease) Wait(ctx context.Context, lead bool, follow func(addr string)) error {
	for {
		if lead {
			ok, err := l.tryAcquire(ctx)
			if ok {
				l.log.Info("cluster: lease acquired; leading", "holder", l.Holder, "epoch", l.epoch)
				return nil
			}
			if err != nil && ctx.Err() == nil {
				l.log.Warn("cluster: taking the lease", "err", err)
			}
		}
		if addr, err := l.leader(ctx); err == nil {
			follow(addr)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(l.poll):
		}
	}
}

// Hold renews the lease every TTL/3 until Release; a failed renewal is
// retried every TTL/30, each attempt bounded by TTL/10, so one blip costs
// nothing. If no renewal succeeds within 2/3 TTL of the last one's start, or
// the lease was taken, lost runs: by then the lease is still valid, so
// nobody else leads yet.
func (l *Lease) Hold() {
	l.stop, l.done = make(chan struct{}), make(chan struct{})
	fenceAfter := l.ttl * 2 / 3
	fence := time.AfterFunc(time.Until(l.start.Add(fenceAfter)), l.lost)
	go func() {
		defer close(l.done)
		wait := l.ttl / 3
		for {
			select {
			case <-l.stop:
				fence.Stop()
				return
			case <-time.After(wait):
			}
			start := time.Now()
			ctx, cancel := context.WithTimeout(context.Background(), l.ttl/10)
			tag, err := l.pool.Exec(ctx, `UPDATE cluster_leader SET expires_at = now() + make_interval(secs => $3)
				WHERE id = 1 AND holder = $1 AND epoch = $2`, l.Holder, l.epoch, l.ttl.Seconds())
			cancel()
			switch {
			case err != nil:
				l.log.Warn("cluster: renewing the lease; retrying", "err", err)
				wait = l.ttl / 30
			case tag.RowsAffected() == 0:
				fence.Stop()
				l.lost()
				return
			default:
				fence.Reset(time.Until(start.Add(fenceAfter)))
				wait = l.ttl / 3
			}
		}
	}()
}

// Release stops renewing and frees the lease for a standby at once. Call it
// only after this replica stopped serving and running jobs.
func (l *Lease) Release(ctx context.Context) error {
	if l.stop != nil {
		close(l.stop)
		<-l.done
		l.stop = nil
	}
	_, err := l.pool.Exec(ctx, `UPDATE cluster_leader SET expires_at = '-infinity' WHERE id = 1 AND holder = $1 AND epoch = $2`, l.Holder, l.epoch)
	if err == nil {
		l.log.Info("cluster: lease released", "holder", l.Holder)
	}
	return err
}
