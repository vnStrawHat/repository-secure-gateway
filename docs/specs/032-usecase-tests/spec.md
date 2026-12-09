# 032: Use-case tests with real clients

Status: Done · Updated: 2026-12-03

## Context

The unit and API tests (`scripts/test.sh`) call handlers in-process with hand-built requests. They do not show that `mvn`, `npm`, `pip`, `twine`, `go` and a container client work against the gateway day to day, nor what happens when the upstream misbehaves.

This spec adds a suite that:
- runs the real binary;
- drives it with the real clients, following what developers and DevOps engineers do every day;
- puts a fault-injecting upstream in front of every proxy repository.

Edge cases weigh most: cache poisoning, races, upstream failures and auth changes.

Performance is spec [033](../033-performance-tests/spec.md), which reuses this harness.

## Goals / Non-goals

Goals:
- **Use cases:** every case in the tables below is one Go subtest, with happy cases and edge cases.
- **Server-side checks:** results are asserted on the gateway, not only on the client's exit code. A client cache can hide what happened, so the checks read the download log, the audit log, the upstream request counter and blob store contents.
- **Reproducible:** a fresh database, data directory and client environment per run. Every package under test comes from a local upstream. The only outside traffic is Maven's own plugins, through the `maven-tools` proxy described below.
- **Findings get fixed:** a case that fails because of a product bug is fixed in the product, under the spec that owns the behaviour. The assertion is never loosened to pass.

Non-goals:
- CI wiring;
- UI tests;
- LDAP, OIDC and SAML sign-in, which their own specs already check against dev services;
- Docker image scanning with a real scanner database, beyond one case that skips loudly when no database is present.

## Design

### Layout and run

| Item | Detail |
|---|---|
| `internal/e2e/` | package `e2e`, build tag `e2e`, so `scripts/test.sh` does not run it: the `*_test.go` use-case files |
| `internal/e2e/harness/` | package `harness` (no build tag, imported only by the tagged tests of 032 and 033) |
| `harness.go` | builds `rsg` once and starts it on a random loopback port. Each run gets a fresh database (from `RSG_TEST_PG_DSN`) and a data dir under `.tmp/e2e/<run>/`. It also has an admin API client, a restart helper and log capture |
| `upstream.go` | the fault-injecting reverse proxy (below) |
| `clients.go` | client environments built from scratch under `.tmp/e2e/<run>/clients/` |
| `fixtures.go` | the OSV fixture zip and generated packages (a jar, an npm tarball, a wheel and sdist, a Go module, a small image) |
| `internal/e2e/*_test.go` | one file per use-case group: `maven`, `npm`, `pypi`, `gomod`, `docker`, `ops`, `failure` |
| `scripts/e2e.sh` / `.cmd` | `go test -tags e2e -count=1 ./internal/e2e/ "$@"` with the project env. It needs `scripts/dev-services.sh up` |

- **Client environment:** nothing is inherited from the project env.
  - `GOPROXY`, `npm_config_registry`, the pip index and the proxy variables are unset or set to the gateway, so a client cannot resolve around it and still pass.
  - Maven: a `settings.xml` with one mirror and its own local repository.
  - npm: its own `userconfig` and cache.
  - pip: `PIP_CONFIG_FILE`, `--no-cache-dir` and a venv.
  - Go: `GOPATH`, `GOMODCACHE`, `GOFLAGS=-modcacherw`, `GOTOOLCHAIN=local`, `GOSUMDB=off` (the test modules are not in the public checksum database; `go.sum` still verifies).
  - `PATH`, `SYSTEMROOT` and `JAVA_HOME` are kept so the tools run.
  - Container client: `wslc login` against the gateway.
- **Exec on Windows:** `mvn` and `npm` are `.cmd` files, run with `exec.CommandContext` directly (Go starts a `.cmd` through the command interpreter).
- **twine:** installed once into `.cache/e2e/venv` with the developer's own pip configuration. When it cannot be installed, the upload cases fail with that reason rather than being emulated.
- **Missing tools:** a missing client (`mvn`, `npm`, `pip`, `go`, `wslc`, `java`) skips its group with a loud `t.Skip` reason that the script summary prints.

