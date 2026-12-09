# 008: M3 Security core

Status: Done · Updated: 2026-12-02

## Context

Third milestone of [005](../005-implementation-plan/spec.md). Implements 002 §7 (authn, authz) for local users, plus the audit log. Builds on M2 ([007](../007-m2-blob-jobs/spec.md)); `internal/security/secret` from M2 already covers 002 §7.3.

## Goals / Non-goals

Goals:
- Local users with argon2id passwords; initial admin on first start.
- User tokens `rsg_…` and cookie sessions; Basic, Bearer and cookie authentication on every request.
- Nested roles, the four privilege types, an authz checker; caches that a security change invalidates on the next request.
- Audit log (monthly partitions) for every security event.
- A few `/api/v1` routes so the exit criteria can be checked with curl: sign in/out, `me`, own tokens, own password.

Non-goals: user/role/privilege CRUD API and the REST error model, OpenAPI (M4); LDAP, OIDC, SAML, content scopes, audit UI (Phase 4); Docker bearer tokens (M11); token scope enforcement (M8, with S15); sign-in throttling (open item below).

## Design

### Packages

| Package | Owns |
|---|---|
| `internal/security/authz` | `Privilege`, `Perm`, matching, effective privileges of a user (nested roles flattened, cached per generation), role-children update with cycle check |
| `internal/security/auth` | passwords, tokens, sessions, the authentication cache and `Generation`, initial admin, `Middleware`, the M3 `/api/v1` routes |
| `internal/security/audit` | `Write(ctx, q, Entry)` into `audit_log` |
| `internal/platform/db` | `EnsureMonthlyPartitions(ctx, pool, table, ahead)` |

### Schema

Migrations `00004_security.sql` (users, user_token, session, privilege, role, role_child, role_privilege, user_role, built-ins) and `00005_audit.sql` (`audit_log`, range-partitioned by `ts`). Built-ins: privilege `all` (wildcard `*`), privilege `repo-all-read`, role `admin` → `all`. Anonymous access is a repository setting ([049](../049-repo-anonymous/spec.md)).

### Permissions (`internal/security/authz`)

A permission asked for by code is a `Perm`; its string form is what wildcard patterns match:

