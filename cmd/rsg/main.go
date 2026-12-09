// Command rsg is the Repository Secure Gateway server.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"rsg/internal/platform/cluster"
	"rsg/internal/platform/config"
	"rsg/internal/platform/db"
	"rsg/internal/platform/server"
	"rsg/internal/platform/version"
	"rsg/internal/repository/format"
)

func main() {
	cfgPath := flag.String("config", "rsg.yaml", "path to the bootstrap config file")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println("rsg", version.String())
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, *cfgPath)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "rsg:", err)
		os.Exit(1)
	}
}

// run serves until ctx is cancelled, then drains for up to 30 s. With
// cluster.enabled it first serves as a standby, forwarding to the leader,
// until it holds the lease; then it starts like a single node (spec 054).
func run(ctx context.Context, cfgPath string) error {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return fmt.Errorf("config:\n%w", err)
	}
	log := newLogger(cfg.Log)
	log.Info("starting", "version", version.String())

	tmpDir, err := prepareDataDir(cfg.DataDir)
	if err != nil {
		return err
	}

	pool, err := db.Open(ctx, cfg.Database.DSN)
	if err != nil {
		return err
	}
	defer pool.Close()

	// The handler is swapped from the standby's to the leader's in place.
	var root atomic.Pointer[http.Handler]
	srv := server.HTTPServer(cfg.Listen, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		(*root.Load()).ServeHTTP(w, r)
	}), log)
	errc := make(chan error, 1)
	// A listener that fails while this replica is a standby ends the wait.
	sctx, listenFailed := context.WithCancelCause(ctx)
	defer listenFailed(nil)
	listen := func() {
		go func() {
			log.Info("listening", "addr", cfg.Listen, "tls", cfg.TLS.Cert != "")
			var err error
			if cfg.TLS.Cert != "" {
				err = srv.ListenAndServeTLS(cfg.TLS.Cert, cfg.TLS.Key)
			} else {
				err = srv.ListenAndServe()
			}
			if !errors.Is(err, http.ErrServerClosed) {
				listenFailed(err)
			}
			errc <- err
		}()
	}

	var lease *cluster.Lease
	// fail stops serving, then frees the lease for another replica.
	fail := func(err error) error {
		srv.Close()
		if lease != nil {
			lease.Release(context.WithoutCancel(ctx))
			lease.Close()
		}
		if cause := context.Cause(sctx); ctx.Err() == nil && errors.Is(err, context.Canceled) && cause != nil {
			return cause // the listener failed
		}
		if ctx.Err() != nil && errors.Is(err, context.Canceled) {
			log.Info("stopped")
			return nil
		}
		return err
	}
	if cfg.Cluster.Enabled {
		if lease, err = standby(sctx, cfg, log, pool, &root, listen); err != nil {
			return fail(err)
		}
	}

	if err := migrate(ctx, pool, log); err != nil {
		return fail(err)
	}
	svc, err := newServices(ctx, cfg, log, pool, tmpDir)
	if err != nil {
		return fail(err)
	}
	reg := prometheus.NewRegistry()
	reg.MustRegister(svc.content.Fetcher.Collectors()...)
	reg.MustRegister(format.Collectors()...)
	reg.MustRegister(cluster.Gauge(true))
	jobs, err := newJobs(ctx, svc, reg)
	if err != nil {
		return fail(err)
	}
	if lease != nil {
		takeOver(ctx, svc, log)
	}
	wctx, stopWork := context.WithCancel(ctx)
	defer stopWork()
	jobsDone := make(chan error, 1)
	go func() { jobsDone <- jobs.Run(wctx) }()
	go svc.notify.Run(wctx)

	h := server.New(server.Options{Log: log, TrustedProxies: cfg.TrustedProxies, Ready: svc.ready, Registry: reg, Mount: func(mux *http.ServeMux) {
		cluster.Mount(mux, true)
		svc.mount(mux)
	}})
	root.Store(&h)
	if lease == nil {
		listen()
	} else {
		log.Info("cluster: leading; serving")
	}

	var serveErr error
	select {
	case serveErr = <-errc:
	case <-ctx.Done():
	}
	log.Info("stopping")
	stopWork()
	drain, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := srv.Shutdown(drain); err != nil && !errors.Is(err, http.ErrServerClosed) && serveErr == nil {
		serveErr = err
	}
	if err := <-jobsDone; err != nil && serveErr == nil { // Run drains its own handlers after its ctx is cancelled
		serveErr = err
	}
	srv.Close() // requests still running after the drain timeout end here
	// Only now: no request or job of this replica runs any more.
	if lease != nil {
		if err := lease.Release(context.Background()); err != nil {
			log.Warn("cluster: releasing the lease", "err", err)
		}
		lease.Close()
	}
	if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
		return serveErr
	}
	log.Info("stopped")
	return nil
}
