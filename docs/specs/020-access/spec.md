# 020: Access administration

Status: Done · Updated: 2026-12-02

## Context

First Phase 4 item of [005](../005-implementation-plan/spec.md). M3 ([008](../008-m3-security/spec.md)) built authentication, the RBAC model and its evaluation, but users, roles and privileges can only be changed in the database. This spec adds their administration API and the Access screen (004 S13 without content scopes), plus the anonymous access setting (the anonymous half of 004 S14) on the Settings screen (S19). LDAP, OIDC, SAML and content scopes are later Phase 4 specs and plug into the same model.

## Goals / Non-goals

Goals:
- Users: list with search, create (local, with password), edit (email, status, roles), admin password reset (local users; ends all their sessions), delete.
- Roles: list, create, edit (description, child roles, privileges), delete; cycles refused.
- Privileges: list, create, edit, delete; types `repo`, `repo-admin`, `system`, `wildcard`.
- Nobody can lock the gateway out (see Lockout).
- Every change is audited and bumps the security generation, so cached privileges, sessions of disabled users and registry tokens follow on the next request.
- UI: Access screen (Users, Roles, Privileges tabs); Settings screen (outbound settings). Anonymous access is a repository setting ([049](../049-repo-anonymous/spec.md)).

Non-goals: external sources and content scopes (later specs), self-registration, password rules beyond the existing one, managing other users' tokens (users manage their own; disabling or deleting a user stops their tokens), restricting what an editor may grant (see Decisions).

## Design

### Package `internal/security/access`

`service.go` (Service, errors), `users.go`, `roles.go`, `privileges.go`, `validate.go`. Each write is one transaction with its audit entry; after commit the service calls the auth generation bump. Errors: `*ValidationError{Fields}` → 422, `*ConflictError{Msg}` → 409, `ErrNotFound` → 404.

Names: usernames `^[a-z0-9][a-z0-9._@-]{0,127}$`; role and privilege names `^[a-z0-9][a-z0-9._-]{0,63}$`. Passwords: the existing rule (at least 12 characters, not starting with the token prefix `rsg_`), now shared as `auth.CheckPassword`.

Privilege attributes by type:

| Type | Attributes |
|---|---|
| `repo` | `repo` (name glob), `format` (one of the five or `*`), `actions` ⊆ browse, read, add, edit, delete, `*` |
| `repo-admin` | `repo`, `format`, `actions` ⊆ read, edit, `*` |
| `system` | `area` (repositories, blobstores, settings, users, roles, audit, tasks, intel, policy or `*`), `actions` ⊆ read, edit, `*` |
| `wildcard` | `pattern` (glob over `system:<area>:<action>` and `<type>:<format>:<repo>:<action>`) |

### Lockout

- Built-in roles and privileges keep their names and cannot be deleted. The built-in `admin` role's privileges and children cannot change; built-in privileges cannot change.
- At least one active user must hold `admin` (directly or through a child role). Every user or role change that could remove the last one (disable, delete, role change, role delete, child-link change) takes `SELECT … FROM role WHERE name = 'admin' FOR UPDATE` first, then counts holders inside the transaction, so two concurrent demotions cannot both pass.
- A user cannot disable or delete themself.

### API

| Route | Permission | Detail |
|---|---|---|
| `GET /api/v1/users?q=` | users:read | `[{username, source, email, status, roles, created_at, last_login_at}]` |
| `POST /api/v1/users` | users:edit | `{username, password, email, status, roles}` → 201 |
| `GET/PUT/DELETE /api/v1/users/{username}` | users:read / edit | PUT `{email, status, roles}`; DELETE → 204 |
| `PUT /api/v1/users/{username}/password` | users:edit | `{password}` → 204 |
| `GET/POST /api/v1/roles` | roles:read / edit | `{name, description, children, privileges, builtin}` (names) |
| `GET/PUT/DELETE /api/v1/roles/{name}` | roles:read / edit | PUT `{description, children, privileges}` |
| `GET/POST /api/v1/privileges` | roles:read / edit | `{name, type, description, repo, format, area, actions, pattern, builtin}` |
| `GET/PUT/DELETE /api/v1/privileges/{name}` | roles:read / edit | PUT changes everything but the name; deleting one removes it from its roles |

### UI

`/access` with tabs Users, Roles, Privileges: tables, create and edit dialogs, delete confirmations, role and privilege pickers, password reset dialog. `/settings`: Outbound (proxy, no-proxy hosts, CA bundle). Sidebar group Administration: Access, Settings, each behind its read permission.

## Decisions

- `users:edit` and `roles:edit` are admin-equivalent: an editor can grant any role or privilege, including to themself. Grant them only to administrators.

## Tasks

- [x] Spec
- [x] access package, API, tests
- [x] UI: Access, Settings
- [x] wiring; checks; 002/004/005 updates, Handoff

## Verification

1. `scripts/test.sh -count=1` passes; UI typecheck, tests and build pass.
2. On the dev gateway: a role `dev-read` with a `repo` privilege on `npm-*` (browse, read) and a user `dev1` holding it: `dev1` installs through `npm-public` and gets 403 on `maven-public`; removing the role takes effect on the next request; disabling `dev1` makes their token fail; anonymous on with role `anonymous` lets an unauthenticated client read; demoting the last admin is refused.

## Handoff

- UI checked in headless Chrome: Users, Roles, Privileges tabs, create dialogs, Settings (anonymous, outbound); no console errors.
- UI behaviour: role pickers list all roles only with `roles:read` (otherwise only the roles already held, kept on save); the built-in `admin` role's links show disabled and are sent back unchanged; built-in privileges have no edit or delete; Reset password only for `local` users; no delete button on your own row; the session reloads after access changes so the sidebar follows; changing a privilege's type drops actions it does not allow.
- The outbound proxy password is cleared only by emptying the username.
- Verification 2 passed on the dev gateway (`.tmp/p4access.sh`, gitignored): `dev1` with `dev-read` installed `is-odd` through `npm-public` with `npm` and a token, got 403 on `maven-public`; removing the role gave 403 on the next request, restoring it 200; disabling `dev1` made the token answer 401; anonymous off → 401, on → 200, then restored; dropping the last admin's role, disabling oneself and deleting the `admin` role → 409. Audit actions: `user.*`, `role.*`, `privilege.*`, `settings.anonymous.update`; refused changes are not audited.
