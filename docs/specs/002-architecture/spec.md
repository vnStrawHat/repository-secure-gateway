# 002: Architecture (v1)

Status: Approved (living document: update when another spec changes the design) · Updated: 2026-12-02

Scope: [001-product-scope](../001-product-scope/spec.md). Language: Go.

## 0. Key decisions

| Topic | Decision |
|---|---|
| Shape | **Modular monolith**: 1 binary `rsg`, state lives only in **Postgres + blob store** |
| Deployment | **One active process.** In-memory caches, scheduler, Docker upload sessions all rely on this. Several replicas run as one leader plus standbys that forward to it ([054](../054-high-availability/spec.md)) |
| Auxiliary infra | No broker, no Redis. Job queue / schedule / locks live in Postgres (`FOR UPDATE SKIP LOCKED`) |
| Format module | Go package in the repo, registered at compile time. No runtime plugin loading |
| HTTP | `net/http` stdlib (ServeMux Go 1.22+). No web framework (Gin, Echo, chi) |
| UI | SPA: React + Vite + TypeScript, Tailwind CSS v4, components from the Quadra shadcn kit on Base UI (copy-and-own, spec 055). Built to static files and embedded into the binary via `embed`. Visual rules: [004-ui-ux-design](../004-ui-ux-design/spec.md) |
| Docker URL | Path-based, 1 port: `host/<repo>/<image>:<tag>` |
| CVE/MAL check | Offline, at request time, based on data loaded into Postgres + in-memory cache |

## 1. Overview

```
           docker / mvn / npm / pip / go / browser
                          │  HTTPS (or behind reverse proxy)
┌─────────────────────────▼──────────────────────────────────────────┐
│ rsg (1 binary)                                                     │
│                                                                    │
│  HTTP router ── middleware: log, metrics, recover, authn           │
│     │                                                              │
│     ├─ /repo/{repo}/...        ┐                                   │
│     ├─ /v2/{repo}/...          ├─► Format modules                  │
│     │                          ┘   maven │ docker │ npm │ pypi │ go
│     │                                  │ uses Core services        │
│     ├─ /auth/token     (Docker bearer token)                       │
│     ├─ /api/v1/...     (REST admin API, OpenAPI)                   │
│     └─ /               (embedded UI)                               │
│                                                                    │
│  Core services                                                     │
│   authn · authz(RBAC + content scope) · policy · intel             │
│   upstream(fetch/cache/TTL/circuit breaker) · blob · asset · audit │
│   task scheduler + workers                                         │
└───────┬───────────────────────┬─────────────────────────┬──────────┘
        │                       │                         │ outbound HTTP proxy
   PostgreSQL            Blob store (File | S3)     Upstream registries, OSV
```

## 2. Source layout

Packages are grouped by domain under `internal/`; inside a package, code is split into files by concern (model, validation, store, HTTP handlers, ...), never one large file.

```
cmd/rsg/                     main: config, wiring, start server + workers
internal/
  platform/                  infrastructure every domain uses
    config/                  rsg.yaml + env
    db/  db/migrations/      pgx pool, goose migrations, monthly partitions
    dbtest/                  fresh migrated database per test
    server/                  HTTP server, middleware chain, ops routes
    httpjson/                JSON responses, API error model
    task/                    scheduler, job queue, workers
    cluster/                 leader lease, standby forwarding (spec 054)
    notify/                  webhook and e-mail notifications (spec 038)
    version/                 the release a binary was built as (spec 072)
  security/
    auth/                    passwords, user tokens, sessions, middleware (later: ldap, oidc, saml, docker token)
    authz/                   privileges, nested roles, checker (later: content scopes)
    audit/                   audit log
    secret/                  AES-256-GCM for secrets at rest
  storage/
    blob/                    Store contract, Manager, GC; filestore/ s3store/ stores/ blobtest/
    asset/                   components, assets, download log
  repository/
    repo/                    repository model, validation, groups
    format/                  module contract, /repo routing; maven/ npm/ pypi/ goproxy/ docker/ raw/ helm/ apk/ apt/ yum/
    upstream/                outbound client, TTL, negative cache, circuit breaker, singleflight
  supplychain/
    intel/                   sources (OSV), sync/import, normalization, version matching
    version/                 per-ecosystem version comparison
    scanner/                 image scanner: runs the Trivy CLI offline, downloads its databases (spec 031)
    policy/                  whitelist, rules, exceptions, evaluator
  api/                       REST admin API + OpenAPI document
web/                         UI source (build embedded by the server)
```

## 3. Format module contract

Docker is the most constraining format: upload is a multi-request session (POST/PATCH/PUT), the client requires `/v2/`, a bearer token flow is needed, tags are mutable while digests are immutable. Therefore **the module owns its HTTP handler** and calls core services, instead of core calling hooks into the module.

