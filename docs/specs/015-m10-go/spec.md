# 015: M10 Go

Status: Done · Updated: 2026-12-10

## Context

Tenth milestone of [005](../005-implementation-plan/spec.md); fourth format module (002 §3.1). Go repositories are proxy or group only (002: go cannot be hosted).

## Goals / Non-goals

Goals:
- Module proxy protocol: `@v/list`, `@v/<v>.info`, `@v/<v>.mod`, `@v/<v>.zip`, `@latest`, for proxy and group repositories.
- Checksum database pass-through: `/sumdb/<name>/...` forwarded to the upstream proxy and cached, so `GOSUMDB` verification works without direct internet access.
- Policy: `Check` on `.zip`; `Filter` on `@v/list`; `@latest` never answers a blocked version.

Non-goals: hosted Go repositories, `GOPRIVATE`/VCS fetching (the gateway never runs `git`), `GONOSUMDB` management, the `@v/<v>.info` of pseudo-versions not known upstream.

## Design

### Paths (inside the repo, module paths case-encoded as on the wire: `!x` = `X`)

| Path | Kind (cache TTL) | Policy |
|---|---|---|
| `/<module>/@v/list` | metadata | versions filtered |
| `/<module>/@latest` | metadata | blocked → highest allowed from the filtered list, else 404 |
| `/<module>/@v/<v>.info`, `.mod` | artifact | none (needed for module graph resolution) |
| `/<module>/@v/<v>.zip` | artifact | `Check` → 403 |
| `/sumdb/<name>/supported`, `/sumdb/<name>/latest`, `/sumdb/<name>/tile/.../*.p/*` (partial tiles) | metadata | none |
| `/sumdb/<name>/lookup/...`, other `/sumdb/<name>/tile/...` | artifact | none |

Module paths are fetched from `<proxy URL><path>` unchanged. Public module proxies do not serve `/sumdb/`, so checksum databases on an allowlist (`sum.golang.org`, `sum.golang.google.cn`) are fetched directly from `https://<name>/...` through the outbound proxy, and the gateway answers their `supported` itself; any other name goes to `<proxy URL>/sumdb/...`. The allowlist exists because the name comes from the client (no request forgery to arbitrary hosts). The component coordinate is `Name` = decoded module path, `Version`.

### Group

- `@v/list`: union of the members' filtered lists, sorted by `CompareSemver`.
- `.info`, `.mod`, `.zip`, `/sumdb/...`: first member that has it.
- `@latest`: the highest allowed version of the merged list (releases before prereleases) with its `.info` from the first member that has it; when the merged list is empty, the first member's `@latest` that is allowed.

### Errors

Not found → 404 (the go command then tries the next `GOPROXY` entry). Upstream down → 502.

## Tasks

- [x] Spec
- [x] module (path parsing, proxy, group, sumdb) + tests
- [x] wiring; client check with `go mod download`; 002/005 updates, Handoff

## Verification

1. `scripts/test.sh -count=1` passes.
2. With `rsg` running: `go-proxy` (public module proxy through the outbound proxy) and `go-public` (group). In `.tmp/gomod/` with a fresh `GOMODCACHE` in `.tmp/`: `GOPROXY=http://admin:<token>@127.0.0.1:8080/repo/go-public/`, `GOSUMDB` at its default, `GOFLAGS=-mod=mod`; `go mod download -x` of a module with a few dependencies succeeds and the checksum database is reached through the gateway.

## Handoff

- Done. `scripts/test.sh` passes. Client check: `go mod download -x all` of a module requiring `github.com/google/uuid`, `golang.org/x/text`, `github.com/BurntSushi/toml` with a fresh `GOMODCACHE` and default `GOSUMDB`: 90 requests, all through `go-public` (12 sumdb lookups, 40 tiles), none direct; `go.sum` written.
- The go command refuses to send credentials over plain `http` ("refusing to pass credentials to insecure URL"); the local check enabled anonymous read for the run and disabled it afterwards. Deployments serve HTTPS, where `GOPROXY=https://user:token@host/repo/<name>/` works.
- Only the module `.zip` is a component file (download log, policy); `ServeAsset` now logs downloads only for assets linked to a component.
- The download log is written after the response: `TestProxy` waits for its three rows (one zip per repository and the cached one) before it counts them. Waiting for two, it failed once in CI.
- Next: M11 (Docker), spec 016.
