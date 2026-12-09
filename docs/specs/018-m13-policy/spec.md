# 018: M13 Policy

Status: Done · Updated: 2026-12-02

## Context

Thirteenth milestone of [005](../005-implementation-plan/spec.md). Replaces the allow-all evaluator with the real one: whitelist, rules and exceptions over the intel data of [017](../017-m12-intel/spec.md), evaluated in the order of 001 §6.4 and enforced as in 001 §6.5 (002 §8.3). Format modules already call `Policy.Check` on payloads and `Policy.Filter` on metadata, so the call sites stay.

## Goals / Non-goals

Goals:
- Per-repository whitelist (the repository's `whitelist_enabled` setting + entries; package pattern with `*`, optional version range; Docker: image pattern and tag pattern).
- Rules: global or per repository; condition on severity or CVSS threshold, fix availability, `UNKNOWN` severity opt-in; action block or warn.
- Exceptions: package (and optional version range and advisory), repository or global, reason, approver, optional expiry; expired ones stop matching.
- Evaluator: malicious → block unless an exception; whitelist (when enabled) → block unless listed; rules → block/warn unless an exception; else allow. Block decisions on payloads and warn decisions are audited (`policy.block`, `policy.warn`).
- A "why" API for one version (decision, reasons in evaluation order, advisories) and a component API (versions known in a repository with their decision).
- UI: Policy rules (S10), Exceptions (S11), repository Whitelist tab, Component screen (S7: Versions with the why panel, Advisories).

Non-goals: findings, re-evaluation and dashboards (M14); downloads/files/history tabs of S7 (M14 and Phase 4); a self-service exception request flow (open question in 004).

## Design

### Schema (migration 00009)

```sql
whitelist_entry(id, repo_id → repository ON DELETE CASCADE, package TEXT, versions TEXT, created_by, created_at)
policy_rule(id, name UNIQUE, repo_id NULL → repository ON DELETE CASCADE /* NULL = global */,
            min_severity TEXT NULL, min_cvss NUMERIC(3,1) NULL, fix TEXT 'any'|'available'|'none',
            include_unknown BOOL, action 'block'|'warn', enabled BOOL, created_at, updated_at)
policy_exception(id, repo_id NULL → repository ON DELETE CASCADE, format TEXT, package TEXT, versions TEXT,
                 advisory_id TEXT /* '' = any */, reason TEXT, approved_by TEXT, expires_at NULL, created_at)
```
Whether a whitelist is enforced is the repository's `whitelist_enabled` setting (repository config, 002 §11), edited from the Whitelist tab or with the repository. Rule and exception scopes must be hosted or proxy repositories: decisions are made for the member that serves. No rule is seeded: out of the box only malicious packages are blocked.

### Matching

- **Package pattern** (whitelist, exception): matched against the package key (`intel.PackageKey`: maven `group:artifact`, npm `@scope/name`, PyPI normalized name, Go module path, Docker image name); `*` matches any run of characters, including `.`, `:` and `/`. Case-insensitive for PyPI and npm, exact otherwise.
- **Version range** (`versions`): empty or `*` = all; otherwise comma-separated comparators, all of which must hold: `=1.2.3` or `1.2.3`, `>=`, `>`, `<=`, `<`, compared with the format's comparer (Maven, semver for npm/Go, PEP 440 for PyPI). Docker: a tag glob (`*` wildcard), e.g. `3.*`.
- **Rule condition**: an advisory matches when it is not malicious and either its severity ≥ `min_severity` (order LOW < MEDIUM < HIGH < CRITICAL) or its CVSS ≥ `min_cvss` (at least one of the two must be set), and `fix` is `any`, or `available`/`none` matches `has_fix`. `UNKNOWN` severity never meets `min_severity` unless `include_unknown`.

### Evaluator (`internal/supplychain/policy`)

`Engine` implements `policy.Evaluator`. It keeps whitelists, rules and exceptions in memory and reloads them after every change through the API (single node; other nodes reload on restart, the 017 ponytail). `Check(t, coord)`:
1. `matches = intel.Lookup(ecosystem, key, version)` (none for Docker).
2. Each malicious match → block (`MAL-…: malicious package`), unless an exception covers it.
3. Whitelist enabled for the repository and no entry matches → block (`not in the whitelist of <repo>`).
4. Rules of the repository and global rules, enabled, each match not covered by an exception → block or warn (`<ID> (<severity>): rule <name>`); block wins.
5. Allow.
An exception covers a match when repository (or global), format, package pattern, version range and advisory (or any) all match and it has not expired. `Filter` runs `Check` per version (the package's advisories are read once: the 017 lookup cache).

Decisions carry `Reasons []string` and, for the why API, `Steps []Step{Check, Result, Detail}` in evaluation order.

### Enforcement and audit

A shared `format.Services.Enforce(r, rc, holder, coord) (Decision, error)` runs `Check` for payload downloads and audits block and warn decisions (`policy.block` / `policy.warn`, target the component, details: repository, coordinate, reasons). The five payload call sites (maven, npm, PyPI, Go, Docker manifests by tag, and by digest through the tags that lead to it, spec 034) use it and write the 403 with the reasons. Metadata filtering is not audited (002 §8.3). Block and warn decisions are also counted in `rsg_policy_decisions_total{format, action}` (spec 033).

### API (`system:policy:read` / `edit`; `policy` added to `/me` system areas)

| Route | Detail |
|---|---|
| `GET/POST /api/v1/policy/rules`, `PUT/DELETE /api/v1/policy/rules/{id}` | `{name, repository?, min_severity?, min_cvss?, fix, include_unknown, action, enabled}`; audited |
| `GET/POST /api/v1/policy/exceptions`, `DELETE /api/v1/policy/exceptions/{id}` | `{repository?, format, package, versions, advisory_id, reason, expires_at?}`; `approved_by` = the caller; list has `?expired=true`; audited |
| `GET/PUT /api/v1/repositories/{name}/whitelist` | `{enabled, entries: [{package, versions}]}` replaced as a whole (sets `whitelist_enabled`); hosted and proxy only; audited |
| `GET /api/v1/policy/check?repository=&namespace=&name=&version=` | decision, reasons, steps, advisories (needs repository read) |
| `GET /api/v1/repositories/{name}/components?namespace=&name=` | versions stored in the repository (or its members) with their decision; package advisories, each with the stored versions and the version ranges it affects ([070](../070-browse-decisions/spec.md)) |

### UI

Sidebar group Security: Intel sources, Policy rules, Exceptions. Repository detail: Whitelist tab (proxy and hosted). Component screen `/repositories/<repo>/components?namespace=&name=`: header (coordinate, repository, whitelist state), Versions table with decision badges and a why panel (steps in order, next step: use an allowed version or ask security for an exception), Advisories tab; "Add exception" for users with `policy:edit`. A "Check a version" form on the repository Overview opens it.

## Tasks

- [x] Spec
- [x] matching (pattern, version ranges, rule condition) + tests
- [x] migration, store, engine, Decide + audit, API + tests
- [x] UI: rules, exceptions, whitelist tab, component screen
- [x] wiring; F1 with mvn, npm, pip and go; Docker whitelist; 002/004/005 updates, Handoff

## Verification

1. `scripts/test.sh -count=1` passes; UI typecheck, tests and build pass.
2. With real intel loaded: for each of mvn, npm, pip and go, a known vulnerable version is filtered from metadata once a rule blocks its severity, the resolver picks an allowed version, a direct download of the blocked version answers 403 with the advisory ID; an exception lets it through; whitelist on → an unlisted package is blocked; Docker whitelist with a tag pattern blocks other tags.

## Handoff

- Done. F1 reproduced on the dev gateway with real intel and a global rule `block-high` (severity ≥ HIGH):
  - npm: `minimist@1.2.5` → `ETARGET` (filtered from the packument); `<=1.2.6` resolves to 1.2.6; the 1.2.5 tarball → 403 `GHSA-xvch-5gv4-984h (CRITICAL): rule block-high`.
  - Maven: `log4j-core:2.14.1` jar refused (pom still served, jar already cached: quarantine), 2.24.3 downloads, `maven-metadata.xml` no longer lists 2.14.1. Note: with the rule on, `mvn dependency:get` itself fails because the plugin's own old dependencies (velocity 1.7, commons-beanutils 1.7.0) have HIGH advisories; the check warmed the plugin cache with the rule off first. Expect this with strict rules on fresh build machines; exceptions or a narrower rule solve it.
  - pip: every `requests<2.20` is filtered (HIGH advisories), `requests>=2.20,<2.21` picks 2.20.1.
  - go: `golang.org/x/text@v0.3.7` → zip 403 and absent from `@v/list`; v0.21.0 downloads (anonymous access enabled for the check, then disabled again: the go command refuses credentials over http).
  - An exception for minimist 1.2.5 made the tarball 200, removing it 403 again; whitelist on `npm-proxy` (`is-number`, `minimist >=1.2.6`) served those and blocked `left-pad` ("not in the whitelist"); Docker whitelist on `docker-hub` (`alpine` `3.*`): `alpine:3.20` pulled, `alpine:latest` and `busybox:1.36` refused at the manifest. Every refusal wrote a `policy.block` audit row.
  - UI screens (rules, exceptions, whitelist tab, component screen with the why panel) checked in headless Chrome against that data. In Git Bash, pass `MSYS_NO_PATHCONV=1` to scripts whose arguments start with `/`.
- Next: M14 (findings and dashboards), spec 019.