```go
package format

type Module interface {
    Name() string                                                    // "maven", "npm", "pypi", "go", "docker", "raw", "helm", "apk", "apt", "yum"
    Serve(rc *RequestContext, w http.ResponseWriter, r *http.Request)
}

type RequestContext struct {
    Repo      *repo.Repository   // resolved (hosted/proxy/group + config)
    Principal *auth.Principal    // user / anonymous
    Path      string             // path inside the repo, starts with "/"
    Svc       *Services
}
func (rc *RequestContext) Can(action string) bool   // repo:<fmt>:<repo>:<action>

type Services struct {
    Log     *slog.Logger
    Pool    *pgxpool.Pool       // audit rows
    Repos   *repo.Store
    Assets  *asset.Store        // assets, components, download log
    Blobs   *blob.Manager
    Fetcher *upstream.Fetcher   // cache/TTL/negative cache/breaker/singleflight
    Policy  policy.Evaluator    // Check(target, coord); Filter(target, ns, name, versions)
}
// Leaves (group expansion), Locate (hosted lookup or upstream fetch, first
// member wins), Store, ReadAll, ServeAsset (Range/ETag + download log),
// ServeBytes, WriteError; Target(repo) for policy.
```

Core handles the shared parts (router, authn, building `RequestContext`, metrics). The module handles the protocol. Package `format/internal/common` provides helpers: serve blob with Range/ETag, walk group "first member that has the asset", write asset from upstream stream.

### 3.1 Format-specific parts

| Format | Coordinates from path | Metadata to filter/rewrite | Notes |
|---|---|---|---|
| maven | `g/a/v/file` (g: `/`→`.`) | `maven-metadata.xml`: remove blocked versions from `<versions>`, fix `<latest>`/`<release>`; **regenerate** `.sha1/.md5/.sha256` of the filtered metadata | Release/Snapshot policy; hosted: client uploads metadata itself, gateway checks it against policy |
| npm | `@scope/name` (path `@scope%2fname`) + tarball `-/name-ver.tgz` | packument: remove `versions[x]`, `time[x]`; fix `dist-tags` (tag pointing to a blocked version → highest allowed non-prerelease version, or drop the tag); rewrite `dist.tarball` to the gateway | Hosted: `npm publish` (PUT packument with base64 attachment), one stored packument per package, updated on each publish; unpublish, deprecate, dist-tag, search, login/logout, and audit from the gateway's intel (035) |
| pypi | file name → (name, version) per wheel/sdist rules | Simple API HTML (PEP 503) + JSON (PEP 691): remove file links of blocked versions; rewrite `files.pythonhosted.org` URLs to the gateway | Hosted: `twine upload` (multipart, streamed); one stored PEP 691 project page per project, updated on each upload; proxied files verified against the index sha256 |
| go | `module/@v/ver.{info,mod,zip}` (unescape `!x`) | `@v/list`: remove blocked versions; `@latest`: if blocked → highest allowed version in the list | Proxy + group only. Pass-through `/sumdb/sum.golang.org/...` via the outbound proxy so clients need no Internet access |
| helm | `/charts/<name>/<name>-<version>.tgz` | `index.yaml`: drop blocked versions, rewrite URLs to the gateway (relative), written as JSON | Hosted: `PUT` a packaged chart, the gateway reads `Chart.yaml` and keeps the index; proxied archives checked against the index digest ([040](../040-helm/spec.md)) |
| apt | `/pool/...` file: namespace = source package, name = package ([044](../044-os-intel/spec.md)) | `Release`: proxies re-sign the verified upstream text unchanged; hosted and group render `Packages[.gz]` and `Release` | Index files are stored by their `Release` hash; packages are checked against a verified `Packages` ([042](../042-apt/spec.md)) |
| yum | the `location` `primary` lists: namespace = arch, version = `[epoch:]version-release` | `repomd.xml`: proxies serve the verified upstream file with the gateway's `repomd.xml.asc`; hosted renders `primary`, `filelists`, `other`; groups merge `primary` | Metadata files are stored by their `repomd.xml` checksum; packages are checked against a verified `primary` and, for upstreams signing only packages, their own signature ([043](../043-yum/spec.md)). apk, apt, yum: blocked packages stay listed and answer 403 ([044](../044-os-intel/spec.md), [045](../045-listen-and-listing/spec.md)) |
| apk | `/<arch>/<name>-<version>.apk`: namespace = origin package, name = package ([044](../044-os-intel/spec.md)) | `APKINDEX.tar.gz`: verified with the upstream keys, merged, re-signed with the repository's key | Hosted: `PUT` a package, the gateway reads `.PKGINFO`; proxied packages checked against the index `C:` ([041](../041-signing-apk/spec.md)) |
| raw | directory = namespace, file name = name, version `-` | none | No policy, no checksum check on proxies; `PUT`/`DELETE` on hosted ([039](../039-raw/spec.md)) |
| docker | `/<name>/manifests/<ref>`, `/blobs/<digest>` | Image scan with the Trivy CLI (OS and language packages), checked on manifest pulls (030, 031) | Tag = asset pointing to a manifest; Docker Hub: add `library/` for official images; upstream token from `auth.docker.io` |

