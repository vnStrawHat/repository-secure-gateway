# Repository Secure Gateway: agent rules

Read [docs/README.md](docs/README.md) first, then the spec you are working on in `docs/specs/`.

## Working rules

- **Language:** talk to the user in Vietnamese. Everything written to files (code, comments, docs, commit messages) is in English.
- **Spec first:** no change of any kind without a spec in `docs/specs/NNN-slug/spec.md` (template in `docs/README.md`). Keep the spec's Tasks and Handoff current as you work.
- **All docs live in `docs/`**, except the root `README.md`, the project's front page. Short and complete: a new session must be able to continue from the docs alone. When something is dropped, delete it; never leave strikethrough or "removed" notes.
- **Code layout:** group packages by domain under `internal/` and split each package into files by concern; no catch-all files. Layout: 002 §2.
- **Confidential values** (internal hostnames, credentials) live only in gitignored files: `scripts/env.local.sh`, `scripts/forbidden.local.txt`.
- Run `scripts/check-leaks.sh` before every commit. It greps tracked files for the patterns in `scripts/forbidden.local.txt`.
- **Commits are [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/):** `type(scope): description`, the scope being the part of the code, e.g. `feat(web): ...`, `fix(api): ...`, and the spec named in a footer, `Spec: 072`. Merge a branch fast-forward only. Run `scripts/check-commits.sh` before merging. Rules: 003, "Commit messages".

## Environment

- Windows + Git Bash. **No PowerShell.** Use bash and coreutils.
- Every `scripts/*.sh` has a `.cmd` twin so the user can run it from `cmd`.
- Env vars: a `SessionStart` hook (`.claude/settings.json` -> `.claude/hooks/session-env.sh`) exports `scripts/lib/env.sh` for every Bash command. In a terminal, use `scripts/dev.sh <cmd>`.
- Everything stays inside the project: temp files in `.tmp/`, caches in `.cache/`. Never use the system temp dir or the session scratchpad.
- Containers: `wslc` (not Docker). Dev services: `scripts/dev-services.sh up|wait|down|status|reset`.

Details: [docs/specs/003-dev-environment/spec.md](docs/specs/003-dev-environment/spec.md).
