# 003: Dev environment & project conventions

Status: Done · Updated: 2026-12-09

## Context

- Dev machine: Windows 11 with Git for Windows (bash + coreutils). **No PowerShell.**
- Go 1.27 runs natively on Windows. Containers run with **wslc** (WSL Container CLI, Docker-like CLI, no Docker Engine API).
- All dependencies come through the company's internal repository manager. **Its hostname is confidential and must never be committed.**
- Every file the project produces (temp, caches, data) must stay inside the project directory.

## Goals / Non-goals

Goals:
- Same environment for Claude Code sessions, Git Bash and `cmd`, from one source of values.
- One command to start or stop dev services (Postgres, S3, LDAP, OIDC/SAML IdP).
- Docs layout and spec-first workflow ([docs/README.md](../../README.md)), project rules in `CLAUDE.md`.

Non-goals: CI pipeline; Linux/macOS dev (the scripts are plain bash and should work there, but this is not tested).

## Design

### Layout

```
CLAUDE.md                     agent rules (short; points to docs/)
README.md                     the project's front page: logo, use cases, how to run (spec 073)
LICENSE, NOTICE               Apache License 2.0 (spec 072)
.claude/settings.json         SessionStart hook -> .claude/hooks/session-env.sh
.claude/hooks/session-env.sh  exports the project env into $CLAUDE_ENV_FILE
.gitattributes                LF everywhere (gofmt, bash), CRLF only for *.cmd
.github/workflows/            CI on every pull request and push to main, but for documents; the Release workflow (spec 072)
docs/                         all documentation (README, one folder per spec, INSTALL.md, CHANGELOG.md, SECURITY.md, assets/)
scripts/
  lib/env.sh                  sourced by every script and the hook; single source of env values
  lib/licenses.js             the licence files of the Go modules and the npm packages, for notices.sh
  lib/changelog.awk           a release's section of the changelog from its commits, for bump.sh
  env.local.sh                gitignored: internal repo endpoints
  env.local.example.sh        template for env.local.sh
  forbidden.local.txt         gitignored: regexes that must never appear in tracked files
  check-leaks.sh / .cmd       grep tracked files for forbidden.local.txt patterns (run before every commit)
  check-commits.sh / .cmd     check the subjects of a range of commits (default main..HEAD) against "Commit messages"
  dev.sh / .cmd               run any command with the project env:  scripts\dev.cmd go test ./...
  dev-services.sh / .cmd      up | wait | down | status | reset  (Postgres, SeaweedFS, LDAP, IdP as containers)
  image.sh / .cmd             container image via wslc build (spec 029): [tag] [version], default rsg:dev and dev
  release.sh / .cmd           check, test, build and scan a release into .cache/release/<version>/ (spec 072)
  notices.sh / .cmd           the third-party notices of a build (spec 072)
  bump.sh / .cmd              patch | minor | major: the next version into the chart, the compose file and the changelog (spec 072)
  perf.sh / .cmd              performance scenarios (spec 033): -run P3, -perf.scale=0.25, -perf.soak=10m; report in .tmp/perf/
  e2e.sh / .cmd               use-case tests with real clients (spec 032): -run X, -short, -v
                              env: E2E_KEEP=1 keeps .tmp/e2e/<db>/, E2E_TRIVY=<trivy>, E2E_PG_CONTAINER=rsg-postgres, E2E_LARGE_MB=<n>
  ldap-seed.ldif, idp-realm.json  test directory and IdP realm for dev-services
deploy/helm/rsg/              Helm chart (spec 029); lint with .cache/bin/helm
Dockerfile, .dockerignore     runtime image from the prebuilt binary in .cache/image/
docker-compose.yml            the released image and a PostgreSQL, to try the gateway (spec 075)
.tmp/                         all temp files; dev-services data in .tmp/dev-services/
.cache/go/ .cache/npm/ .cache/lint/
data/                         rsg data_dir when running locally
```

### How each consumer gets the env

| Consumer | Mechanism |
|---|---|
| Claude Code (Bash tool) | `SessionStart` hook (all sources: startup, resume, clear, compact) runs `.claude/hooks/session-env.sh`. The hook sources `scripts/lib/env.sh` and appends `export NAME=<value>` lines for every name in `RSG_ENV_VARS` to `$CLAUDE_ENV_FILE`, skipping lines already in the file (resume reruns the hook against the same file; a file grown by repeated appends once made every Bash command run silently with no output). Claude Code runs that file before each Bash command. The PowerShell tool does not get these vars (not used). |
| Git Bash / `cmd` | `scripts/dev.sh <cmd>` (`scripts\dev.cmd <cmd>`), or any script in `scripts/` (each sources `lib/env.sh`) |