**Block at payload level, not descriptors.**
- Policy returns 403 only for payload files: jar/war/aar (maven), tgz (npm), wheel/sdist (pypi), `.zip` (go).
- Maven `.pom` and Go `.info`/`.mod` are always served. Reason: `go` downloads the `.mod` of every version in the module graph, including versions not selected; Maven reads the POM of every node in the dependency tree, including nodes dropped during mediation. Blocking descriptors would break builds that never use the blocked version.
- Metadata filtering (version lists) still applies in full.

**Docker in v1:**
- Whitelist applies to Docker from v1, by image name and tag (pattern), no intel data needed.

**Group:**
- Read-only (pull) for all formats.
- **Metadata:** fetch members in parallel. **Each member's content is filtered by that member's own policy**, then the module merges. A group has no policy of its own, so a group cannot be used to bypass a member repo's whitelist/rules.
- **Artifact:** taken from the first member that has it, and Checked against that member's policy.
- **Authorization:** `read` on the group is enough to read content served through the group. Content scopes are evaluated against the `ContentAttrs` of the path within the group.

## 4. Routing

| Path | Handling |
|---|---|
| `/repo/{repo}/{path...}` | maven, npm, pypi, go |
| `/v2/` | Docker ping (returns Bearer challenge if unauthenticated) |
| `/v2/{repo}/{name...}/(manifests\|blobs\|tags\|blobs/uploads)/...` | docker. First segment after `/v2/` = repo name |
| `/auth/token` | Docker bearer token (Basic auth with password or user token) |
| `/api/v1/...` | REST admin API |
| `/metrics`, `/healthz`, `/readyz` | operations |
| `/` | UI |

Docker example: `docker pull gw.example.com/docker-group/library/nginx:1.27`.

### 4.1 Router and middleware (stdlib)

```go
mux := http.NewServeMux()
mux.Handle("/repo/{repo}/{path...}",       chain(repoHandler, repoAuthn))      // Basic / user token / npm Bearer / anonymous
mux.Handle("/v2/",                         chain(dockerHandler, dockerAuthn))  // Docker Bearer JWT; parses /v2/{repo}/{name...}/... itself
mux.Handle("POST /auth/token",             tokenHandler)
mux.Handle("GET /auth/token",              tokenHandler)
mux.Handle("/api/v1/",                     chain(apiHandler, sessionOrTokenAuthn, csrf))
mux.Handle("GET /metrics",                 metricsHandler)
mux.Handle("GET /healthz",                 healthz)
mux.Handle("GET /readyz",                  readyz)
mux.Handle("/",                            uiHandler)                          // embedded SPA, fallback index.html

srv := chain(mux, trustedProxy, requestID, accessLog, metrics, recoverer)

// chain applies middleware in order: the first element is the outermost layer.
func chain(h http.Handler, mws ...func(http.Handler) http.Handler) http.Handler {
    for i := len(mws) - 1; i >= 0; i-- {
        h = mws[i](h)
    }
    return h
}
```

- **The router only extracts `{repo}`.** The rest of the path is parsed by the module, because no router can handle a multi-segment `name` followed by a suffix (Docker URLs).
- **Middleware** uses the standard `func(http.Handler) http.Handler` shape, so it works directly with Prometheus and OpenTelemetry.
- **`trustedProxy`** is written in-house:
  - Reads `X-Forwarded-For`/`-Proto`/`-Host` only when the connecting IP is in the trusted proxy list in `rsg.yaml`.
  - Otherwise uses `RemoteAddr`.
  - The resulting IP is used for `download_log`, audit log and absolute URL generation (Docker realm, npm tarball, PyPI links).
- **No global `WriteTimeout`** on `http.Server`, as it would cut off large layer downloads. Instead:
  - `ReadHeaderTimeout` and `IdleTimeout` for all connections.
  - Per-request deadlines via `http.ResponseController` for API and metadata.

## 5. Request flows

### 5.1 Artifact download via proxy repo

