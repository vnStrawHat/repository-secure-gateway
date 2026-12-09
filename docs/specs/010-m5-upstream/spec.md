# 010: M5 Upstream fetcher

Status: Done · Updated: 2026-12-02

## Context

Fifth milestone of [005](../005-implementation-plan/spec.md). Implements 002 §5.1 step 7 and §9: how a proxy repository gets content from its upstream. Builds on M4 ([009](../009-m4-repos-api/spec.md)). Format modules (M6+) call it; this milestone tests it directly.

## Goals / Non-goals

Goals:
- Global outbound settings: HTTP(S) proxy with non-proxy hosts, proxy credentials, extra trusted CAs; editable through the API.
- One HTTP client per proxy repository (outbound settings + the repo's upstream credentials), with retry for network errors and 5xx.
- `Fetch`: cached asset within its TTL, else one upstream call per `(repo, path)` however many requests wait (singleflight), stored through the asset store.
- Negative cache, per-repo path filter, circuit breaker, stale-on-error.

Non-goals: format-specific URL handling and metadata rewriting (M6+); streaming the first response while it downloads (tee, see Open items); Docker upstream token flow (M11).

## Design

### Packages

| Package | Owns | Built by |
|---|---|---|
| `internal/repository/upstream` | `Outbound` settings, transport, `Fetcher` (TTL, singleflight, negative cache, breaker, path filter, stale-on-error) | outbound: lead; fetcher: teammate |
| `internal/repository/repo` | `Proxy.PathFilter`, `Store.SetStatus` | lead |
| `internal/api` | `GET/PUT /api/v1/settings/outbound` | lead |

### Outbound settings (`setting` key `outbound`)

```go
type Outbound struct {
    ProxyURL    string   `json:"proxy_url"`     // http(s)://host:port; empty = direct
    NoProxy     []string `json:"no_proxy"`      // hosts, .domain suffixes, CIDRs (same rules as NO_PROXY)
    Username    string   `json:"username,omitempty"`
    Password    string   `json:"password,omitempty"` // write-only, sealed in DB
    PasswordSet bool     `json:"password_set"`
    CAPEM       string   `json:"ca_pem,omitempty"`   // extra trusted CAs, added to the system pool
}
func LoadOutbound(ctx, pool, box) (Outbound, error)          // missing row = zero value
func SaveOutbound(ctx, pool, box, o Outbound, ev audit.Entry) error // validates; empty password keeps the stored one; empty username clears both
func (o Outbound) Transport() (*http.Transport, error)       // proxy func + RootCAs + timeouts
```

- The proxy function is `golang.org/x/net/http/httpproxy` with `HTTPProxy = HTTPSProxy = ProxyURL` and `NoProxy` joined; credentials go into the proxy URL. Process env proxy variables are **not** used: outbound behaviour is configured in the product, not inherited from the host.
- Transport timeouts: dial 10 s, TLS handshake 10 s, response header 60 s, idle 90 s; no total timeout (large artifacts).
- API: `GET /api/v1/settings/outbound` (`system:settings:read`), `PUT` (`system:settings:edit`, audited as `settings.outbound.update`). A save calls `Fetcher.SetOutbound`, which rebuilds every client.

### Repository additions

- `Proxy.PathFilter *PathFilter` with `{"mode": "allow" | "block", "patterns": ["org/example/**", "*.pom"]}`. Patterns match the path inside the repo without the leading `/`; `*` matches within one segment, `**` across segments. `allow` = only matching paths go upstream; `block` = matching paths never do. Validation: mode known, 1..100 patterns, each compiles.
- `Store.SetStatus(ctx, name, status string) error` for `active` / `circuit_open` (no audit row: a system state, logged instead).

### Fetcher contract

```go
var (
    ErrNotFound    = errors.New("not found upstream")      // 404 now or within the negative TTL
    ErrBlocked     = errors.New("blocked by path filter")
    ErrUnavailable = errors.New("upstream unavailable")    // error and no cached copy
)
type Request struct {
    Repo  *repo.Repository // type proxy
    Path  string           // inside the repo, starts with "/"
    Kind  string           // "metadata" (metadata TTL) | "artifact" (content TTL)
    Coord *asset.Coord     // stored with the asset
    URL     string         // fetched instead of proxy URL + Path (files an index lists elsewhere)
    Accept  string         // Accept header (registry manifests)
    Check   Check          // verified before the store (spec 032)
}
type Check struct {
    Want    Digests                                               // known before the download (Docker digest, PyPI index sha256)
    Sidecar string                                                // upstream checksum file (Maven: path + ".sha1")
    Expect  func(ctx context.Context, leaf *repo.Repository) Digests // digests the leaf's index states (npm: packument dist)
}
type Digests struct{ SHA1, SHA256, SHA512 string }             // hex; empty = not checked
type Result struct { Asset *asset.Asset; Stale bool } // Stale: served from cache after an upstream error
func NewFetcher(log *slog.Logger, repos *repo.Store, assets *asset.Store, blobs *blob.Manager, out Outbound) *Fetcher
func (f *Fetcher) Fetch(ctx context.Context, req Request) (Result, error)
func (f *Fetcher) SetOutbound(o Outbound) error
```

`Fetch` order:
1. Path filter → `ErrBlocked`.
2. Asset in the DB and fresh (`last_verified` + TTL > now; TTL -1 = always fresh) → return it.
3. Negative cache hit → `ErrNotFound`.
4. Breaker open → stale copy if any (`Stale: true`), else `ErrUnavailable`.
5. Singleflight on `repo id + path`. The leader runs with `context.WithoutCancel(ctx)` and a 30 min limit, so waiters still get the result when the first client goes away. GET `<proxy.url>` + path, Basic auth when the repo has upstream credentials, up to 2 retries (backoff 200 ms, 800 ms) on network errors and 5xx.
   - A stale copy with validators (`ETag`, `Last-Modified` of the answer it came from) makes the GET conditional; 304 → `last_verified = now()`, no download (spec 051).
   - 200: body → `blob.Store.Create` of the repo's blob store → `asset.Store.Put` (content type from the response), then its validators. An existing asset is overwritten (refresh).
     - A body that sends nothing for 60 s is aborted (`ErrUnavailable`, "no data for 60s"), so a stalled upstream cannot hold clients for the 30 min flight limit.
     - `Check.Want`: digests known up front must match.
     - `Check.Expect`: the digests the module reads from the leaf's own index (npm: `dist.shasum` and the sha512 `dist.integrity` of the version in the proxy's packument) must match.
     - `Check.Sidecar`: the checksum file is fetched after the body, and a sha1 or sha256 hex digest must match. No checksum file, or one that is not a hex digest, passes.
     - A mismatch means the download is not stored (`ErrUnavailable`, "checksum mismatch"). Only the hashes a check needs are computed.
     - Verification happens before the store, so no request ever sees unverified content. PyPI (index sha256) and Docker (digest) pass theirs as `Check.Want`.
   - 404 / 410: negative cache entry for the repo's negative TTL → `ErrNotFound`. A 404 does not count as a breaker failure.
   - Other status or network error after retries: breaker failure; stale copy if any, else `ErrUnavailable`.
   - 401 / 403 from upstream: `ErrUnavailable` with the status in the error text (credentials problem), counted as a failure.