### Upstream: the gateway behind a fault proxy

Every proxy repository's upstream is reached through `upstream.go`:
- **Maven, npm, PyPI and Docker:** the upstream is the same gateway's own hosted repository. A loopback http upstream is allowed, so no per-format fake servers are needed. Content is published once with the real client to `<fmt>-origin` (hosted), then consumed through:
  - `<fmt>-proxy`: proxy → fault proxy → `<fmt>-origin`;
  - `<fmt>-group`: hosted `<fmt>-hosted` + `<fmt>-proxy`.
- **Go:** it has no hosted repositories, so the upstream is a static GOPROXY directory the harness writes (`list`, `.info`, `.mod`, `.zip` built with `golang.org/x/mod/zip`), behind the same fault proxy.
- **Maven plugins:** `mvn` needs its own plugins. `maven-group` therefore ends with `maven-tools`, a proxy of the public Maven Central. The harness sets the gateway's outbound settings from the developer's `HTTPS_PROXY`/`NO_PROXY` at run time; nothing is stored in a tracked file. Test packages use the `com.example.e2e` group, which Central does not serve.

The fault proxy has per-path rules that a test sets and resets:

| Fault | Effect |
|---|---|
| `delay` | wait before the response headers |
| `bandwidth` | throttle the body (bytes/s) |
| `status` | answer 404, 429 or 5xx |
| `truncate` | send the declared `Content-Length` but close after N bytes |
| `corrupt` | flip bytes in the body (same length) |
| `stall` | send headers and some bytes, then hang |
| `down` | refuse connections |

It counts requests per path, so a test can assert "exactly one upstream fetch".

### Intel fixture

A small OSV zip per ecosystem (Maven, npm, PyPI, Go) is imported through `POST /api/v1/intel/sources/osv/import`. It holds:
- a `MAL-` record for one fixture package version;
- a CRITICAL CVE with a fixed version;
- a MEDIUM CVE without a fix.

### Use cases: developer

| ID | Use case | Happy path | Edge cases |
|---|---|---|---|
| D1 | Maven: deploy a library | `mvn deploy` of a release and a SNAPSHOT to `maven-hosted`; the jar, pom, checksums and `maven-metadata.xml` are stored | redeploying a release under `allow_once` fails with 400/409 and the stored jar is unchanged; a SNAPSHOT redeploys; the release goes to a snapshot-only repo and is refused; a wrong password gives 401 and nothing is written |
| D2 | Maven: build through the group | `mvn dependency:resolve` with an empty local repo pulls from hosted and proxy; the second build gives 0 upstream requests | a malicious version fails the build with the policy reason in the 403 body; a CRITICAL rule blocks a CVE version and an exception lets it through; the group's merged `maven-metadata.xml` lists both members' versions; a missing artifact gives 404 and is negative-cached (one upstream request for two builds) |
| D3 | npm: publish and install | `npm publish` (plain and scoped) to `npm-hosted`; `npm install` through `npm-group` with an empty cache | republishing the same version is refused; `npm install pkg@^1` picks the highest *allowed* version when the newest is malicious (packument filtered); `latest` pointing at a blocked version is handled; `npm ci` with a lockfile pinned to a blocked version fails with 403 and does not fall back; the integrity in the lockfile matches what is served; the tarball URLs in the packument point at the gateway |
| D4 | Python: upload and install | `twine upload` of a wheel and sdist to `pypi-hosted`; `pip install` through `pypi-group` in a fresh venv | names are normalized (`My_Pkg`, `my-pkg`, `my.pkg` are one project); `pip install --require-hashes` with the right hashes passes, and with a blocked version fails; the simple page never lists a blocked file; a re-upload under `allow_once` is refused |
| D5 | Go: download modules | `go mod download` and `go build` through `go-proxy` with a fresh module cache; `@latest` resolves | `@latest` skips a blocked version; `go.sum` verification passes after the version list is filtered; a module path with uppercase letters (`!`-escaping) works; a missing version gives 404/410 and `go` reports it cleanly |
| D6 | Docker: push and pull | `wslc push` to `docker-hosted`, local image removed, `wslc pull` through `docker-group`; pull through `docker-proxy` | re-pushing the same tag with a new digest under `allow_once` is refused, and the same digest is accepted; a pull by digest works; a whitelist tag rule blocks a tag; a layer pushed in chunks (PATCH) and a cross-repo mount work; with no scanner database the image scan state is `no-data` and the pull is served (the scan case skips loudly when no database is present); under a whitelist, a pull by digest of an image outside it is refused (034) |
| D7 | Tokens in CI | a personal token created with `POST /api/v1/me/tokens` and used by `mvn`, `npm`, `pip` and `wslc login` | a revoked token gives 401 at once (Docker: new tokens refused and old registry tokens die on the security change); a read-only user cannot deploy (403) but can resolve; anonymous read on or off changes what an unauthenticated `npm install` gets |