```
1. Router: resolve repo (404 if missing, 503 if offline)
2. Authn: Basic (password/user token) | Bearer (docker JWT) | cookie session (UI) | anonymous
3. Module.Serve: path → (kind, Coord)
4. Authz.Can(principal, repo, READ, {format, path, coord})          → 401/403
5. If payload: Policy.Check(repo, coord)                           → 403 + reason (rule, CVE/MAL ID)
6. Asset in DB and within TTL? → stream blob (Range supported)
7. Missing / expired → Upstream.Fetch (singleflight per repo+path)
     stream upstream → TempWriter (computes sha256) → Commit → upsert blob + asset
     leading request receives data in parallel (tee); later requests wait for commit then read the blob
     upstream fetch runs with a context detached from the leading request → if the leading client cancels, the fetch still completes for waiters
   Upstream error with a stale cached copy → serve the stale copy (stale-on-error)
8. Write download log (async batch)
```

### 5.2 Metadata via proxy repo / group
- **Cache the original** from upstream (per metadata TTL); **filter on response**. Policy or intel data changes take effect immediately, no cache purge needed.
- Filtering: `Policy.Filter(repo, name, versions)` → module removes blocked versions and rewrites URLs.

### 5.3 Upload to hosted repo
```
Authz.Can(ADD, or EDIT if overwriting) → check overwrite policy (allow/deny/read-only)
→ stream into TempWriter → Commit → write component/asset in 1 transaction
→ module updates metadata (npm packument, PyPI simple) → audit
```

### 5.4 Docker push
- `POST /blobs/uploads/` creates a session (in memory, single node); PATCH data is written to a file under `<data_dir>/uploads/docker/` on the node's **local disk**.
- `PUT ?digest=` → stream the temp file into the blob store, verify digest → Commit. If the blob already exists, only create the asset (dedup).
- Cross-repo mount (`?mount=&from=`) when on the same blob store and the user can read the source repo.
- `PUT /manifests/<tag>`: check all referenced blobs exist, store manifest by digest, tag points to digest.

## 6. Storage

```go
package blob

type Store interface {
    Create(ctx context.Context) (TempWriter, error)              // write to a temp key, hash sha256 while writing
    Open(ctx context.Context, sha256 string) (io.ReadSeekCloser, int64, error)
    Exists(ctx context.Context, sha256 string) (bool, error)
    Delete(ctx context.Context, sha256 string) error
}

type TempWriter interface {
    io.Writer
    Commit(ctx context.Context) (sha256 string, size int64, err error) // move from temp key to final key
    Abort(ctx context.Context) error
}
```

| | File | S3 |
|---|---|---|
| Temp write | file `<root>/.tmp/blob-*`, on the store's own file system so the commit is a rename even on a shared mount (054); sha256 computed while writing | local file `<data_dir>/tmp/blob-*`, same |
| Commit | `rename` → `<root>/blobs/ab/cd/<sha256>`; if it already exists, delete the temp file | `HeadObject` on `<prefix>blobs/ab/cd/<sha256>`; if absent, multipart upload from the temp file; then delete the temp file. No S3 temp keys, and content already stored costs no upload |

**Identity and dedup:** the blob key is `(store_id, sha256)`. All assets with identical content on the same store share 1 blob. A Docker digest is the sha256, so layers are deduped automatically.

**Blob write (order matters):**
1. Write to a temp key and compute the sha256.
2. `UPSERT blob SET last_touched = now()`. This takes a row lock and **must run before** the store-level commit.
3. `TempWriter.Commit`: move temp key to final key; if the final key already exists, delete the temp copy (dedup).
4. Write the asset.

**GC (no ref_count column):** assets reference `blob` with a foreign key `ON DELETE RESTRICT`; that key is the reference check. For each candidate blob, in 1 transaction:
1. `SELECT … FOR UPDATE SKIP LOCKED` the row, re-checking `last_touched < now() - grace` (default 1h).
2. Delete the row; a foreign-key violation means it is still referenced: roll back and skip.
3. Delete the object in the store, then commit.

Because a writer must upsert the row (write step 2) before reusing the file, it either makes GC skip the locked row, or waits for GC and then inserts a fresh row and re-creates the object. No asset can ever point to a deleted file.

Temp files older than grace are also cleaned up. Details and the GC transaction: [007](../007-m2-blob-jobs/spec.md).

**Moving a repo to another blob store (task, spec [028](../028-blob-store-move/spec.md)):**
1. Set `repository.blob_store_id` = target and `status = moving`: new writes go to the target, reads follow each asset's store (the repository stays writable).
2. For each `(store, sha256)` of the repository not on the target: reuse the target copy or stream-copy it (sha256 checked); upsert the target blob; repoint the assets.
3. `status = active`.
4. Blobs in the source store no longer referenced are cleaned up later by GC.

The task is safe to re-run after interruption, since every step is idempotent.

## 7. Authentication and authorization

