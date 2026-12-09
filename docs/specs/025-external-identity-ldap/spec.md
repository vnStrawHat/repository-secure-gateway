# 025: External identity and LDAP

Status: Done · Updated: 2026-12-02

## Context

Phase 4 item of [005](../005-implementation-plan/spec.md); 001 §5 asks for LDAP, OIDC and SAML sign-in. This spec builds what the three share (providers, provisioning, group-to-role mapping, deprovisioning, break-glass) and the LDAP provider. OIDC (026) and SAML (027) plug into the same parts. Users, roles and privileges are spec [020](../020-access/spec.md); authentication is spec [008](../008-m3-security/spec.md).

## Goals / Non-goals

Goals:
- Sign-in providers stored in the database, ordered, each enabled or not, with sealed write-only secrets.
- Just-in-time provisioning: the first successful external sign-in creates the user (`source` = provider type, linked to the provider); later sign-ins refresh email and roles.
- Group-to-role mapping per provider plus default roles. Mapped roles are "managed": replaced on every sign-in and recheck; roles an administrator adds by hand stay.
- LDAP: username and password through the UI sign-in and HTTP Basic (build tools), service-account search then user bind, group lookup, TLS (ldaps or StartTLS) trusting the outbound CA bundle.
- Deprovisioning: task `external-recheck` (hourly) disables LDAP users no longer found and resyncs their managed roles; a disabled user's sessions, passwords and tokens stop working (existing rule).
- Break-glass: at least one active **local** user must hold `admin`, so an identity provider outage cannot lock the gateway out.
- API and UI: providers list, create, edit, delete, reorder, test connection (optionally with a user's credentials).

Non-goals: LDAP password change from the gateway; nested LDAP groups beyond what the group filter expresses; syncing users who never signed in; per-provider username prefixes.

## Design

### Schema (migration 00013)

```sql
auth_provider(id, name TEXT UNIQUE, type TEXT /* ldap|oidc|saml */, enabled BOOL, position INT,
              config JSONB /* secrets sealed */, default_roles TEXT[], created_at, updated_at)
auth_group_mapping(provider_id → auth_provider ON DELETE CASCADE, group_name TEXT, role_id → role ON DELETE CASCADE,
                   PRIMARY KEY (provider_id, group_name, role_id))
users + provider_id BIGINT NULL → auth_provider ON DELETE RESTRICT, external_id TEXT NULL   -- UNIQUE (provider_id, external_id), migration 00014
user_role + managed BOOL NOT NULL DEFAULT false
```

A provider with users cannot be deleted (disable it instead).

### Sign-in with a password

`auth` asks local users first. When the username is not a local user, it asks the enabled LDAP providers in `position` order. The first provider whose search finds the user decides: a wrong password there fails the sign-in. On success the user is provisioned or refreshed and the result is cached like a local password (same TTL). OIDC and SAML users cannot use passwords; they use tokens.

Usernames: the typed username, lowercased, must match the user name rule of 020. If it already belongs to a local user, to another provider's user or to another identity of the same provider, or the identity already has an account under another name, the sign-in is refused (no account takeover). Parallel first sign-ins of one user are safe (insert on conflict, then read).

### Provisioning and roles

On each external sign-in and recheck: set email, `external_id` (the LDAP DN), `last_login_at`; compute roles = default roles ∪ roles mapped from the user's groups (group names compared case-insensitively); replace the user's managed `user_role` rows; bump the security generation only when the set changed. A user an administrator disabled stays disabled. Admin edits of a user's roles (020) touch only unmanaged rows.

### LDAP configuration

`url` (`ldap://` or `ldaps://`), `start_tls`, `bind_dn`, `bind_password` (write-only), `user_base_dn`, `user_filter` (default `(uid={username})`, value escaped), `email_attr` (`mail`), `group_base_dn`, `group_filter` (default `(member={dn})`), `group_name_attr` (`cn`), `timeout_seconds` (10). TLS trusts the system pool plus the outbound CA bundle (Settings, spec [010](../010-m5-upstream/spec.md)); there is no option to skip verification. LDAP connections do not use the HTTP proxy.

### API

| Route | Permission | Detail |
|---|---|---|
| `GET /api/v1/auth-providers` | users:read | `[{name, type, enabled, position, config (secrets as *_set), default_roles, mappings: [{group, roles}], users}]` |
| `POST /api/v1/auth-providers` | users:edit | 201; 422 field errors; 409 duplicate |
| `GET/PUT/DELETE /api/v1/auth-providers/{name}` | users:read / edit | PUT keeps name and type; empty secret keeps the stored one; DELETE 409 while users link to it |
| `POST /api/v1/auth-providers/{name}/test` | users:edit | `{username?, password?}` → `{ok, steps: [{step, ok, detail}], user?: {dn, email, groups, roles}}`; never provisions |

All writes audited (`auth_provider.create|update|delete`); sign-ins `auth.login` with `details.provider`.

### UI

Settings gains a Sign-in providers section: ordered list with enable switch, create/edit (type LDAP now; fields above; mapping table group → roles; default roles), delete, Test dialog with optional user credentials showing each step.

## Tasks

- [x] Spec
- [x] migration, provider store, provisioning, LDAP client, auth hook, recheck task, break-glass + tests, OpenAPI
- [x] UI: Sign-in providers
- [x] dev check with an LDAP server container; 002/004/005 updates, Handoff

## Verification

1. `scripts/test.sh -count=1` passes (LDAP tests run against the dev LDAP container when `RSG_TEST_LDAP_URL` is set and skip otherwise; the dev IdP `rsg-idp` serves 026 and 027); UI typecheck, tests and build pass.
2. On the dev gateway with an `osixia/openldap` container: a provider with group `developers` mapped to a role with `npm-*` read; LDAP user `alice` in `developers` signs in to the UI, gets the role, creates a token and installs through `npm-public`; removing her from the group and running `external-recheck` drops the role; deleting her from LDAP and rechecking disables her and her token fails; the last local admin cannot be demoted even while an LDAP admin exists.

## Handoff

- Backend built (`internal/security/external`, `internal/api/providers.go`); `TestProviderStore` and `TestLDAP` pass (the latter against `rsg-ldap` from `scripts/dev-services.sh`, seeded from `scripts/ldap-seed.ldif`; it edits the directory and restores it).
- Dev check of the API passed (`.tmp/p4clean.sh`): provider created, Test lists alice's mapped role, UI session sign-in 204, a token created by alice downloads through `npm-public`.
- Choices: the recheck runs hourly at minute 15 and changes nothing for a provider whose directory cannot be reached (the job fails); a disabled provider's users are left as they are; an LDAP password sign-in is cached like a local one (5 minutes), so a directory password change takes up to 5 minutes; the users API adds `managed_roles` and `provider`, and an admin's role edit leaves managed roles alone.
- UI: Settings → Sign-in providers (order, enable switch, Test for LDAP, create/edit with mapping editor and default roles); Settings opens with `settings:read` or `users:read`; Users show "LDAP · corp" and managed roles locked; Change password is offered to local users only (`/me` returns `source`). Reordering is by the Order number; a stored secret cannot be cleared (empty keeps it); the enable switch resends the provider as last loaded.
- Recheck and break-glass are verified by `TestLDAP` against `rsg-ldap` (group removal drops the role, a deleted entry disables the user, the last local admin cannot be demoted while an LDAP admin exists).