The hook is committed (`.claude/settings.json`) and holds no values. Paths are computed from the repo location, and the internal endpoints come from the gitignored `env.local.sh`.

### Environment (set by `scripts/lib/env.sh`)

Paths are absolute, in mixed Windows form (`D:/...`) so both bash and native Windows tools accept them.

| Variable | Value | Purpose |
|---|---|---|
| `TMP`, `TEMP`, `TMPDIR`, `GOTMPDIR` | `<root>/.tmp` | temp files of all tools, `t.TempDir()` |
| `GOPATH` | `<root>/.cache/go` | |
| `GOMODCACHE` | `<root>/.cache/go/pkg/mod` | module cache, downloaded toolchains |
| `GOCACHE` | `<root>/.cache/go/build` | build cache |
| `GOENV` | `<root>/.cache/go/env` | `go env -w` writes here, not `%APPDATA%` |
| `GOFLAGS` | `-modcacherw` | module cache stays deletable |
| `npm_config_cache` | `<root>/.cache/npm` | |
| `GOLANGCI_LINT_CACHE` | `<root>/.cache/lint` | |
| `RSG_TEST_PG_DSN` | `postgres://rsg:rsg@127.0.0.1:15432/rsg?sslmode=disable` | integration tests (skip when unset) |
| `RSG_TEST_S3_ENDPOINT`, `_ACCESS_KEY`, `_SECRET_KEY` | `http://127.0.0.1:18333`, `rsgdev`, `rsgdevsecret` | integration tests (skip when unset) |
| `RSG_TEST_LDAP_URL`, `_BIND_DN`, `_PASSWORD` | `ldap://127.0.0.1:13389`, `cn=admin,dc=example,dc=org`, `ldapadmin` | LDAP integration test (skips when unset or unreachable) |
| `RSG_TEST_IDP_URL`, `RSG_TEST_IDP_ADMIN_PASSWORD` | `http://127.0.0.1:18081/realms/rsg`, `idpadmin` | dev IdP for manual OIDC/SAML checks |
| from `env.local.sh`: `GOPROXY`, `GOSUMDB`, `npm_config_registry` | internal repo | Go modules + checksum DB, npm |
| from `env.local.sh`: `RSG_REGISTRY` | internal registry host | image prefix: `$RSG_REGISTRY/library/postgres:18-alpine` (images are addressed directly under the host) |
| from `env.local.sh`: `RSG_OSV_BASE` | internal mirror of `storage.googleapis.com/osv-vulnerabilities` | OSV data for dev |

### Dev services (`scripts/dev-services.sh`)

| Service | Image | Endpoint | Credentials (dev only) |
|---|---|---|---|
| `rsg-postgres` | `library/postgres:18-alpine` | `127.0.0.1:15432` | `rsg` / `rsg`, db `rsg` |
| `rsg-s3` | `chrislusf/seaweedfs` (`server -s3`) | `127.0.0.1:18333` | `rsgdev` / `rsgdevsecret` |
| `rsg-ldap` | `osixia/openldap:1.5.0`, seeded from `scripts/ldap-seed.ldif` | `ldap://127.0.0.1:13389` | `cn=admin,dc=example,dc=org` / `ldapadmin`; users `alice`, `bob`, `admin2` (`<name>-password-123`) |
| `rsg-idp` | `keycloak/keycloak:26.0` (`start-dev`), realm from `scripts/idp-realm.json` | `http://127.0.0.1:18081/realms/rsg` | admin `admin` / `idpadmin`; user `gina` / `gina-password-123`; OIDC client `rsg` / `rsg-dev-secret` |

- SeaweedFS over RustFS: both passed the same S3 smoke test; SeaweedFS is the more mature project.
- No testcontainers-go: it needs the Docker Engine API, which wslc does not provide.

### Script conventions

- Bash with `set -euo pipefail`. Every `scripts/*.sh` (not `scripts/lib/`) has a `.cmd` twin: `@bash "%~dp0<name>.sh" %*`. From `cmd`, `bash` resolves to Git's bash.
- Containers are run through `$RSG_CONTAINER`, set by `scripts/lib/env.sh`: `wslc` where it is installed, `docker` otherwise (a CI runner). Without `$RSG_REGISTRY` the images come from their public registries.
- Set `MSYS_NO_PATHCONV=1` before calling Windows executables with container paths (Git Bash otherwise rewrites `/var/...` arguments). Pass host paths as `cygpath -w`.
- Go tools (sqlc, goose, golangci-lint, ...) are declared with the `tool` directive in `go.mod` and run with `go tool <name>`: no `GOBIN`, no `PATH` changes.