### 7.1 Authn
| Channel | Mechanism |
|---|---|
| UI | Local / LDAP (form) or OIDC / SAML (redirect) → cookie session (random 256-bit id; DB stores its sha256) |
| CLI (mvn, npm, pip, go) | Basic auth: local/LDAP password **or** user token |
| npm | Also `Authorization: Bearer <user token>` (`.npmrc _authToken`) |
| Docker | `/v2/` returns `WWW-Authenticate: Bearer realm=".../auth/token"` → client sends Basic to `/auth/token` → short-lived JWT (5 minutes) with scope `repository:<repo>/<name>:pull,push` |

**Hot path:** CLIs send Basic on every request, so:
- **User token** has the form `rsg_<32 random bytes>`. DB stores `sha256(token)`; lookup by hash, in-memory cache 60 seconds. No slow hash, since the token already has high entropy.
- **Local password** (argon2id) and **LDAP bind**: run only on cache miss. Successful authentication results are cached 5 minutes, keyed by `hmac(username + password)`.
- All authentication caches carry `security_generation` (an in-process counter, single node). Revoking a token, locking a user or changing roles bumps it after the change commits, so it takes effect on the next request. Details: [008](../008-m3-security/spec.md).
- Users from OIDC, SAML, LDAP are created or updated on first login (JIT); groups are mapped to roles.

### 7.2 Authz
- **Effective privileges** of a user = flattened nested roles (cycles detected on save). Result cached per user, invalidated when `security_generation` is bumped.
- **Privilege types:** `repo` (actions on a repo name/pattern + format, with an optional content scope), `repo-admin`, `system`, `wildcard`.
- **Actions:** `browse`, `read`, `add`, `edit`, `delete` on a repo; `*` for admin.
- **Content scope:**
  - Hand-written parser (lexer + recursive descent), produces an AST.
  - Used in 2 places:
    - `Eval(ast, ContentAttrs)`: in-memory, per request.
    - `ToSQL(ast)`: generates a parameterized `WHERE`, used by browse/search to filter in the DB.
  - Restricted grammar (fixed attributes, comparisons with literals only), so `ToSQL` is safe.
  - `=~` is translated to `~ '^(...)$'` in Postgres.

### 7.3 Secrets at rest
- Secret fields in `setting` and `repository.config` are encrypted with AES-256-GCM using `secret_key` from `rsg.yaml` (or env). These fields include: LDAP bind password, OIDC client secret, SAML private key, S3 key, upstream credentials and outbound proxy credentials.
- API and UI never return secret values, only allow overwriting them.
- The Docker JWT signing key (Ed25519) is generated on first startup, then stored encrypted in `setting`.
- Index signing keys (`signing_key`: RSA 041, OpenPGP 042 for apt and yum) keep the private key sealed the same way; the API returns only the public part.

## 8. Supply chain security

### 8.1 Intel data loading
- **OSV source.** Each ecosystem has 1 file `https://storage.googleapis.com/osv-vulnerabilities/<Ecosystem>/all.zip`, with `<Ecosystem>` ∈ `Maven`, `npm`, `PyPI`, `Go`.
- **Online and air-gapped share one processing path:**
  ```
  Online:      job downloads all.zip via outbound proxy ─┐
  Air-gapped:  admin uploads all.zip via UI/API ─────────┴─► Loader(source, ecosystem, zip)
  ```
- **Loader** replaces the full snapshot of an ecosystem in 1 transaction:
  1. Stream each JSON file in the zip, skip records with `withdrawn`.
  2. Normalize:
     - `kind = malicious` if the ID starts with `MAL-`, otherwise `vulnerability`.
     - Package name: normalized per module.
     - Severity: from the `CVSS_V3`/`CVSS_V4` vector (compute base score), else `database_specific.severity` (GHSA convention), else `UNKNOWN`.
  3. Compare `(id, modified)` against the existing data to count added/updated/removed, then replace the `(source, ecosystem)` records in `advisory` and `advisory_affected` (delete + `COPY`).
  4. Write `intel_snapshot`, bump the in-process intel generation, enqueue the re-evaluation job (M14).
- Because of full replacement, records withdrawn from the source disappear automatically. On sync failure the transaction rolls back and old data is kept.
- **No readiness gate:** repositories serve before any data is loaded; a check matches what is loaded at that moment (048).

### 8.2 Version matching
Each `advisory_affected` has `versions[]` (explicit list) and/or `ranges[]` (`introduced`/`fixed`/`last_affected` events). A version is affected if it is in `versions[]` **or** falls within a range:
- `SEMVER` (npm, Go): semver comparison.
- `ECOSYSTEM`: use the ecosystem comparer: Maven (`go-mvn-version`), PyPI (PEP 440, `go-pep440-version`), npm/Go (semver).
- `GIT`: ignored, since the gateway has no commit hash.