### Use cases: DevOps

| ID | Use case | Happy path | Edge cases |
|---|---|---|---|
| O1 | Set up repositories | create hosted, proxy and group for each format through the API | an invalid upstream URL or a group with members of other formats gives 422 with field errors; deleting a member of a group is refused or handled; renaming is refused |
| O2 | Upstream outage | with `down`, cached artifacts are still served (stale-on-error) | uncached artifacts give 502/504 quickly (bounded time, no hang); after recovery the circuit closes and fetches resume; `status 429` and `5xx` are not cached as content |
| O3 | Slow or broken upstream | a `delay` of 2 s is served | `truncate`, `corrupt` (digest or checksum mismatch where the format has one) and `stall` are never cached. The client gets an error, the next request fetches again (upstream counter), and the blob store holds no partial or orphan blob |
| O4 | Restart and recovery | after a restart (same data dir and database) everything resolves from cache with 0 upstream requests | a restart in the middle of a Docker chunked upload loses the session and the client gets an error it can retry; Postgres stopped gives `/readyz` 503 and requests 503, and both recover when it returns |
| O5 | Security response | a new malicious advisory imported for a version that is already cached blocks the next download, raises an alert and lists the past downloads in Malware exposure | the block covers every repository that holds the version, through groups too; an exception with an expiry lets it through until it expires |
| O6 | Housekeeping | a cleanup policy preview, then run, removes what it lists; blob GC runs | components with a malicious finding are kept; the temp dir is empty after the run; the metadata of a removed Maven artifact is gone (034) |
| O7 | Repository operations | taking a repository offline gives 503 for its content and its group skips it; moving a repository to another blob store keeps it readable throughout | access by user role and content scope: a user scoped to one path cannot download another path of the same repo; a scoped user's search and tree show only their packages (034) |
| O8 | Observability | `/metrics` exposes request counts, durations, jobs, process and Go runtime metrics; every security change is in the audit log with the actor | blocked and warned downloads are audited with the reason |

### Use cases: integrity and abuse

| ID | Case | Expected |
|---|---|---|
| F1 | Concurrent deploys of one Maven path, one npm version and one PyPI file | exactly one wins under `allow_once`; the stored content matches the winner's digest; no orphan blob |
| F2 | Client aborts during a cache miss of a large file | the artifact is cached complete (the fetch finishes for the cache) or not at all; the next client gets the right digest |
| F3 | Path traversal and odd names: `..`, `%2e%2e`, `%2f`, a backslash, a NUL byte, very long paths, unicode | 400 or 404, never a file outside the repository; unicode names that a format allows work |
| F4 | HTTP semantics | HEAD equals GET without a body; `Range` resumes a download; `If-None-Match`/`If-Modified-Since` give 304; `Content-Length` and digest headers are right |
| F5 | Upstream redirects to another host | followed according to the outbound settings; credentials are not forwarded to the other host |
| F6 | Large artifacts | a Maven artifact (256 MB by default, `E2E_LARGE_MB`) is uploaded and downloaded through the group with the right digest; the 1 GB image layer and memory bounds are 033 P7 |

## Tasks