### Commit messages

Every commit follows [Conventional Commits 1.0.0](https://www.conventionalcommits.org/en/v1.0.0/):

```
type(scope)!: description

body: what changed and why, wrapped at 72

BREAKING CHANGE: what a user must do
Spec: 072
Co-Authored-By: Name <address>
```

| Part | Rule |
|---|---|
| type | `feat` (a user gets something new), `fix` (a fault is repaired), `docs`, `style` (formatting only), `refactor`, `perf`, `test`, `build` (scripts, image, chart, dependencies), `ci`, `chore`, `revert` |
| scope | The part of the code the change is in, one of: `web` (the web UI); a package group under `internal/` (`api`, `platform`, `repository`, `security`, `storage`, `supplychain`, `e2e`, `perf`); `image`, `chart`; `release` (the version, the release build and its workflow; `chore(release): 0.1.0` is the commit that sets a version); `dev` (the dev environment, its scripts and checks, CI). Left out when a change is in no one part: `docs: ...` |
| `!` | After the type or the scope when the change breaks a user: an API field or route, a config key, a stored format. The footer `BREAKING CHANGE:` then says what to do |
| description | Imperative, lower case first, no full stop; the subject line is at most 72 characters |
| footers | `BREAKING CHANGE:`; `Spec: NNN`, the spec the change belongs to; then trailers such as `Co-Authored-By:` |
| a change of two kinds | Two commits, each of one type |
| merge | Fast-forward only (`git merge --ff-only <branch>`; rebase a branch that fell behind), so every commit on `main` is conventional and there is no merge commit. On GitHub: rebase, or squash under a conventional title |

Versions follow from the types ([Semantic Versioning](https://semver.org/)): `fix` raises the patch, `feat` the minor, a breaking change the major; before 1.0.0 a breaking change raises the minor.

`scripts/check-commits.sh [range]` fails on a subject that is not of this form, a scope outside the list included. Commits made before a rule keep their messages: up to 0.1.0 the scope was the spec's number.

### Confidentiality rules

- Internal hostnames and credentials appear only in gitignored files (`scripts/env.local.sh`, `scripts/forbidden.local.txt`).
- `scripts/check-leaks.sh` enforces this rule. The pattern list stays in the gitignored `forbidden.local.txt` so that the list itself is never committed. The patterns under its heading `# confidential` are also the ones a built artifact is scanned for ([072](../072-release/spec.md)). Without git it approximates `.gitignore`; with git it checks `git ls-files -co --exclude-standard`.

## Tasks

- [x] `docs/`: README (rules, template, index); product scope and architecture in English as specs 001 and 002
- [x] Bash scripts + `.cmd` twins; no `.ps1`; no `bin/`
- [x] `CLAUDE.md` with project rules
- [x] `scripts/check-leaks.sh` + `forbidden.local.txt`
- [x] Conventional Commits: the rule, `scripts/check-commits.sh`
- [x] `.gitattributes`: LF for all text files, CRLF for `*.cmd`
- [x] Terminal verification passes (cmd + Git Bash), incl. fresh `dev-services reset` + `up`
- [x] Claude env via `SessionStart` hook: `.claude/settings.json` + `.claude/hooks/session-env.sh`
- [x] Hook pipe-test passes (see Verification)
- [x] New Claude Code session: `go env GOCACHE` prints `<root>/.cache/go/build` with no manual sourcing

## Verification

```
scripts\dev.cmd go env GOCACHE GOMODCACHE GOTMPDIR GOENV    # all under <root>/.cache or <root>/.tmp
scripts\dev.cmd go mod download -json golang.org/x/mod@latest  # resolves through GOPROXY, no checksum error
scripts\dev-services.cmd up      # both containers Up; Postgres accepts connections
scripts\dev-services.cmd down    # both containers Exited
scripts\check-leaks.cmd          # check-leaks: OK
scripts\check-commits.cmd        # check-commits: OK (N in main..HEAD); a subject such as "Fix it." is printed and fails
```

Hook pipe-test (Git Bash):

```
CLAUDE_ENV_FILE=.tmp/env-test bash .claude/hooks/session-env.sh < /dev/null   # run twice: line count unchanged
bash -c '. .tmp/env-test; go env GOCACHE GOPROXY'           # project cache path; internal proxy
```

## Handoff

- Hook changes take effect at the next session start (or `/hooks` reload).
- After this spec: next spec is Phase 1 scaffolding (see [002-architecture](../002-architecture/spec.md) §14 roadmap).