| Type | Fields | String |
|---|---|---|
| `repo` | Format, Repo, Action (`browse`, `read`, `add`, `edit`, `delete`) | `repo:<format>:<repo>:<action>` |
| `repo-admin` | Format, Repo, Action (same actions, on the repo's configuration) | `repo-admin:<format>:<repo>:<action>` |
| `system` | Area (e.g. `users`, `roles`, `settings`, `tasks`, `blobstores`, `audit`), Action (`read`, `edit`) | `system:<area>:<action>` |

Privilege `attrs` per type: `repo` / `repo-admin`: `{"repo": "<glob>", "format": "<format or *>", "actions": [...]}`; `system`: `{"area": "<area or *>", "actions": [...]}`; `wildcard`: `{"pattern": "<glob over the string form>"}`. Globs use `path.Match` (`*`, `?`, `[...]`); action `*` means every action. A privilege grants a `Perm` only when its type matches (wildcard matches any type). Unknown or malformed attrs grant nothing.

```go
type Privilege struct { Name, Type string; Attrs json.RawMessage }
type Perm struct { Type, Format, Repo, Area, Action string }
func (p Perm) String() string
func Allows(privs []Privilege, p Perm) bool
func NewStore(pool *pgxpool.Pool) *Store
func (s *Store) ForUser(ctx context.Context, userID int64, gen uint64) ([]Privilege, error) // user_role, then role_child transitively
func SetRoleChildren(ctx context.Context, tx pgx.Tx, roleID int64, children []int64) error   // ErrCycle if a child reaches roleID
```

`ForUser` / `ForRoles` cache their result keyed by the generation passed in; a different generation reloads. Flattening is one recursive CTE (`UNION` stops on cycles that were inserted by hand).

### Authentication (`internal/security/auth`)

- **Generation:** an in-process `atomic.Uint64` (single node, 002 §0). Every write that changes who someone is or what they may do calls `Bump()` **after its transaction commits**: token revoke, password change, user disabled or deleted, role or privilege change. A lookup reads the generation **before** querying the DB and stores its cache entry under that value, so a lookup racing a revoke can only cache under the old generation. Cache entries are ignored when their generation differs. The same rule applies to the `gen` passed to `authz`.
- **Cache:** an in-process map holding only successful lookups (so its size follows the number of live credentials; cleared if it reaches 10 000). Keys: `t:` + sha256(token) (TTL 60 s), `p:` + HMAC-SHA256(random per-process key, username NUL password) (TTL 5 min), `s:` + sha256(session id) (TTL 60 s). Value: user id, username, generation, expiry of the credential (an entry past it is ignored). Sign-out removes its `s:` key directly.
- **Passwords:** argon2id, PHC string `$argon2id$v=19$m=19456,t=2,p=1$<salt>$<hash>` (16-byte salt, 32-byte key). Verification is constant-time; an unknown username still runs one verification against a dummy hash, so timing does not reveal which users exist. A semaphore (`GOMAXPROCS` slots) bounds concurrent hashing so a burst of bad passwords cannot exhaust memory.
- **Tokens:** `rsg_` + base64url(32 random bytes). DB stores sha256 and the last 4 characters. `last_used_at` is updated on cache miss. Expired tokens and tokens of disabled users fail.
- **Sessions:** cookie `rsg_session` = base64url(32 random bytes), DB stores sha256. HttpOnly, SameSite=Lax, Path=/, Secure when the request is HTTPS (TLS or `X-Forwarded-Proto: https` from a trusted proxy). Lifetime 12 h absolute, 30 min idle (`last_seen_at` refreshed at most once a minute). A random 256-bit id is unguessable, so the cookie carries no HMAC and there is no session signing key.
- **Request authentication (`Middleware`):** in order: `Authorization: Basic` (password is a user token if it starts with `rsg_`, otherwise the local password; with a token the username is ignored, since clients fill it with anything); `Authorization: Bearer rsg_…` (npm); cookie session. Bad Basic or Bearer credentials → 401, never anonymous. `WWW-Authenticate: Basic realm="rsg"` is sent only on client routes (`/repo/…`), so `/api/v1` never opens a browser login dialog. An unknown or expired session cookie is treated as absent and cleared, so a browser with an old cookie can still sign in. No credentials → the anonymous principal if the `anonymous` setting is enabled, else no principal. The principal goes in the request context: `auth.From(ctx) *Principal{UserID, Username, Anonymous, Privs}`.
- **CSRF:** cookie-authenticated unsafe requests are protected by stdlib `http.CrossOriginProtection` (Sec-Fetch-Site / Origin) around `/api/v1/`. It rejects any unsafe request a browser marks as cross-origin; CLIs send neither `Sec-Fetch-Site` nor `Origin` and are unaffected.
- **Initial admin:** at startup, if `users` is empty, create `initial_admin.username` (default `admin`) with role `admin`. Password from `initial_admin.password` / `RSG_INITIAL_ADMIN_PASSWORD`; if empty, a random one is written to `<data_dir>/initial-admin-password` (mode 0600) and the log names the file, never the password.

### M3 routes

| Route | Auth | Does |
|---|---|---|
| `POST /api/v1/session` | none | `{"username","password"}` → sets cookie, 204; bad → 401 |
| `DELETE /api/v1/session` | cookie | deletes the session, clears the cookie, 204 |
| `GET /api/v1/me` | any | `{"username","anonymous","privileges":[names]}`; no principal → 401 |
| `PUT /api/v1/me/password` | user | `{"current","new"}` (new ≥ 12 chars, not starting with `rsg_`, the token prefix) → 204, bumps generation |
| `GET /api/v1/me/tokens` | user | list (id, name, hint, created, expires, last used) |
| `POST /api/v1/me/tokens` | user | `{"name","expires_days"}` → `{"id","token"}` shown once, 201 |
| `DELETE /api/v1/me/tokens/{id}` | user | revoke own token, bumps generation, 204 |

Responses are JSON; errors are `{"error": "<message>"}` until M4 defines the error model.

### Audit (`internal/security/audit`)

```go
type Entry struct { Actor string; ActorID *int64; ClientIP, Action, TargetType, TargetID string; Details any }
func Write(ctx context.Context, q interface{ Exec(...) }, e Entry) error // pool or tx
```

Actions in M3: `auth.login`, `auth.login.failed`, `auth.logout`, `user.create`, `user.password.change`, `token.create`, `token.revoke`. Passwords and tokens never appear in details. Events of a change are written in its transaction; sign-in and sign-out events are best-effort. A failed Basic login is not audited per request (CLIs retry often); session sign-in failures are.

Partitions: `db.EnsureMonthlyPartitions(ctx, pool, "audit_log", 2)` creates `audit_log_YYYY_MM` for this month and the next 2 (idempotent). Called at the end of `db.Migrate` (so every migrated database, test ones included, can insert) and by the daily task `db-maintenance` (`10 0 * * *`), which also deletes expired sessions.

### Config

`initial_admin: {username, password}` in `rsg.yaml`; env `RSG_INITIAL_ADMIN_USERNAME`, `RSG_INITIAL_ADMIN_PASSWORD`.

## Tasks

- [x] Spec, migrations 00004 and 00005
- [x] `internal/security/authz` + tests: matching table per type, wildcard, nested roles 3 deep, cycle rejected, cache reload on new generation (teammate)
- [x] `internal/security/audit`, `db.EnsureMonthlyPartitions` + tests
- [x] `internal/security/auth`: passwords, tokens, sessions, cache, middleware, initial admin, routes + tests (revocation on next request with a warm cache, disabled user, expired token, stale cookie, anonymous, CSRF)
- [x] wiring in `cmd/rsg`, `db-maintenance` task, config
- [x] update 002 §7.1 and §7.3 (no session HMAC or signing key), §11 (session, user_token columns), 005, Handoff

## Verification

1. `scripts/test.sh -count=1` passes.
2. Manual: start `rsg`; initial admin password in `data/initial-admin-password`; `curl -u admin:<pw> /api/v1/me` → 200; create a token; `curl -H "Authorization: Bearer <token>" /api/v1/me` → 200; revoke it; the next request → 401. `audit_log` holds the login, token create and revoke rows.

## Open items

- Sign-in throttling (per user + IP) and lockout policy: decide before M8 exposes the sign-in page. Today a burst of wrong Basic passwords queues on the hashing semaphore (which ignores request cancellation) and delays real sign-ins.

## Handoff

- Done. `scripts/test.sh` passes; manual check: initial admin password in `data/initial-admin-password`, password and Bearer token reach `/api/v1/me`, the revoked token gets 401 on the next request, `audit_log` holds `user.create`, `token.create`, `token.revoke`; partitions for 3 months exist; tasks `blob-gc` and `db-maintenance` seeded.
- `authz` choices: format and area match exactly or `*`; repo and wildcard use `path.Match`, whose `*` does not cross `/` (repo names have no `/`); unknown extra attrs keys are ignored; `SetRoleChildren` writes then checks, so the caller rolls back on `ErrCycle`; two concurrent transactions could each add half a cycle (flattening still terminates; lock `role_child` in the M4 role API).
- `auth` API for later milestones: `Service.Middleware(challenge)` (use `true` on client routes), `auth.From(ctx)`, `Principal.Can(authz.Perm)`, `Service.Bump()` after any security change commits, `audit.Write(ctx, pool or tx, Entry)`.
- Next: M4 (repositories and API), new spec 009.
