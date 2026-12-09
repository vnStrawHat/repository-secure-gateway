#!/usr/bin/env bash
# SessionStart hook: export the project env (scripts/lib/env.sh) for every later Bash tool command.
# Resume, clear and compact rerun this hook against the same file, so append only lines not already there.
set -euo pipefail
[ -n "${CLAUDE_ENV_FILE:-}" ] || exit 0
. "$(dirname "${BASH_SOURCE[0]}")/../../scripts/lib/env.sh"
touch "$CLAUDE_ENV_FILE"
for v in $RSG_ENV_VARS; do
  if [ -n "${!v+x}" ]; then
    line=$(printf 'export %s=%q' "$v" "${!v}")
    grep -qxF -- "$line" "$CLAUDE_ENV_FILE" || printf '%s\n' "$line" >> "$CLAUDE_ENV_FILE"
  fi
done
