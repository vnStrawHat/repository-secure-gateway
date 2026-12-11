# Repository Secure Gateway: agent rules

- Talk to the user in Vietnamese. Everything written to a file or a commit message is in English.
- Confidential values (internal hostnames, credentials) live only in the gitignored `scripts/env.local.sh` and `scripts/forbidden.local.txt`. Never copy one into a tracked file, a commit message or a reply.
- Windows + Git Bash. A Bash command already has the project's environment (`scripts/lib/env.sh`). The scripts in `scripts/` build, test and run everything; each says what it does in its head.
- Everything stays inside the project: temp files in `.tmp/`, caches in `.cache/`. Never the system temp directory or the session scratchpad.
- Git checks every commit (`scripts/hooks/`). Fix what a check reports; never pass around it.
- Why the gateway is built as it is, and what it leaves out on purpose: `docs/DECISIONS.md`. Read it before changing a design; add a line when a decision is made. What waits for the user: `docs/TO-CONFIRM.md`.