- [x] Spec
- [x] harness: build/start/restart, fresh DB and data dir, admin client, fault proxy, client environments, fixtures
- [x] `TestUpstreamFaults` (O2, O3, F2 stampede and abort) and `TestPathsAndHTTP` (F3, F4)
- [x] `TestMaven` (D1, D2), `TestNpm` (D3), `TestPyPI` (D4), `TestGoModules` (D5), `TestDocker` (D6)
- [x] `TestAccess` (D7, O1, O7), `TestOperations` (O4 restart, O5, O6, O8, F1 Maven), `TestConcurrentPublish` (F1 npm, PyPI), `TestUpstreamRedirect` (F5), `TestRecovery` (O4 upload and database outage, F6)
- [x] fix the product findings (each under its owning spec), Handoff

## Verification

1. `scripts/e2e.sh` passes with every client installed. Skipped groups are listed with their reason.
2. `scripts/test.sh -count=1` still passes and does not build the `e2e` package.
3. The findings list in the Handoff names each product bug found and the commit that fixed it.

## Handoff

- Harness in `internal/e2e/harness`; `scripts/e2e.sh -run X` runs a subset, `-short` skips the 60 s stall case. `E2E_KEEP=1` keeps the run directory (`.tmp/e2e/<db name>/`, with `rsg.log`).
- The fault proxy records the incoming path, which is the repository path. Use `Hits(path)` for exact counts: `Count(key)` also matches the `.sha1` sidecar.
- Findings, fixed:
  - **Maven proxy cached corrupted content:** an upstream body with flipped bytes and the right length was stored and served forever. Fixed in the fetcher (010): the `.sha1` sidecar is verified before the store.
  - **Stalled upstream body hung clients:** clients waited for the 30 min flight limit, and later clients joined the same stuck flight. A temp file stayed meanwhile. Fixed (010): a 60 s idle timeout on upstream bodies, and waiters return when their client leaves.
  - **npm proxy cached a corrupted tarball:** every later `npm install` failed its integrity check. Fixed (010, 012): a proxied tarball must match `dist` of its version in the same proxy's packument. When the packument or the version has no `dist` digests, nothing is checked.
  - **PyPI and Docker verified after the store** and deleted on mismatch, a window in which the bad copy was served. Fixed (010): the index sha256 and the content digest are `Check.Want`, checked before the store.
  - **Concurrent deploys of one Maven release all won** under `allow_once` (12 writers, 12 × 201, the last one stored). Fixed (011): release deploys under `allow_once` run the exists check and the store under a per repository + artifact lock, as npm, PyPI and Docker tags already did. The lock is per process.
  - **A database outage answered 500**, so clients and load balancers did not retry. Fixed: `db.Status(err)` gives 503 for connection errors at every error writer (API, content, registry, auth).
- Go: `go` refuses credentials over plain http, so `TestGoModules` reads anonymously; the upstream is a static GOPROXY tree built with `golang.org/x/mod/zip`.
- Docker: `wslc` login/build/push/pull; its image store is outside the project (the client's own). The proxy upstream is the gateway root, so the image name carries the origin repository. A real image scan needs `E2E_TRIVY` and a scanner DB; without them the case checks the state and logs SKIP.
- The fault proxy fronts the whole gateway and keeps the client's Host, so absolute links the origin writes (PyPI file URLs) also go through it; `Upstream.Prefix` is the origin path that `Hits` adds.
- Topology: every `<fmt>-origin` has a repository-scoped exception for all advisories, so it serves like a public registry and the gateway under test blocks on its own.
- twine lives in `.cache/e2e/venv` (installed once with the developer's pip configuration); wheels and sdists are built in Go (`harness.Wheel`, `harness.Sdist`).
- Opt-in and scaled cases:
  - `E2E_PG_CONTAINER=rsg-postgres` runs the database outage case (it stops and starts that container); without it the case skips with that reason.
  - F6 uploads 256 MB by default (`E2E_LARGE_MB` for more); `-short` skips it.
- Every test ends, in a `t.Cleanup` of `newEnv`, with no temp files and no blob file without a blob row (`OrphanBlobs`).
- D4 also checks a slow cold file: with an upstream that answers after 6 s, `pip --timeout 2 --retries 0` fails and pip with its default retries succeeds, with one upstream request (the retries join the same download, 033).
- Full run: about 6 minutes, every client installed.
