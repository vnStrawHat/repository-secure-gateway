# 024: Content scopes

Status: Done · Updated: 2026-12-02

## Context

Phase 4 item of [005](../005-implementation-plan/spec.md); 001 §5 and 004 S13, F5: a user may be limited to part of a repository (one team's packages). Privileges ([020](../020-access/spec.md)) grant whole repositories; this spec narrows a `repo` privilege to request paths.

## Goals / Non-goals

Goals:
- A `repo` privilege may carry `paths`: up to 50 path patterns. Without `paths` it grants the whole repository, as before.
- Patterns match the repository-relative request path the client uses: `*` matches within one segment, `**` matches any number of segments. Examples: Maven `/com/acme/**`; npm `/@acme/**` (packument and tarballs); PyPI `/simple/acme-*/**` and `/packages/acme-*/**`; Go `/github.com/acme/**`; Docker the image name, `/team-a/**`.
- Enforced on every format request: reads (browse, read) and writes (add, edit, delete), and on Docker token grants per image.
- The privilege dialog gains a Paths field and a "test a path" box.

Non-goals: filtering the dashboards by scope (they need the global `policy:read`); scopes on `repo-admin` or wildcard privileges. Shared, named scopes came later in [037](../037-shared-scopes/spec.md).

## Design

- `authz.Perm` gains `Path`. A `repo` privilege with `paths` grants a permission with an empty `Path` (repository-level questions: is the repository visible, may this user try) and a permission with a `Path` only when one pattern matches it. Wildcard and unscoped privileges ignore `Path`.
- The format router checks, after the repository-level check, that the principal may `browse` or `read` the request path; otherwise 403 (401 challenge for anonymous). Upload handlers already ask `rc.Can(action)`; it now passes the request path.
- Docker: the token endpoint grants `pull`/`push` on `repository:<repo>/<image>` only when the image path `/<image>` is allowed.
- Group repositories: the request path is matched against privileges for the group, as for any repository.
- Validation (`access`): each pattern starts with `/`, at most 200 characters, no whitespace; `paths` only on `repo` privileges.
- Matcher: `internal/security/authz/pathglob.go`, segment-wise, `**` may match zero segments.
- Reads are checked in the router against the request path; writes are checked by the module against the path it resolves (PyPI uploads post to the repository root, so the check uses `/packages/<project>/<file>`; npm publish requires the body's name to equal the URL's).
- Docker manifests and blobs are looked up under `/<image>/…`, so a token for an in-scope image does not reach another image's content.
- Search, browse (tree and node detail), the component screen and image scans show only content in scope (spec 034). A component shows when one of its stored assets' paths matches. Stored paths are the request paths in every format. The patterns become PostgreSQL regular expressions (`authz.PathRegex`) so totals and paging stay right.

## Tasks

- [x] Spec
- [x] matcher, Perm.Path, router and Docker checks, validation + tests, OpenAPI
- [x] UI: Paths field and test box in the privilege dialog
- [x] dev check; 004/005 updates, Handoff

## Verification

1. `scripts/test.sh -count=1` passes; UI typecheck, tests and build pass.
2. On the dev gateway: a user whose only privilege is `npm-public` read with paths `/is-number/**` reads the `is-number` packument and tarball through `npm-public` and gets 403 for `minimist`.

## Handoff

- Verification 2 passed on the dev gateway (`.tmp/p4clean.sh`): 200, 200, 403.
- UI: the privilege dialog shows Paths (one pattern per line, `repo` type only) with format-specific examples and a "Test a path" box; the browser matcher is a port of `PathMatch` with the same test rows (one known difference: a reversed negated range like `[^z-a]`, test box only). A privilege update replaces all attributes, so the dialog always loads and resends the stored paths.
