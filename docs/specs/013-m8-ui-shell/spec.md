# 013: M8 UI shell

Status: Done · Updated: 2026-12-08

## Context

Eighth milestone of [005](../005-implementation-plan/spec.md): the first web UI. Screens, vocabulary and visual system come from [004](../004-ui-ux-design/spec.md); architecture from 002 §0 and §5.

## Goals / Non-goals

Goals:
- `web/` SPA built with bun + Vite + React + TypeScript + Tailwind CSS v4, components and tokens per 004 and 055, dark theme first, light theme from the same tokens.
- Built files embedded into the `rsg` binary and served at `/` with an SPA fallback.
- Screens: S1 Sign in, app shell (sidebar, user menu, theme switch), S3 Repositories, S4 Create repository, S5 Repository detail (Overview with client setup, Settings, Members for groups), S15 My tokens, change password.
- Exit: a new admin creates a proxy repository in the UI and copies a client snippet that works.

Non-goals (later milestones): Overview dashboard (S2), Search/Browse, component pages, Security, Access, System screens, API reference viewer, whitelist/policy/storage/cleanup tabs. Navigation shows only what exists and what the user may use.

## Design

### Toolchain

- **bun** is the package manager and script runner (`bun install`, `bun run dev|build|typecheck`); `web/bun.lock` is committed. Packages come from the registry in `npm_config_registry`; the bun cache lives in `.cache/bun` (`BUN_INSTALL_CACHE_DIR`, set by `scripts/lib/env.sh`).
- `scripts/build-ui.sh` (+ `.cmd`): `bun install --frozen-lockfile` and `bun run build` in `web/`. `scripts/run.sh` builds the UI first when `web/dist/index.html` is missing.
- Dev loop: `scripts/run.sh` (API on `127.0.0.1:8080`) plus `bun run dev` in `web/` (Vite on `127.0.0.1:5173`, proxying `/api` and `/repo` to 8080).
- Fonts are bundled from npm packages (Inter, JetBrains Mono); no CDN, so the UI works air-gapped.
- Components: shadcn-style copy-and-own under `web/src/components/ui/` (Base UI primitives, `class-variance-authority`, `tailwind-merge`; spec 055), restyled only through theme tokens (004 "Visual system"). Routing: `react-router` (library mode); filters live in the URL query.

### Serving (`web/` Go package)

- `web/embed.go`: `//go:embed all:dist`. `web/dist/` is gitignored except `web/dist/.keep`, so the Go build works before the UI is built.
- `web.Handler()` mounted at `/`:
  - `/api/...` and `/repo/...` paths that reach it → JSON 404 (never the SPA).
  - An existing file → served; `/assets/*` (hashed names) with `Cache-Control: public, max-age=31536000, immutable`.
  - Anything else → `index.html` with `Cache-Control: no-cache`.
  - No `index.html` embedded → 503 text page "UI not built: run scripts/build-ui.sh".
  - Headers on every UI response: `Content-Security-Policy: default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: same-origin`.

### API additions

| Change | Detail |
|---|---|
| `GET /api/v1/me` adds `system` | granted `area:action` pairs from the fixed list `repositories, blobstores, settings, users, roles, audit, tasks` × `read, edit` |
| Repository responses add `can_edit` | `repo-admin:<fmt>:<repo>:edit` granted (read-only field) |
| `PUT /api/v1/repositories/{name}/status` | body `{"status":"active"|"offline"}`; needs `can_edit`; audited `repository.status`; 409 while `moving` |

### UI contract (what the screens call)

