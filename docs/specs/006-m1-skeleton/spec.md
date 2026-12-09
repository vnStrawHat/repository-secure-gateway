# 006: M1 Skeleton

Status: Done · Updated: 2026-12-02

## Context

First milestone of [005](../005-implementation-plan/spec.md). Builds the empty, runnable `rsg` binary that every later milestone plugs into. Architecture: [002](../002-architecture/spec.md) §2 (layout), §4.1 (router and middleware), §12 (config, data_dir, observability).

## Goals / Non-goals

Goals:
- `rsg` starts from a config file, connects to Postgres, applies migrations, serves `/healthz`, `/readyz`, `/metrics`, shuts down cleanly.
- The project is a git repository with the leak check in place.

Non-goals: blob stores, auth, repositories, formats, UI (later milestones). No tables beyond what migrations need to prove they run.

## Design

### Files

| Path | Content |
|---|---|
| `go.mod` | `module rsg`, `go 1.27.1` |
| `cmd/rsg/main.go` | flags `-config` (default `rsg.yaml`); `run(ctx, path)`: load config → prepare `data_dir` → open DB → migrate → serve until ctx is cancelled (SIGINT/SIGTERM in `main`) → 30 s drain. `main_test.go` runs it end to end |
| `internal/platform/config/` | load YAML, apply env overrides, validate; one error message lists every invalid field |
| `internal/platform/server/` | `chain`, middleware (`recoverer`, `requestID`, `accessLog`, `metrics`, `trustedProxy`), mux with operations routes, `http.Server` with `ReadHeaderTimeout` and `IdleTimeout` only (002 §4.1) |
| `internal/platform/db/` | pgx pool, `Migrate(ctx)` running embedded goose migrations from `internal/platform/db/migrations/*.sql` |
| `internal/platform/db/migrations/00001_setting.sql` | `setting(key TEXT PRIMARY KEY, value JSONB NOT NULL, updated_at TIMESTAMPTZ NOT NULL DEFAULT now())` |
| `rsg.example.yaml` | documented example config (tracked) |
| `scripts/run.sh` + `.cmd` | builds `.cache/bin/rsg` and runs it with `rsg.dev.yaml` (created from the example on first run, listening on `127.0.0.1:8080`: a fixed binary on loopback keeps the Windows firewall quiet) |
| `scripts/test.sh` + `.cmd` | `go vet ./...` then `go test ./...` |
| `.gitignore` | add `rsg.dev.yaml` |

### Config

| Key | Env override | Default | Notes |
|---|---|---|---|
| `listen` | `RSG_LISTEN`; `RSG_HOST`, `RSG_PORT` replace one part | `127.0.0.1:8080` | [045](../045-listen-and-listing/spec.md) |
| `tls.cert`, `tls.key` | `RSG_TLS_CERT`, `RSG_TLS_KEY` | empty = plain HTTP | both or neither |
| `trusted_proxies` | `RSG_TRUSTED_PROXIES` (comma list) | empty | CIDRs; `X-Forwarded-*` read only from these |
| `database.dsn` | `RSG_DATABASE_DSN` | required | dev: the `RSG_TEST_PG_DSN` value |
| `data_dir` | `RSG_DATA_DIR` | `./data` | creates `tmp/`, `uploads/`, `blobs/` |
| `secret_key` | `RSG_SECRET_KEY` | required | 32 bytes, base64; used from M3 |
| `log.format` | `RSG_LOG_FORMAT` | `json` | `json` or `text` |
| `log.level` | `RSG_LOG_LEVEL` | `info` | |

Startup sets `TMPDIR`, `TMP`, `TEMP` to `<data_dir>/tmp` (002 §12.1).

### Operations endpoints

| Route | Response |
|---|---|
| `GET /healthz` | `200 ok` while the process runs |
| `GET /readyz` | `200` when the DB ping (2 s timeout) succeeds and `data_dir/tmp` is writable, else `503` with the failing check name; blob store checks join in M2 |
| `GET /metrics` | Prometheus: `rsg_http_requests_total{route,method,code}`, `rsg_http_request_duration_seconds{route,method}`, Go runtime and process collectors |

`route` is the matched mux pattern (`r.Pattern`), never the raw path, to keep label cardinality bounded.

### Libraries added

`jackc/pgx/v5`, `pressly/goose/v3`, `prometheus/client_golang`, `go.yaml.in/yaml/v3` (YAML parsing; add to 002 §13).

## Tasks

- [x] `git init`, first commit of the existing docs and scripts after `check-leaks`
- [x] `go.mod`, layout, config package with tests (defaults, env override, validation)
- [x] server: chain + middleware with tests (`trustedProxy` honours only trusted CIDRs; `recoverer` returns 500 and logs)
- [x] db: pool, embedded migrations, integration test (migrate twice is a no-op)
- [x] operations endpoints, metrics
- [x] `cmd/rsg` wiring, graceful shutdown
- [x] scripts `run`, `test` + `.cmd`; `rsg.example.yaml`
- [x] update 002 §13 (yaml library) and this spec's Handoff

## Verification

```bash
scripts/dev-services.sh up
scripts/test.sh                                  # vet clean, all tests pass
scripts/run.sh &                                 # starts, logs "listening" with the address
curl -s --noproxy "*" -o /dev/null -w '%{http_code}\n' localhost:8080/healthz   # 200
curl -s --noproxy "*" -o /dev/null -w '%{http_code}\n' localhost:8080/readyz    # 200
curl -s --noproxy "*" localhost:8080/metrics | grep -c rsg_http_requests_total  # >= 1
scripts/dev-services.sh down
curl -s --noproxy "*" localhost:8080/readyz                    # 503, names the db check
# graceful stop: covered by cmd/rsg TestRunServesAndStopsCleanly (cancel = SIGINT)
ls data/tmp                                      # exists; nothing written outside the project
scripts/check-leaks.sh                           # OK
```

## Handoff

- Done on branch `m1-skeleton`: `go vet` clean, all tests pass (config, middleware, migrations, end-to-end run), manual verification passed.
- Gotcha: the dev machine has `HTTP_PROXY` set, so `curl` to localhost must use `--noproxy "*"` (quoted) or it goes through the corporate proxy and returns 502.
- `go mod tidy` lists `modernc.org/sqlite` in `go.sum`: it comes only from goose's tests; `go list -deps ./cmd/rsg` has no modernc package.
- Next: M2 (blob stores and jobs), new spec per 005.
