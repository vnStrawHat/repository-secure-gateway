package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"

	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/api"
	"rsg/internal/platform/config"
	"rsg/internal/platform/db"
	"rsg/internal/platform/notify"
	"rsg/internal/platform/retention"
	"rsg/internal/platform/server"
	"rsg/internal/repository/cleanup"
	"rsg/internal/repository/format"
	"rsg/internal/repository/format/apk"
	"rsg/internal/repository/format/apt"
	"rsg/internal/repository/format/docker"
	"rsg/internal/repository/format/goproxy"
	"rsg/internal/repository/format/helm"
	"rsg/internal/repository/format/maven"
	"rsg/internal/repository/format/npm"
	"rsg/internal/repository/format/pypi"
	"rsg/internal/repository/format/raw"
	"rsg/internal/repository/format/yum"
	"rsg/internal/repository/maintain"
	"rsg/internal/repository/move"
	"rsg/internal/repository/repo"
	"rsg/internal/repository/upstream"
	"rsg/internal/security/access"
	"rsg/internal/security/auth"
	"rsg/internal/security/authz"
	"rsg/internal/security/external"
	"rsg/internal/security/secret"
	"rsg/internal/security/signing"
	"rsg/internal/storage/asset"
	"rsg/internal/storage/blob"
	"rsg/internal/storage/blob/stores"
	"rsg/internal/supplychain/findings"
	"rsg/internal/supplychain/intel"
	"rsg/internal/supplychain/policy"
	"rsg/internal/supplychain/scanner"
	"rsg/web"
)

// services holds the long-lived components shared by the HTTP routes and the
// background jobs.
type services struct {
	log      *slog.Logger
	pool     *pgxpool.Pool
	box      *secret.Box
	blobs    *blob.Manager
	authn    *auth.Service
	repos    *repo.Store
	assets   *asset.Store
	fetcher  *upstream.Fetcher
	content  *format.Services // what format modules use
	docker   *docker.Module
	scanner  *scanner.Scanner
	intel    *intel.Service
	policy   *policy.Engine
	findings *findings.Service
	cleanup  *cleanup.Store
	notify   *notify.Service
	keys     *signing.Store
	external *external.Service
	mover    *move.Mover
	maintain *maintain.Service
	retain   *retention.Store
	ready    []server.Check // readiness checks for /readyz
}

// migrate applies pending migrations: only the process that runs the
// gateway (the only node, or the leader) does.
func migrate(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger) error {
	n, err := db.Migrate(ctx, pool)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	log.Info("database ready", "migrations_applied", n)
	return nil
}

// newServices opens the blob stores, collects the readiness checks and
// ensures the initial admin exists.
func newServices(ctx context.Context, cfg config.Config, log *slog.Logger, pool *pgxpool.Pool, tmpDir string) (*services, error) {
	box, err := secret.New(cfg.SecretKey)
	if err != nil {
		return nil, err
	}
	blobs, err := blob.NewManager(ctx, pool, stores.Opener(box, tmpDir), filepath.Join(filepath.Dir(tmpDir), "blobs"), tmpDir)
	if err != nil {
		return nil, err
	}
	ready := []server.Check{
		{Name: "db", Fn: func(ctx context.Context) error { return pool.Ping(ctx) }},
		{Name: "data_dir", Fn: func(context.Context) error { return writable(tmpDir) }},
	}
	for _, s := range blobs.All() {
		log.Info("blob store ready", "name", s.Name, "type", s.Type)
		ready = append(ready, server.Check{Name: "blobstore:" + s.Name, Fn: s.Store.Check})
	}

	authn := auth.New(pool, authz.NewStore(pool), log)
	created, pwFile, err := authn.EnsureInitialAdmin(ctx, cfg.InitialAdmin.Username, cfg.InitialAdmin.Password, filepath.Dir(tmpDir))
	if err != nil {
		return nil, fmt.Errorf("initial admin: %w", err)
	}
	if created {
		log.Warn("initial admin created", "username", cfg.InitialAdmin.Username, "password_file", pwFile)
	}
	// Breaker state lives in memory: a restart starts every circuit closed.
	if _, err := pool.Exec(ctx, `UPDATE repository SET status = 'active' WHERE status = 'circuit_open'`); err != nil {
		return nil, err
	}
	repos := repo.NewStore(pool, box)
	authn.AnonymousRepos = repos.AnonymousRepos
	keys := signing.New(pool, box)
	out, err := upstream.LoadOutbound(ctx, pool, box)
	if err != nil {
		return nil, fmt.Errorf("outbound settings: %w", err)
	}
	assets := asset.NewStore(pool, blobs)
	fetcher := upstream.NewFetcher(log, repos, assets, blobs, out)
	ext := external.New(pool, box, authn.Bump, func(ctx context.Context) (string, error) {
		o, err := upstream.LoadOutbound(ctx, pool, box) // read per connection: settings may change
		return o.CAPEM, err
	}, fetcher.HTTPClient)
	authn.SetExternal(ext)
	intl, err := intel.New(ctx, pool, log, fetcher.HTTPClient, tmpDir)
	if err != nil {
		return nil, fmt.Errorf("intel: %w", err)
	}
	engine, err := policy.NewEngine(ctx, pool, intl, repos)
	if err != nil {
		return nil, fmt.Errorf("policy: %w", err)
	}
	content := &format.Services{Log: log, Pool: pool, Repos: repos, Assets: assets, Blobs: blobs, Fetcher: fetcher, Policy: engine,
		Auth: authn, Advisories: intl.Advisories, SigningKey: keys.Private}
	reg, err := docker.New(content, authn, []byte(cfg.SecretKey), filepath.Join(filepath.Dir(tmpDir), "uploads", "docker"))
	if err != nil {
		return nil, fmt.Errorf("registry: %w", err)
	}
	scn, err := scanner.New(pool, log, cfg.Scanner.Trivy, filepath.Join(filepath.Dir(tmpDir), "scanner"), tmpDir, fetcher.HTTPClient)
	if err != nil {
		return nil, fmt.Errorf("scanner: %w", err)
	}
	reg.Scanner = scn
	reg.ScanHost, reg.ScanInsecure = scanAddress(cfg)
	fnd := findings.New(pool, log, intl, engine)
	fnd.SetImages(reg.TagFindings)
	fnd.SetScannerDB(scn.DBState)
	reg.OnScanned = fnd.Refresh
	return &services{log: log, pool: pool, box: box, blobs: blobs, authn: authn, repos: repos, assets: assets, fetcher: fetcher,
		content: content, docker: reg, intel: intl, policy: engine, findings: fnd, cleanup: newCleanup(pool, content), external: ext, mover: move.New(pool, blobs, repos), maintain: maintain.New(pool, repos, content, rebuilders, cfg.Maintenance.ContentCheckWorkers), retain: retention.New(pool), ready: ready, scanner: scn,
		notify: notify.New(pool, box, fetcher.HTTPClient, log), keys: keys}, nil
}