**Hot path:** `advisory_affected` has an index on `(ecosystem, package_name)`.
- Each package usually has only a few advisories. They are loaded and kept in an in-memory LRU, keyed by `(generation, ecosystem, name)`.
- An npm packument with thousands of versions costs only about `versions × ranges` in-memory comparisons, with no per-version DB query.

### 8.3 Policy evaluator

```
Check(repo, coord) → Decision{Allow bool, Warn bool, Reasons []Reason}

1. advisories = intel.Lookup(ecosystem, name, version)
2. Has MAL-*  → BLOCK, unless a matching exception exists
3. Repo has whitelist enabled and coord matches no entry → BLOCK
4. Iterate rules applying to the repo (repo rules + global rules):
     condition: malicious | severity ≥ threshold | fix available/not available
       severity UNKNOWN: rule option include_unknown, default false (does not trigger severity rules, still shown on dashboard)
     → BLOCK or WARN, unless a matching exception exists (advisory, package, version range)
5. Default ALLOW
```

- Whitelist, rules and exceptions are kept in memory, reloaded after every change (single node, 054).
- Expired exceptions automatically stop matching.
- Whitelist enforcement is the repository's `whitelist_enabled` setting; entries live in `whitelist_entry`.
- **Payload-level** BLOCK/WARN decisions are written to the audit log (`format.Services.Enforce`). Version filtering in metadata is not audited (too many), only counted via metrics.

### 8.4 Re-evaluation and dashboard
- **Job `intel-reevaluate`** runs after each data load:
  - Iterates the components currently in repos, recomputes findings, writes to the `finding` table.
  - Raises an alert when a new `malicious` finding appears.
- **Quarantine** takes effect automatically: Check runs on every request, so a component just flagged MAL is blocked on the next download.
- **Repository risk overview:** aggregated from `finding` by repo and severity.
- **Malware exposure report:** `finding(kind = malicious)` JOIN `download_log`, showing who downloaded, when, from which repo.
- **`download_log`:** partitioned by month; the daily `db-maintenance` task drops whole months older than the `retention` setting (default 6 months besides the current one; 0 keeps everything). Spec 053.

## 9. Upstream fetcher
- **One `http.Client` per proxy repo**, including:
  - global outbound proxy and non-proxy hosts (`http.Transport.Proxy`);
  - truststore (system + additional CAs);
  - the repo's upstream authentication;
  - timeout, retry with backoff for network errors or 5xx.
- **Upstream path filter:** per proxy repo (`proxy.path_filter`: `allow` or `block` + globs); a filtered path is never requested upstream.
- **Negative cache:** in-memory `(repo, path) → expiry` for the repo's negative TTL.
- **Circuit breaker:** 5 consecutive errors → repo enters `circuit_open`, serves from cache only. After a cooldown (30 s doubling to 10 min) the next request is a trial; success closes the circuit. Details: [010](../010-m5-upstream/spec.md).
- **Singleflight:** concurrent requests for the same `(repo, path)` trigger only 1 upstream fetch (see 5.1).

## 10. Tasks and jobs
- **`task` table:** task definitions, cron schedule, config.
- **`job` table:** individual runs.
- **Scheduler** is a goroutine that enqueues a job when a task is due.
- **Worker pool** picks jobs with `SELECT … FOR UPDATE SKIP LOCKED`, records status, log and errors.
- **Startup:** jobs still `running` belong to a dead process (one process runs jobs: the only node or the leader) and are marked interrupted first; then repository moves and pending image scans are queued again.

| Task | Default |
|---|---|
| `intel-sync` (per ecosystem) | every 6h, online |
| `intel-reevaluate` | after each load |
| `cleanup` (per repo policy) | daily |
| `docker-gc`: expire abandoned upload sessions; delete layers no longer referenced by any manifest (per hosted or proxy repo); images go with the tags cleanup removes (036) | daily |
| `blob-gc` | daily |
| `repo-move-blobstore` | manual |
| `db-maintenance`: monthly partitions, expired sessions, download history retention (053) | daily |
| `docker-scan` (one image manifest, 030, 031) | queued on push, first pull, re-evaluation and rescan; pending scans without a job are queued again at startup |
| `scanner-db-sync`: download the image scanner databases (spec 031) | daily 03:00, first run 5 minutes after the first start |
| `docker-rescan-all` | after a new scanner database |

Notifications ([038](../038-notifications/spec.md)) do not use the job queue: triggers on `audit_log`, `alert` and `job` fill the `notification_event` outbox, and a loop in every gateway process (`internal/platform/notify`, every 5 s, `SKIP LOCKED`) expands it into `notification_delivery` rows and sends them, so a failing delivery never shows up as a failed job.

## 11. Postgres schema (abridged)