6. After the flight, waiters read the stored asset. A waiter whose client goes away returns at once, and the flight goes on for the cache.

**Failure reasons (spec 035):** every `ErrUnavailable` is an `upstream.Unavailable` with the repository and a client-safe reason (status, timeout, DNS, refused, TLS, outbound proxy, stalled body, checksum mismatch, circuit open with the time to the next trial). The reason never names the upstream host; the cause, for the log, may. Modules join the errors of all failing members, and the 502 lists every reason.

**Metrics (spec 033):** `rsg_proxy_cache_requests_total{repository, result}` counts each `Fetch` once: hit (fresh copy), miss (fetched and stored), stale (cached copy after an upstream error), not_found (upstream 404), negative (cached 404), error. `rsg_upstream_bytes_total{repository}` counts upstream body bytes. `Fetcher.Collectors()` is registered by `cmd/rsg`.

- **Negative cache:** map `(repo id, path) → expiry`, pruned when it grows past 100 000 entries; dropped for a repo when the repo changes.
- **Breaker (per repo):** 5 consecutive failures → open for a cooldown of 30 s, doubling up to 10 min. When the cooldown ends the next request is a trial: success closes the breaker, failure reopens it. Transitions set the repo status (`circuit_open` / `active`) and log at warn level.
- **Clients:** one per repo, rebuilt when the repo (its cached `*Repository` pointer) or the outbound settings change.
- A time source field (`now func() time.Time`) lets tests move the clock.

## Tasks

- [x] Spec; `repo` path filter + `SetStatus`; `upstream/outbound.go` + tests (proxy used, non-proxy host bypassed, extra CA trusted)
- [x] `upstream` fetcher + tests (teammate): TTL hit/miss, refresh, 20 concurrent → 1 upstream call, leader cancel, negative cache, stale-on-error, breaker open/trial/close with status, path filter, upstream auth
- [x] settings API + OpenAPI, wiring (fetcher built in `cmd/rsg`, handed to format modules from M6)
- [x] live check against the internal registry; 002 §9 / §11 updates, 005, Handoff

## Verification

1. `scripts/test.sh -count=1` passes.
2. Live check (manual, needs the internal network): `MSYS_NO_PATHCONV=1 RSG_LIVE_UPSTREAM_URL=<internal registry base> RSG_LIVE_UPSTREAM_PATH=<a known path> go test -count=1 -run Live ./internal/repository/upstream/` with outbound settings taken from `HTTP_PROXY`/`NO_PROXY`. The file is fetched and stored once; a second fetch is a cache hit. The test skips when the variables are unset (it is a manual check, not a dev service).

## Open items

- Tee (stream to the first client while downloading) is not done: the leader also waits for the commit. Large Docker layers will need it (M11).

## Handoff

- Done. `scripts/test.sh` passes (16 packages). Live check passed both ways: the internal npm registry (a non-proxy host, dialled directly) and a public registry through the corporate proxy; 36 KB packument fetched once, second fetch a cache hit in ~1 ms.
- Git Bash rewrites env values that look like POSIX paths (`/is-number` → `C:/Program Files/Git/is-number`) before a Windows program sees them: prefix such commands with `MSYS_NO_PATHCONV=1`.
- Callers must pass the `*repo.Repository` from `repos.Get` (it carries the sealed upstream password, and its pointer keys the client and negative caches). Returned assets are shared: read-only.
- Fetcher choices: 404/410 count as breaker success; 401/403 are failures wrapped in `ErrUnavailable` (stale copy served if any); breaker state is in memory, so `cmd/rsg` resets `circuit_open` to `active` at startup; a repository write drops every negative-cache entry (new repo pointers).
- Test pools use `pool_max_conns=4`: parallel packages opening hundreds of connections overran the dev container's port forward.
- Next: M6 (Maven), new spec 011.