- Sign in: `POST /api/v1/session` `{username, password}` → cookie; sign out `DELETE /api/v1/session`; `GET /api/v1/me` → `{username, anonymous, privileges, system}`; 401 → sign-in screen (keep the target URL).
- Repositories: `GET/POST /api/v1/repositories`, `GET/PUT/DELETE /api/v1/repositories/{name}`, `PUT .../status`; blob stores for the create form: `GET /api/v1/blob-stores` (only when `system` has `blobstores:read`; otherwise the field is a text input defaulting to `file-default`).
- Tokens: `GET/POST /api/v1/me/tokens` (`{name, expires_days}` → `{id, token}`, value shown once), `DELETE /api/v1/me/tokens/{id}`; password: `PUT /api/v1/me/password` `{current, new}`.
- Errors: `{"error":{"code","message","fields"}}`; field errors show under their inputs.
- Repository URL shown and used in snippets: `<origin>/repo/<name>/`.

### Client setup snippets (S4 last step, S5 Overview)

Token placeholder `<YOUR_TOKEN>` plus a link to My tokens. One click copies.

| Format | Snippet |
|---|---|
| maven | `settings.xml` with a `<mirror>` (`mirrorOf *`, the repo URL) and a matching `<server>` (username, token as password); hosted repos also show `distributionManagement` |
| npm | `.npmrc`: `registry=<url>` and `//<host>/repo/<name>/:_authToken=<YOUR_TOKEN>` |
| pypi | `pip.conf`: `index-url = <scheme>://<user>:<YOUR_TOKEN>@<host>/repo/<name>/simple/` |
| go | `GOPROXY=<scheme>://<user>:<YOUR_TOKEN>@<host>/repo/<name>/` and `GONOSUMDB`/`GOFLAGS` notes |
| docker | `docker login <host>` then `docker pull <host>/<name>/<image>:<tag>` |

## Tasks

- [x] Spec
- [x] Backend: `web` embed + handler, `/me` system, `can_edit`, status endpoint, scripts, env (lead)
- [x] `web/` app: toolchain, shell, sign-in, repositories (list, create, detail), tokens, password (teammate)
- [x] Exit check in a browser; 002/003/004/005 updates, Handoff

## Verification

1. `scripts/test.sh -count=1` passes; `bun run typecheck` and `bun run build` pass.
2. `scripts/build-ui.sh && scripts/run.sh`: in a browser at `http://127.0.0.1:8080/`, sign in as admin, create an npm proxy repository, copy its `.npmrc` snippet, create a token in My tokens, and `npm install is-number` with that `.npmrc` succeeds.
3. A deep link (`/repositories?repo=<name>`) reloads into the same screen; `/api/v1/nope` stays a JSON 404.

## Handoff

- Done. Exit check on the embedded production build (`scripts/build-ui.sh`, `rsg` on 127.0.0.1:8080, headless Chrome over the debugging protocol, script kept locally in `.tmp/ui-check/`): a signed-out deep link goes to `/sign-in?next=...` and back after sign-in; the wizard created an npm proxy; its `.npmrc` snippet plus a token created in My tokens made `npm install is-number` resolve through the gateway. No CSP violations or console errors besides the expected 401 (`/me` before sign-in) and 404 (deep link to a repo not yet created).
- UI layout: `web/src/{api,auth,layout,lib,components,components/ui,features/{repositories,tokens,account}}`; theme tokens in `web/src/styles/theme.css` (dark default, the `dark` class on `<html>`, saved in localStorage, applied in `main.tsx` because the CSP forbids inline scripts). `bun test src` covers request bodies and snippets.
- Routes: `/sign-in`, `/repositories` (filters in the query; creating a repository is a sheet over it, [058](../058-form-sheets/spec.md)), `/repositories?repo=<name>&tab=overview|settings|members` (the repository's sheet, [061](../061-repository-sheet/spec.md)), `/tokens`.
- `web/bun.lock` must not contain registry URLs: bun writes the configured registry into it on every `bun add`; replace the URLs with `""` before committing (`scripts/check-leaks.sh` catches a leak).
- Write policy labels: `allow_once` "Deny overwrite (recommended)", `allow` "Allow overwrite", `deny` "Read-only".
- Dev loop: Vite proxies `/api` and `/repo` to `RSG_API` (default `http://127.0.0.1:8080`).
