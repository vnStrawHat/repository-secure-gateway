# 037: Shared content scopes

Status: Done · Updated: 2026-12-03

## Context

Phase 6 of [005](../005-implementation-plan/spec.md).
- [024](../024-content-scopes/spec.md) narrows a `repo` privilege to path patterns, but the patterns live on each privilege.
- Teams that grant several privileges over the same part of their repositories must keep identical lists in step by hand. For example, one team's `/com/acme/**` and `/@acme/**` appear on a read privilege and on a deploy privilege.

## Goals / Non-goals

Goals:
- A named content scope holds path patterns, and `repo` privileges reference scopes by name.
- Editing a scope changes access at once, for every privilege that uses it.
- A scope in use cannot be deleted. Patterns written on a privilege still work, alone or with scopes.

Non-goals:
- An expression language over coordinates. Path patterns cover every format, because stored paths are request paths (024).
- Scopes on `repo-admin` or wildcard privileges.

## Design

### Schema (migration 00019)

```sql
content_scope(id BIGSERIAL PRIMARY KEY, name TEXT UNIQUE CHECK (name ~ '^[a-z0-9][a-z0-9._-]{0,63}$'),
              description TEXT NOT NULL DEFAULT '', paths TEXT[] NOT NULL, created_at, updated_at)
```

### Privileges

- A `repo` privilege's attributes gain `scopes`: up to 10 scope names, each of which must exist.
- The effective patterns are its own `paths` plus the patterns of its scopes.
- Resolution happens where privileges load, in the authz flatten query:
  - `paths` becomes the union of the privilege's own patterns and its scopes' patterns;
  - `grants`, `Scope` and the SQL filters of 034 stay unchanged.
- A scope name that no longer resolves adds a pattern that matches nothing (`/[]`), so the privilege fails closed and never widens to the whole repository.
- Validation: each scope:
  - holds 1 to 50 patterns, each valid as in 024;
  - has a name like a privilege's and a description of at most 500 characters.
- Every scope change is audited (`content_scope.create|update|delete`) and bumps the security generation, as privilege changes do.
- Deleting a scope that a privilege references answers 409 and names the privileges.
- Creating or updating a privilege locks the scopes it names (`FOR SHARE`), so a concurrent delete waits.

### API

| Route | Permission | Detail |
|---|---|---|
| `GET /api/v1/content-scopes` | roles:read | `[{name, description, paths, privileges}]`; `privileges` lists the referencing privilege names |
| `POST /api/v1/content-scopes` | roles:edit | 201; 422 field errors; 409 duplicate |
| `GET/PUT/DELETE /api/v1/content-scopes/{name}` | roles:read / edit | PUT changes description and paths; DELETE answers 409 while referenced |

The privilege JSON gains `scopes` (array of names).

### UI

- Access gains a "Content scopes" tab next to Privileges (roles:read; edit with roles:edit).
- The tab shows:
  - a table of name, description, patterns and the privileges that use the scope;
  - a create and edit dialog with name, description, patterns one per line, and the "Test a path" box of 024;
  - a delete confirmation, which shows the 409 message.
- The privilege dialog (type `repo`) gains a Scopes multi-select next to Paths. Its help text says the effective patterns are both.

## Tasks

- [x] Migration, access service (scopes CRUD, privilege `scopes`), authz resolution + tests
- [x] API, OpenAPI
- [x] UI: Content scopes tab, privilege dialog Scopes
- [x] Docs: 001 §5, 024, 004, 005; Handoff

## Verification

1. `scripts/test.sh -count=1` passes; UI typecheck, tests and build pass.
2. Unit tests:
   - A privilege with scope `acme` reads `/@acme/ui` and not `/is-odd`.
   - After the scope gains `/is-odd`, the next request reads it.
   - Deleting the scope answers 409.
   - Search shows the newly scoped package.
   - A privilege naming a missing scope reads nothing.
3. `scripts/e2e.sh` passes. Case O7 "content scope" grants through a shared scope.

## Handoff

- Done: `TestSharedScope` and the e2e pass; UI typecheck, tests and build pass.
- Resolution is one SQL expression in `authz` (`flatten`). Code that reads `privilege.attrs` directly sees only the privilege's own `paths`; today only the access service does, to show and edit them.
- The Paths field moved to `web/src/features/access/PathsField.tsx`, shared by the privilege and scope dialogs. The Content scopes tab has not been opened in a browser.
- Next: nothing open.
