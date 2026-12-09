package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync/atomic"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"

	"rsg/internal/platform/cluster"
	"rsg/internal/platform/config"
	"rsg/internal/platform/db"
	"rsg/internal/platform/server"
	"rsg/internal/platform/task"
	"rsg/internal/security/audit"
)

// standby serves as a standby, forwarding every request to the leader,
// until this replica holds the lease (spec 054). A binary older than the
// database schema never leads: it keeps forwarding until ctx ends.
func standby(ctx context.Context, cfg config.Config, log *slog.Logger, pool *pgxpool.Pool, root *atomic.Pointer[http.Handler], listen func()) (*cluster.Lease, error) {
	if err := cluster.Setup(ctx, pool); err != nil {
		return nil, err
	}
	fwd := cluster.NewForwarder(log)
	reg := prometheus.NewRegistry()
	reg.MustRegister(cluster.Gauge(false))
	h := server.New(server.Options{Log: log, TrustedProxies: cfg.TrustedProxies, Registry: reg,
		Ready: []server.Check{{Name: "leader", Fn: func(context.Context) error {
			if !fwd.Known() {
				return errors.New("no leader known")
			}
			return nil
		}}},
		Mount: func(mux *http.ServeMux) {
			cluster.Mount(mux, false)
			mux.Handle("/", fwd)
		}})
	root.Store(&h)
	listen()

	lease, err := cluster.Open(ctx, cfg.Database.DSN, log, cfg.Cluster.NodeName, cfg.Cluster.AdvertiseURL)
	if err != nil {
		return nil, err
	}
	log.Info("cluster: standby; waiting for the lease", "holder", lease.Holder)
	if err := lease.Wait(ctx, true, fwd.SetTarget); err != nil {
		lease.Close()
		return nil, err
	}
	fwd.SetTarget("") // taking over: 503 until this replica serves
	lease.Hold()
	ahead, err := db.SchemaAhead(ctx, pool)
	if err != nil {
		return lease, err
	}
	if ahead {
		log.Error("cluster: the database schema is newer than this binary; staying a standby until this replica is replaced")
		defer lease.Close()
		if err := lease.Release(context.WithoutCancel(ctx)); err != nil {
			return nil, err
		}
		return nil, lease.Wait(ctx, false, fwd.SetTarget)
	}
	return lease, nil
}

// takeOver catches up what lives on the previous leader's disk: the
// scanner databases are downloaded at once when this node lacks them.
func takeOver(ctx context.Context, s *services, log *slog.Logger) {
	stale, err := s.scanner.Stale(ctx)
	if err != nil || !stale {
		return
	}
	if _, err := task.RunNow(ctx, s.pool, "scanner-db-sync", audit.Entry{Actor: "system", Action: "task.run"}); err != nil && !errors.Is(err, task.ErrRunning) {
		log.Warn("cluster: queueing scanner-db-sync", "err", err)
	} else {
		log.Info("cluster: scanner databases missing on this node; scanner-db-sync queued")
	}
}
