# 012: M7 npm

Status: Done · Updated: 2026-12-02

## Context

Seventh milestone of [005](../005-implementation-plan/spec.md); second format module (002 §3.1). Reuses the content services from M6 ([011](../011-m6-maven/spec.md)).

## Goals / Non-goals

Goals:
- npm hosted (`npm publish`, packument kept per package), proxy (packument fetched, filtered, tarball URLs rewritten to the gateway), group (packuments merged, tarballs from the first member).
- Bearer token auth (`.npmrc` `_authToken`, already supported by `auth`), `npm whoami`.
- Policy: `Check` on tarballs, `Filter` on packument versions with dist-tag repair.

Non-goals: abbreviated packument format (the full document is always served), stars/teams/orgs.

## Design

### Packages

| Package | Owns | Built by |
|---|---|---|
| `internal/supplychain/version` | `CompareSemver(a, b string) int`, `IsPrerelease(v string) bool` | teammate |
| `internal/repository/format/npm` `path.go`, `packument.go`, `publish.go` | path parsing, packument model, publish body | teammate |
| `internal/repository/format/npm` `module.go`, `hosted.go`, `read.go` | protocol | lead |

### Paths (inside the repo, already URL-decoded by the router)

| Path | Kind |
|---|---|
| `/name`, `/@scope/name` (clients may send `@scope%2fname`; the router decodes it) | packument |
| `/name/-/name-1.2.3.tgz`, `/@scope/name/-/name-1.2.3.tgz` | tarball |
| `/-/whoami` | whoami |
| `/-/...` anything else | not supported → 404 |

```go
type Path struct {
    Kind    string // "packument" | "tarball" | "whoami"
    Package string // "name" or "@scope/name" (lowercase as given; npm names are lowercase)
    Scope   string // "@scope" or ""
    Name    string // unscoped name
    File    string // tarball file name
    Version string // tarball version (from the file name)
}
func ParsePath(p string) (Path, error)
func (p Path) StoragePath() string // packument: "/" + Scope + "%2f" + Name (or "/name"); tarball: "/" + Package + "/-/" + File
func (p Path) Coord() asset.Coord  // Namespace = Scope, Name, Version
```

The packument storage path is also the upstream path (`@scope%2fname` is what registries expect); the tarball upstream path is `/<package>/-/<file>`.

### Packument (`packument.go`)

Unknown fields are preserved: the document is a `map[string]json.RawMessage` with `versions`, `dist-tags` and `time` decoded for editing.

```go
type Packument struct {
    Raw      map[string]json.RawMessage
    Versions map[string]map[string]any
    DistTags map[string]string
    Time     map[string]string
}
func ParsePackument(b []byte) (*Packument, error)
func NewPackument(name string) *Packument
func (p *Packument) Bytes() []byte
func (p *Packument) AddVersion(v string, manifest map[string]any, now time.Time) // time[v], created, modified
func (p *Packument) Filter(keep func(v string) bool) bool  // drops versions and their time entries; a dist-tag on a dropped version moves to the highest kept non-prerelease version (CompareSemver), or is removed when none
func (p *Packument) RewriteTarballs(url func(file string) string) // versions[v].dist.tarball → url(file name of the original tarball URL)
func Merge(ps []*Packument) *Packument // versions: first member wins per version; time merged; dist-tags: first member's, others added when missing; then tags pointing to absent versions are repaired as in Filter
```

### Publish (`publish.go`)

```go
type Publish struct {
    Name        string
    Versions    map[string]map[string]any
    DistTags    map[string]string
    Attachments map[string][]byte // file name → decoded tarball
}
func ParsePublish(b []byte) (*Publish, error)
```
Validation: `name` present; exactly one version and one attachment; attachment `length` matches; the version's `dist.shasum` (sha1 hex) and, when present, `dist.integrity` (`sha512-<base64>`) match the tarball; the version manifest's `name` equals the package.

### Module behaviour

| Request | hosted | proxy | group |
|---|---|---|---|
| GET packument | stored packument, filtered, tarballs rewritten | fetched (kind metadata), filtered, rewritten | members' packuments, each filtered by its own policy, merged, rewritten |
| GET tarball | stored | fetched (kind artifact) | first member that has it |
| PUT packument | publish | 405 | 405 |
| GET `/-/whoami` | `{"username": ...}` or 401 | same | same |

- **Publish:** needs `repo:npm:<repo>:add` (`edit` when the version exists). Write policy: `deny` → 403; `allow_once` and the version exists → 403 with npm's wording ("cannot publish over the previously published versions"); `allow` replaces. Per package, publishes are serialized with an in-process lock (single node); the stored packument at the packument storage path is read, the version added (`dist.tarball` stored as the gateway-relative file name), dist-tags merged, and written back after the tarball. Audit `content.upload` for the tarball.
- **Tarball URLs** in served packuments: `<scheme>://<host>/repo/<repo>/<package>/-/<file>`, scheme from TLS or `X-Forwarded-Proto` (trusted proxies only), host from the request.
- **Policy:** tarballs → `Check(holder, coord)`; packuments → `Filter` per holding repository before merging.
- Content types: packument `application/json`, tarball `application/octet-stream`.

### Proxied tarball check (spec 032)

A tarball fetched from a proxy's upstream must match `dist.shasum` and the sha512 `dist.integrity` of its version in the same proxy's packument, or it is not stored (502). This keeps a corrupted upstream body from poisoning every later install.

### Registry commands (spec 035)

`unpublish`, `deprecate`, `dist-tag`, `search`, `ping`, `login` (legacy), `logout` and `audit` (answered from the gateway's intel): see [035](../035-proxy-errors-npm-commands/spec.md).

## Tasks

- [x] Spec
- [x] `CompareSemver`, npm path/packument/publish + tests (teammate)
- [x] npm module (hosted, proxy, group, whoami) + tests
- [x] wiring; client check with `npm`; 002/005 updates, Handoff

## Verification

1. `scripts/test.sh -count=1` passes.
2. With `rsg` running: `npm-hosted`, `npm-proxy` (the internal npm registry or the public one through the outbound proxy), `npm-public` (group). In `.tmp/npm/`: a package `@demo/lib-a` published with `npm publish --registry <hosted>` using a project `.npmrc` with `_authToken`; an app depending on it and on `is-number` installs with `npm install --cache .tmp/npm/cache-clean --registry <group>`.

## Handoff

- Done. `scripts/test.sh` passes. Client check (npm 10.9): `npm whoami` and `npm publish` of `@demo/lib-a@1.0.0` to `npm-hosted`, then `npm install` of an app using it and `is-number` through `npm-public` (proxy to the public registry via the outbound proxy); every `resolved` URL in the lockfile points at the gateway.
- npm looks up `_authToken` by the exact registry URL, so a project `.npmrc` needs one `//host/repo/<repo>/:_authToken=` line per repository. A machine-wide `npm_config_registry` env var overrides `.npmrc`; pass `--registry` explicitly when testing.
- `ParsePublish` re-keys the attachment (the client sends `<full name>-<version>.tgz`, with `/` for scoped names) to `<unscoped>-<version>.tgz`. Version keys are not normalised (`v1.0.0` and `1.0.0` are distinct). A publish with a provenance attachment is rejected (exactly one attachment).
- Module tests share `internal/repository/format/formattest` (real DB, blob store, fake upstream, a policy blocking one version).
- Next: M8 (UI shell), new spec 013.