```sql
-- storage
blob_store(id, name UNIQUE, type /*file|s3*/, config JSONB)
blob(store_id, sha256, size, created_at, last_touched, PRIMARY KEY (store_id, sha256))

-- repository
repository(id, name UNIQUE, format, type /*hosted|proxy|group*/, blob_store_id,
           status /*active|offline|moving|circuit_open*/, config JSONB
           /* upstream, auth upstream, TTL, overwrite policy, version policy, whitelist_enabled, ... */)
group_member(group_id, member_id, position, PRIMARY KEY (group_id, member_id))

-- content
component(id, repo_id, namespace, name, version, created_at,
          UNIQUE (repo_id, namespace, name, version))
asset(id, repo_id, path, component_id NULL, kind /*metadata|artifact*/,
      store_id, sha256, size, content_type, created_at, last_verified, last_downloaded,
      upstream_etag, upstream_modified /*051*/, UNIQUE (repo_id, path), FOREIGN KEY (store_id, sha256) REFERENCES blob)
docker_upload(id UUID, repo_id, name, local_path, size, started_at)

-- security
users(id, username UNIQUE, source /*local|ldap|oidc|saml*/, password_hash NULL, email, status,
      provider_id NULL, external_id NULL, UNIQUE (provider_id, external_id))
user_token(id, user_id, name, token_hash UNIQUE, hint, scopes JSONB, expires_at, created_at, last_used_at)
role(id, name UNIQUE, description)
role_child(role_id, child_id);  role_privilege(role_id, privilege_id);  user_role(user_id, role_id, managed)
auth_provider(id, name UNIQUE, type /*ldap|oidc|saml*/, enabled, position, config JSONB /* secrets sealed */, default_roles)
auth_group_mapping(provider_id, group_name, role_id)
privilege(id, name UNIQUE, type /*repo|repo-admin|system|wildcard*/,
          attrs JSONB /* repo, format, actions, paths, pattern */)
content_scope(id, name UNIQUE, expression)
signing_key(id, name UNIQUE, kind /*rsa|openpgp*/, private /* sealed PEM or armored key */, public, fingerprint, created_at)
session(id_hash PK, user_id, created_at, last_seen_at, expires_at)
setting(key PRIMARY KEY, value JSONB)  -- ldap, oidc, saml, outbound proxy, truststore, ...

-- intel
intel_source(id, name, type /*osv*/, mode /*online|import*/, schedule, config JSONB)
intel_snapshot(id, source_id, ecosystem, loaded_at, file_sha256, record_count,
               added_count, updated_count, removed_count, status, error)
advisory(source_id, id, ecosystem, kind /*vulnerability|malicious*/, aliases TEXT[], summary,
         severity /*LOW|MEDIUM|HIGH|CRITICAL|UNKNOWN*/, cvss_score NUMERIC, published, modified,
         PRIMARY KEY (source_id, ecosystem, id))
advisory_affected(source_id, advisory_id, ecosystem, package_name, versions TEXT[], ranges JSONB, has_fix BOOL)
  INDEX (ecosystem, package_name)

-- policy
whitelist_entry(id, repo_id, package_pattern, version_range NULL, created_by, created_at)
policy_rule(id, name, repo_id NULL /*NULL = global*/, condition JSONB, action /*block|warn*/, enabled, scope /*packages|images|all*/)
policy_exception(id, repo_id NULL, ecosystem, package_name, version_range NULL, advisory_id NULL,
       reason, approved_by, expires_at, created_at)
finding(repo_id, component_id, advisory_id, kind, severity, package NULL /*image findings*/, first_seen, PRIMARY KEY (repo_id, component_id, advisory_id))
image_scan(repo_id, digest, status /*pending|scanned|no-data|unsupported|failed*/, result JSONB, error, scanned_at, PRIMARY KEY (repo_id, digest))

-- lifecycle, operations
cleanup_policy(id, name, format, last_downloaded_days, published_days, path_regex);  cleanup_policy_repo(policy, repository)
task(id, type, name, schedule, config JSONB, enabled)
job(id, task_id NULL, type, payload JSONB, status, run_at, started_at, finished_at, error, log TEXT)
audit_log(id, ts, actor, action, target_type, target_id, details JSONB)          -- partitioned by month
download_log(ts, repo_id, component_id, asset_id, user_id, client_ip)            -- partitioned by month
```

