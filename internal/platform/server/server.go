// Package server builds the HTTP server: router, middleware chain and the
// operations endpoints. Feature routes are added by later milestones.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Check is one readiness probe, e.g. the DB ping.
type Check struct {
	Name string
	Fn   func(ctx context.Context) error
}

// Mux is where packages register routes (*http.ServeMux; tests record).
type Mux interface {
	Handle(pattern string, h http.Handler)
}

type Options struct {
	Log            *slog.Logger
	TrustedProxies []netip.Prefix
	Ready          []Check
	// Registry collects every rsg metric; nil creates a private one.
	Registry *prometheus.Registry
	// Mount adds the application routes.
	Mount func(*http.ServeMux)
}

// New returns the root handler with operations routes mounted.
func New(o Options) http.Handler {
	reg := o.Registry
	if reg == nil {
		reg = prometheus.NewRegistry()
	}
	reg.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { fmt.Fprintln(w, "ok") })
	mux.HandleFunc("GET /readyz", readyz(o.Ready))
	mux.Handle("GET /metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
	if o.Mount != nil {
		o.Mount(mux)
	}

	return Chain(mux,
		trustedProxyMW(o.TrustedProxies),
		requestIDMW,
		observeMW(o.Log, reg),
		recoverMW(o.Log), // inside observeMW, so a panic is logged and counted as 500
	)
}

func readyz(checks []Check) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		var failed []error
		for _, c := range checks {
			if err := c.Fn(ctx); err != nil {
				failed = append(failed, fmt.Errorf("%s: %w", c.Name, err))
			}
		}
		if err := errors.Join(failed...); err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintln(w, "ok")
	}
}

// HTTPServer wraps h with the timeouts from 002 §4.1: no WriteTimeout, so
// large downloads are never cut; handlers set their own deadlines.
func HTTPServer(addr string, h http.Handler, log *slog.Logger) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
}
