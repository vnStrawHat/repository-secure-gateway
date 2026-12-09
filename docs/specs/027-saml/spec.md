# 027: SAML sign-in

Status: Done · Updated: 2026-12-02

## Context

Phase 4 item of [005](../005-implementation-plan/spec.md), the last sign-in type of 001 §5. Reuses providers, provisioning, mapping and break-glass of [025](../025-external-identity-ldap/spec.md) and the sign-in page buttons and session start of [026](../026-oidc/spec.md).

## Goals / Non-goals

Goals:
- SP-initiated Web SSO: AuthnRequest by HTTP-Redirect, Response by HTTP-POST to the assertion consumer service (ACS).
- A response is accepted only when: its signature (response or assertion) verifies against the certificates in the IdP metadata; issuer, destination and recipient match; the audience is this SP's entity ID; now is inside the validity window; and `InResponseTo` names a pending request of this provider that was not used before (single use, 10 minutes).
- Provision or refresh the user (source `saml`, external ID = NameID), mapped roles from a groups attribute, open a session, return to the start page.
- SP metadata for the IdP administrator at `GET /api/v1/auth/saml/{name}/metadata`.

Non-goals: IdP-initiated sign-in (no request to match), encrypted assertions, signed AuthnRequests, single logout, fetching IdP metadata from a URL (it is pasted), artifact binding.

## Design

### Configuration (`type: saml`)

`idp_metadata` (the IdP's metadata XML, at most 100 KB; must hold an entity ID, an HTTP-Redirect SSO endpoint and at least one signing certificate), `sp_entity_id` (default `<gateway URL>/api/v1/auth/saml/<name>/metadata`), `username_attr` (empty = NameID), `email_attr` (`email`), `groups_attr` (`groups`), `display_name`. The ACS URL is `<gateway URL>/api/v1/auth/saml/<name>/acs`.

### Flow

| Route | Detail |
|---|---|
| `GET /api/v1/auth/saml/{name}/start?return=/path` | 302 to the IdP with an AuthnRequest; RelayState is a random key of the pending request (provider, request ID, return path, expiry) |
| `POST /api/v1/auth/saml/{name}/acs` | form `SAMLResponse`, `RelayState`: takes and deletes the pending request, validates as above, provisions, sets the session cookie, 302 to the return path; failures go to `/sign-in?error=` and are audited |
| `GET /api/v1/auth/saml/{name}/metadata` | SP metadata XML |

The ACS is a cross-site form POST: it is mounted without the API's cross-origin protection and needs no cookie. Pending requests live in memory of the serving process (002, 054); a restart or failover drops sign-ins in progress.

### Library

`github.com/russellhaering/gosaml2` with `github.com/russellhaering/goxmldsig` for XML signatures (the most used Go SAML SP implementation; signature-wrapping fixes are in goxmldsig ≥ 1.4). Audience and time come back as warnings and are treated as failures here; `InResponseTo` is checked here.

## Tasks

- [x] Spec
- [x] SAML type, start/ACS/metadata, pending requests + tests (signed responses from a test IdP key), OpenAPI
- [x] UI: SAML fields in the provider dialog with ACS URL and SP metadata link
- [x] dev check; 002/004/005 updates, Handoff

## Verification

1. `scripts/test.sh -count=1` passes; the test IdP signs responses with a generated key and every case lands on `/sign-in?error=` except the good one: unsigned, altered after signing, signed by another key, wrong audience, expired, wrong destination, unknown and replayed `InResponseTo`.
2. On the dev gateway with `rsg-idp`: provider `kcsaml` (metadata pasted from the IdP descriptor) signs `gina` in with the mapped role; while `gina` belongs to the OIDC provider the SAML sign-in is refused.

## Handoff

- Backend built (`internal/security/external/saml.go`, routes in `internal/api/auth_methods.go`); `TestSAML` passes: every refusal case of Verification 1, a response-signed and an assertion-signed success, replay refused. SP metadata is generated here (no SP key, so no KeyDescriptor). Verification 2 passed (`.tmp/idp-check.py`): the IdP signs response and assertion with exclusive canonicalization; refused with "username belongs to another account" while the OIDC account existed, then signed in with source `saml` and the mapped role. 
- UI: SAML fields (metadata textarea, entity ID placeholder = default), ACS URL with copy, SP metadata link; the list shows the IdP entity ID from the metadata.