// scanAddress is where the image scanner reaches this gateway's registry:
// the listen address, on loopback when it listens on every interface; TLS
// or a non-loopback plain http address needs Trivy's --insecure.
func scanAddress(cfg config.Config) (string, bool) {
	host, port, err := net.SplitHostPort(cfg.Listen)
	if err != nil {
		return cfg.Listen, true
	}
	ip, perr := netip.ParseAddr(host)
	if host == "" || (perr == nil && ip.IsUnspecified()) {
		host, ip, perr = "127.0.0.1", netip.MustParseAddr("127.0.0.1"), nil
	}
	loopback := host == "localhost" || (perr == nil && ip.IsLoopback())
	return net.JoinHostPort(host, port), cfg.TLS.Cert != "" || !loopback
}

// mount adds every application route to mux.
func (s *services) mount(mux *http.ServeMux) {
	s.authn.Routes(mux)
	api.New(api.Deps{Log: s.log, Pool: s.pool, Box: s.box, Auth: s.authn, Blobs: s.blobs, Repos: s.repos, Fetcher: s.fetcher, Intel: s.intel, Policy: s.policy, Findings: s.findings,
		Access: access.New(s.pool, s.authn.Bump), Cleanup: s.cleanup, External: s.external, Mover: s.mover, Maintain: s.maintain, Retention: s.retain, Registry: s.docker, Scanner: s.scanner, Notify: s.notify, Keys: s.keys}).Routes(mux)
	s.docker.Routes(mux)
	format.NewRouter(s.content, s.authn, maven.New(), npm.New(), pypi.New(), goproxy.New(), raw.New(), helm.New(), apk.New(), apt.New(), yum.New()).Routes(mux)
	mux.Handle("/", s.authn.Middleware(false)(web.Handler()))
}

// rebuilders rebuild the indexes of a format's repositories (spec 050).
var rebuilders = map[string]format.Rebuilder{"maven": maven.Rebuild, "npm": npm.Rebuild, "pypi": pypi.Rebuild, "helm": helm.Rebuild, "apk": apk.Rebuild, "apt": apt.Rebuild, "yum": yum.Rebuild}

// newCleanup is the cleanup store with the hosted index rewriters (spec 034).
func newCleanup(pool *pgxpool.Pool, svc *format.Services) *cleanup.Store {
	c := cleanup.New(pool)
	c.Reindex = map[string]func(context.Context, string, cleanup.Removed) error{}
	for f, re := range map[string]format.Reindexer{"maven": maven.Reindex, "npm": npm.Reindex, "pypi": pypi.Reindex, "docker": docker.Release, "helm": helm.Reindex, "apk": apk.Reindex, "apt": apt.Reindex, "yum": yum.Reindex} {
		c.Reindex[f] = func(ctx context.Context, repository string, removed cleanup.Removed) error {
			return re(ctx, svc, repository, removed)
		}
	}
	return c
}