## 12. Configuration, deployment, observability
- **`rsg.yaml` holds only bootstrap settings:** listen addr, TLS cert/key (optional), trusted proxy list (`X-Forwarded-*`), Postgres DSN, data directory (temp files, Docker uploads), initial admin, image scanner binary (`scanner.trivy` / `RSG_TRIVY`, default `trivy` from `PATH`), content check workers of a rebuild (`maintenance.content_check_workers` / `RSG_CONTENT_CHECK_WORKERS`, default 5, spec 052), replicas (`cluster.enabled`, `node_name`, `advertise_url`, spec 054).
- All other configuration lives in the DB, managed via UI or API, and is recorded in the audit log.
- **Packaging:** distroless image, non-root user; Helm chart with 1 replica and a PVC for the data directory (and file blob store), or `replicaCount > 1` (spec 054: per-pod `emptyDir`, shared blob store, PodDisruptionBudget); external Postgres.
- **Observability:**
  - `/metrics` (Prometheus):
    - `rsg_http_requests_total` and `rsg_http_request_duration_seconds` by route (the mux pattern), method and status;
    - `rsg_proxy_cache_requests_total{repository, result}`, result one of hit, miss, stale, not_found, negative, error; `rsg_upstream_bytes_total{repository}`;
    - `rsg_policy_decisions_total{format, action}` for block and warn;
    - intel data age per ecosystem, findings, open alerts, jobs run by type and result;
    - the Go runtime and process collectors (memory, goroutines, threads, open handles).
  - `/readyz`: checks DB and blob store; on a standby, that a leader is known. `/leaderz`: 200 on the leader, 503 on a standby; `rsg_leader` gauge (spec 054).
  - A request that fails because the database cannot be reached answers 503, not 500, so clients and load balancers retry (`db.Status`).
  - JSON logs (`log/slog`). The first line of a start, `starting`, carries the version; `rsg -version` prints it ([072](../072-release/spec.md)).

### 12.1 File scope: everything stays inside the project / `data_dir`

**Runtime (`rsg`):** every file the application writes lives under `data_dir` (default `./data`). The application does not use the system temp directory.

```
data/
  tmp/        temp files (upstream fetch, OSV import, ...)
  uploads/    Docker upload sessions
  blobs/      default file blob store (other blob stores configure their own path); blobs/.tmp: its temp files
  scanner/    image scanner databases (db/, java-db/) and cache; the scanner runs in scanner/work
```

- Never call `os.TempDir()`. Every `os.CreateTemp` / `os.MkdirTemp` passes the `data/tmp` directory.
- At startup, `main` sets `TMPDIR`, `TMP`, `TEMP` = `data/tmp`, as a safety net for any library that uses `os.TempDir()`.
- Multipart uploads (PyPI `twine`) are read with `r.MultipartReader()` and streamed straight into the blob store. No `ParseMultipartForm`, since it writes temp files to `os.TempDir()`.

Dev environment (tooling, caches, internal repository, dev services): see [003-dev-environment](../003-dev-environment/spec.md).

## 13. Key libraries

| Purpose | Library |
|---|---|
| HTTP, logging | stdlib `net/http`, `log/slog` |
| Web UI | React, Vite, TypeScript, Tailwind CSS v4, Quadra shadcn components (Base UI primitives), lucide icons |
| Postgres, migration | `jackc/pgx/v5`, `pressly/goose/v3` |
| S3 | `aws-sdk-go-v2` (`service/s3`, `feature/s3/transfermanager`) |
| Docker / OCI | `opencontainers/go-digest`, `opencontainers/image-spec` (registry handlers written in-house) |
| Image scanning | Trivy CLI, a separate binary run offline (shipped in the image) |
| Version | `golang.org/x/mod` (semver, module escaping), `Masterminds/semver/v3`, `aquasecurity/go-pep440-version`, `masahiro331/go-mvn-version` |
| CVSS | `pandatix/go-cvss` |
| Auth | `go-ldap/ldap/v3`, `coreos/go-oidc/v3` + `golang.org/x/oauth2`, `crewjam/saml`, `golang-jwt/jwt/v5`, `golang.org/x/crypto/argon2` |
| Config | `go.yaml.in/yaml/v3` |
| Utilities | `golang.org/x/sync/singleflight`, `hashicorp/golang-lru/v2`, `robfig/cron/v3`, `prometheus/client_golang` |

## 14. Implementation roadmap

| Phase | Content |
|---|---|
| 1. Foundation | config, DB, migration, File + S3 blob store, repository CRUD, local auth + user token, basic RBAC, REST API, UI skeleton; **maven, npm** (hosted/proxy/group) |
| 2. Remaining formats | **pypi, go, docker** (with token auth, push/pull, cross-repo mount) |
| 3. Supply chain | intel sync/import, policy evaluator, whitelist, rule, exception, metadata filtering, re-evaluation, repository risk overview, malware exposure report |
| 4. Enterprise | LDAP, OIDC, SAML, content scope, cleanup policy, blob store move, search/browse, audit UI, Helm chart |
| 5. Final phase | Docker image scanning: stored scan results checked on pulls (030); the Trivy CLI with periodically downloaded databases (031) |
