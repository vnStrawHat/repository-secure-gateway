package api_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/api"
	"rsg/internal/platform/dbtest"
	"rsg/internal/platform/notify"
	"rsg/internal/platform/retention"
	"rsg/internal/repository/cleanup"
	"rsg/internal/repository/format"
	"rsg/internal/repository/format/docker"
	"rsg/internal/repository/format/maven"
	"rsg/internal/repository/format/raw"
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
)

const key = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="

type recorder struct{ patterns []string }

func (r *recorder) Handle(p string, _ http.Handler) { r.patterns = append(r.patterns, p) }

type env struct {
	t        *testing.T
	pool     *pgxpool.Pool
	url      string
	pw       string
	dir      string
	repos    *repo.Store
	ext      *external.Service
	mover    *move.Mover
	reg      *docker.Module
	findings *findings.Service
}

func setup(t *testing.T) (*env, func(m interface{ Handle(string, http.Handler) })) {
	t.Helper()
	ctx := context.Background()
	pool := dbtest.Pool(t)
	dir := t.TempDir()
	tmp := filepath.Join(dir, "tmp")
	os.MkdirAll(tmp, 0o750)
	box, _ := secret.New(key)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	blobs, err := blob.NewManager(ctx, pool, stores.Opener(box, tmp), filepath.Join(dir, "blobs"), tmp)
	if err != nil {
		t.Fatal(err)
	}
	authn := auth.New(pool, authz.NewStore(pool), log)
	if _, _, err := authn.EnsureInitialAdmin(ctx, "admin", "admin-password-123", dir); err != nil {
		t.Fatal(err)
	}
	ext := external.New(pool, box, authn.Bump, nil, nil)
	authn.SetExternal(ext)
	repos := repo.NewStore(pool, box)
	authn.AnonymousRepos = repos.AnonymousRepos
	assets := asset.NewStore(pool, blobs)
	mover := move.New(pool, blobs, repos)
	fetcher := upstream.NewFetcher(log, repos, assets, blobs, upstream.Outbound{})
	intl, err := intel.New(ctx, pool, log, fetcher.HTTPClient, tmp)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := policy.NewEngine(ctx, pool, intl, repos)
	if err != nil {
		t.Fatal(err)
	}
	content := &format.Services{Log: log, Pool: pool, Repos: repos, Assets: assets, Blobs: blobs, Fetcher: fetcher, Policy: engine}
	reg, err := docker.New(content, authn, []byte(key), filepath.Join(dir, "uploads"))
	if err != nil {
		t.Fatal(err)
	}
	self, _ := os.Executable() // the fake scanner: see TestMain
	scn, err := scanner.New(pool, log, self, filepath.Join(dir, "scanner"), tmp, fetcher.HTTPClient)
	if err != nil {
		t.Fatal(err)
	}
	reg.Scanner = scn
	fnd := findings.New(pool, log, intl, engine)
	fnd.SetImages(reg.TagFindings)
	reg.OnScanned = fnd.Refresh
	mount := func(m interface{ Handle(string, http.Handler) }) {
		authn.Routes(m)
		api.New(api.Deps{Log: log, Pool: pool, Box: box, Auth: authn, Blobs: blobs, Repos: repos, Fetcher: fetcher, Intel: intl, Policy: engine, Findings: fnd, Access: access.New(pool, authn.Bump), Cleanup: cleanup.New(pool), External: ext, Mover: mover, Maintain: maintain.New(pool, repos, content, map[string]format.Rebuilder{"maven": maven.Rebuild}, 5), Retention: retention.New(pool), Registry: reg, Scanner: scn, Notify: notify.New(pool, box, fetcher.HTTPClient, log), Keys: signing.New(pool, box)}).Routes(m)
		format.NewRouter(content, authn, maven.New(), raw.New()).Routes(m)
		reg.Routes(m)
	}
	mux := http.NewServeMux()
	mount(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	reg.ScanHost = strings.TrimPrefix(srv.URL, "http://")
	return &env{t: t, pool: pool, url: srv.URL, pw: "admin-password-123", dir: dir, repos: repos, ext: ext, mover: mover, reg: reg, findings: fnd}, mount
}

func (e *env) do(method, path, user, pw, body string) (int, map[string]any, http.Header) {
	e.t.Helper()
	req, _ := http.NewRequest(method, e.url+path, strings.NewReader(body))
	if user != "" {
		req.SetBasicAuth(user, pw)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	var out map[string]any
	if json.Unmarshal(b, &out) != nil && len(b) > 0 && b[0] == '[' {
		var list []any
		json.Unmarshal(b, &list)
		out = map[string]any{"list": list}
	}
	return res.StatusCode, out, res.Header
}

func (e *env) admin(method, path, body string) (int, map[string]any) {
	code, out, _ := e.do(method, path, "admin", e.pw, body)
	return code, out
}

func expect(t *testing.T, got, want int, what string, out map[string]any) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: status %d, want %d (%v)", what, got, want, out)
	}
}
