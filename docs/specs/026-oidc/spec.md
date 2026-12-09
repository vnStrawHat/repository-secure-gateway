# 026: OpenID Connect sign-in

Status: Done · Updated: 2026-12-02

## Context

Phase 4 item of [005](../005-implementation-plan/spec.md). Builds on [025](../025-external-identity-ldap/spec.md): providers, provisioning, group-to-role mapping and break-glass are reused; this spec adds the `oidc` provider type and a browser sign-in flow.

## Goals / Non-goals

Goals:
- Authorization code flow with PKCE (S256), `state` and `nonce`; the ID token is verified (issuer, audience, signature from the issuer's published keys, expiry, nonce).
- On success: provision or refresh the user (source `oidc`), replace managed roles from the groups claim, open a normal session (cookie of spec 008) and return to the page the user started from.
- The sign-in page shows one button per enabled OIDC provider. Build tools keep using user tokens (an OIDC user creates them in My tokens).
- Provider calls (discovery, keys, token exchange) go through the outbound settings (proxy, CA bundle).

Non-goals: refresh tokens, back-channel or front-channel logout, userinfo-only claims, implicit or hybrid flows, client authentication other than `client_secret_basic`/`client_secret_post` (as the issuer advertises), recheck of OIDC users (the issuer has no lookup API; roles refresh at each sign-in, and an administrator disables a user who left).

## Design

### Configuration (`type: oidc`)

`issuer` (https URL; discovery at `<issuer>/.well-known/openid-configuration`), `client_id`, `client_secret` (write-only), `scopes` (default `openid profile email`; `openid` is always sent), `username_claim` (`preferred_username`), `email_claim` (`email`), `groups_claim` (`groups`), `display_name` (button text; default the provider name). The redirect URI to register at the issuer is `<gateway URL>/api/v1/auth/oidc/<name>/callback`; the dialog shows it.

### Flow

| Route | Auth | Detail |
|---|---|---|
| `GET /api/v1/auth/methods` | none | `{providers: [{name, type, display_name, start}]}`: enabled OIDC (and later SAML) providers for the sign-in page |
| `GET /api/v1/auth/oidc/{name}/start?return=/path` | none | 302 to the issuer's authorization endpoint; sets cookie `rsg_oidc` (sealed with the secret key: provider, state, nonce, PKCE verifier, return path, 10 minutes, `HttpOnly`, `SameSite=Lax`, path `/api/v1/auth/oidc/`) |
| `GET /api/v1/auth/oidc/{name}/callback` | none | checks state against the cookie, exchanges the code, verifies the ID token, provisions, sets the session cookie, clears `rsg_oidc`, 302 to the return path (local paths only, else `/`) |

Failures redirect to `/sign-in?error=<short message>` and are audited `auth.login.failed` with `details.provider`; the sign-in page shows the message. Username: the `username_claim` value lowercased; it must fit the user name rule; conflicts with local or other providers' users are refused as in 025. Groups: a string array claim, or a single string; missing means no groups.

Discovery runs per sign-in (no cache): two extra requests per sign-in.

### Code

`internal/security/external/oidc.go` (config, start, callback, using `github.com/coreos/go-oidc/v3` and `golang.org/x/oauth2`), routes in `internal/api/auth_methods.go`, session creation shared with the password sign-in through `auth.Service.StartSession`.

## Tasks

- [x] Spec
- [x] OIDC type, start/callback, methods route, session sharing + tests (fake issuer in tests), OpenAPI
- [x] UI: sign-in buttons and error; OIDC fields in the provider dialog with the redirect URI
- [x] dev check with an OIDC issuer container; 002/004/005 updates, Handoff

## Verification

1. `scripts/test.sh -count=1` passes; a test issuer (httptest, generated RSA key) covers success, wrong state, wrong nonce, wrong audience, expired token, unknown user name and group mapping.
2. On the dev gateway with `rsg-idp` (`scripts/dev-services.sh`, realm `scripts/idp-realm.json`): provider `kc` signs `gina` in, provisions her with the role mapped from `developers` and returns to the page she started from.

## Handoff

- Backend built (`internal/security/external/oidc.go`, `internal/api/auth_methods.go`); `TestOIDC` passes against a fake issuer (PKCE checked by the issuer). Verification 2 passed (`.tmp/idp-check.py`, gitignored): landed on `/search`, session user `gina`, source `oidc`, managed role from `developers`. 
- UI: one "Sign in with <display name>" button per provider above the password form; `?error=` shown; the dialog shows the redirect URI from the browser's origin (behind a proxy it must match the gateway's public URL). A failed sign-in returns to `/sign-in` without the original target. New providers default to enabled, so their button appears as soon as they are saved.
