# 022: Search and Browse

Status: Done · Updated: 2026-12-02

## Context

Phase 4 item of [005](../005-implementation-plan/spec.md): find stored components across repositories (004 S6) and walk one repository as a tree (004 S6b, Scale rules). Components and assets are stored since M4 (`component`, `asset`, `download_log`, spec [009](../009-m4-repos-api/spec.md)); the component screen (S7) exists since M13.

## Goals / Non-goals

Goals:
- Search across every hosted and proxy repository the caller can see: by name (substring, case-insensitive), by exact version, or by sha256 (exact, 64 hex) which finds files. Facets by format and repository with counts; paging with a total.
- Browse one repository (groups show the merged content of their members): lazy tree namespace → name → version → files, at most 100 children per request with "show more", a name filter scoped to the repository, and a detail pane per node.
- Anonymous callers see only the repositories with anonymous access on (same visibility check as the repositories list).

Non-goals: per-format path segment trees (Maven group segments, Go module path segments: the namespace is one node); status filters in Browse (blocked, malicious): the component screen shows decisions; file delete, view and dedup notes; search by checksum other than sha256; a "go to path" box.

## Design

### Visibility

A repository is visible when `canSee` (the repository list rule) holds. Search covers the visible hosted and proxy repositories and the members of visible groups. A member the caller cannot open is shown as (and links through) the first visible group holding it, in rows and in the repository facet. Nothing outside these appears, not even in facet counts. Content scopes (024) narrow each repository further: only components with an asset path in scope appear, in search, the tree and the detail pane (spec 034). A member seen through several repositories gets the union of their scopes. The detail pane's recent downloads (user, IP) need `policy:read`, as in Malware exposure.

### Index (migration 00011)

`CREATE EXTENSION IF NOT EXISTS pg_trgm` (a trusted extension: the database owner can create it) and `CREATE INDEX component_name_trgm ON component USING gin (lower(name) gin_trgm_ops)`; `CREATE INDEX asset_sha256 ON asset (sha256)`; `CREATE INDEX component_version ON component (version)`. Queries need at least 3 characters (the shortest trigram).

### API

| Route | Permission | Detail |
|---|---|---|
| `GET /api/v1/search?q=&format=&repository=&limit=&offset=` | visibility | `{total, items: [{repository, format, namespace, name, version, created_at, last_downloaded}], facets: {format: [{value, count}], repository: [{value, count}]}, file?}`. `q` of 64 hex chars → `file: {repository, path, size, namespace, name, version}` for the first visible match, plus the component rows of every match. `limit` ≤ 100 (default 50). Facets ignore their own filter; at most 20 repository values. |
| `GET /api/v1/repositories/{name}/tree?namespace=&name=&version=&filter=&limit=&offset=` | visibility | children of the node named by the given coordinates: no coordinate → namespaces (an empty namespace lists names directly), namespace → names, name → versions, version → files. `{total, nodes: [{label, namespace, name, version, path, count, repository, action}]}`; `count` = children below; `repository` = the member holding a version (groups); `action` = a version's decision ([070](../070-browse-decisions/spec.md)). `filter` applies to names (substring) at namespace and name levels. |
| `GET /api/v1/repositories/{name}/node?namespace=&name=&version=&path=&offset=` | visibility | detail pane: folder counts (names, versions, files, bytes); version: files, bytes, downloads (7 d, 30 d, all), last download, created; file: path, size, content type, sha256, created, last downloaded, downloads, blob store, the 10 most recent downloads (time, user, IP), and the fields of [069](../069-file-details/spec.md). |
| `DELETE /api/v1/repositories/{name}/files?path=` | repository `delete` on the path | one stored file of a proxy's cache or of a hosted raw repository ([069](../069-file-details/spec.md)). |

### UI

- `/search`: search box (also in the top bar), facet column (format, repository) with counts, results table (name, version, repository, format, stored, last download) linking to the component screen; "1–50 of N" paging; a sha256 query shows the file card above the results.
- `/browse/:repo`: repository picker (searchable, format filter) when none is chosen; tree on the left (lazy, "Show more (N left)", filter box), detail pane on the right ([068](../068-browse-component/spec.md)). The selected node lives in the URL query.
- Sidebar: Search and Browse at the top, for every signed-in user and for anonymous callers of repositories that allow them. The repository detail header gains a Browse action.

## Tasks

- [x] Spec
- [x] migration, search, tree, node API + tests, OpenAPI
- [x] UI: Search, Browse
- [x] dev check; 004/005 updates, Handoff

## Verification

1. `scripts/test.sh -count=1` passes; UI typecheck, tests and build pass.
2. On the dev gateway: searching `is-` finds `is-number` and `is-odd` in `npm-proxy` with facet counts; a user limited to `npm-*` sees no Maven rows or facets; the sha256 of a cached file finds that file; browsing `maven-public` lists namespaces from its members, expands to versions naming the member, and a file node shows size, checksum and downloads; `EXPLAIN` of a name search uses `component_name_trgm`.

## Handoff

- Verification 2 passed on the dev gateway (`.tmp/p4ops.sh`): `is-` finds `is-number` in `npm-proxy` and `npm-ui-check` with facet counts (`is-odd` is not stored on the dev instance); the sha256 of the cached tarball finds the file; browsing `maven-public` lists 60 root nodes from its members, versions name `maven-central`, a file node shows size, checksum and downloads; with `enable_seqscan=off` the plan uses `component_name_trgm` and `component_version` (the dev data is too small for the planner to prefer them otherwise). The limited-user case is covered by `TestSearchAndBrowse`.
- UI: Search and Browse sit at the top of the sidebar and need a sign-in (the SPA has no anonymous mode; the API serves anonymous callers the repositories that allow them); the top bar has a search box; the tree loads 100 children at a time, not virtualized; no type-ahead for repository facet values beyond the top 20.
