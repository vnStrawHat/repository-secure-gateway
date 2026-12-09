# 049: Anonymous access per repository

Status: Done · Updated: 2026-12-04

## Context

- Anonymous access was one gateway-wide setting: on/off plus the roles unauthenticated callers got (spec 020), with a built-in `anonymous` role that read every repository.
- The user's rule: anonymous access is not a global option; it is set on each repository.

## Goals / Non-goals

Goals:
- Each repository (hosted, proxy, group) has its own "anonymous access" flag, off by default.
- On: callers without credentials may browse and read that repository, the whole of it. Never write, delete or administer.
- No repository on: unauthenticated callers get 401, as before.

Non-goals:
- Anonymous writes, or a subset of paths for anonymous callers (content scopes stay a role feature).

## Design

- Repository config: `anonymous` (bool), in the repository API and its audit entry like the other settings.
- The anonymous principal is built per request from the cached repository list: one `repo` privilege (`browse`, `read`) per repository whose flag is on, named `anonymous:<repo>`. No repository on: no principal (401). Every existing check (format routes, the registry token, search, browse, the repositories list) uses it unchanged.
- Turning the flag off (or deleting a repository that had it) bumps the auth generation, so anonymous registry tokens already issued for it stop working.
- A group's flag covers reads through the group, from every member, as a user's group privilege does.
- Removed: `GET/PUT /api/v1/settings/anonymous`, the Settings section, the setting row.
- Migration `00027`: deletes the setting; deletes the built-in `anonymous` role unless a user, role or sign-in provider (default roles, group mappings) names it, else turns it into an ordinary role ("Browse and read every repository"). Repositories start closed: a gateway that had anonymous on must switch it on again per repository.

### UI

- Repository create and Settings: an "Anonymous access" switch with what it allows; the review and Overview summaries show it.

## Tasks

- [x] Repository flag, anonymous principal from it, migration + tests
- [x] Remove the global setting (API, OpenAPI, UI)
- [x] UI switch and summary + tests
- [x] e2e: anonymous on one repository only, on and off; Go modules read anonymously through a flagged group
- [x] Docs: 001, 002, 004, 005, 020, 022

## Verification

1. `scripts/test.sh -count=1` passes; UI typecheck, tests and build pass.
2. `scripts/e2e.sh` passes: with `maven-group` on, an anonymous download through it answers 200 while `maven-hosted` answers 401, an anonymous deploy is refused; off again, 401.

## Handoff

- Done.
- Found on the way (`TestYum` failing now and then): a client whose clock runs behind the gateway's rejects a key or signature dated in its future (GnuPG) and a Release whose Date is ahead (apt). OpenPGP keys the gateway makes, its signatures and apt Release dates are now dated `signing.ClockSkew` (5 minutes) back; an imported key made less than that ago signs dated now (`signing.SignConfig`).
