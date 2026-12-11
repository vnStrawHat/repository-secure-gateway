#!/usr/bin/env bash
# Fail if any tracked (or trackable) file matches a pattern in scripts/forbidden.local.txt.
# The pattern file is gitignored: one case-insensitive extended regex per line, '#' for comments.
#   scripts/check-leaks.sh [file...]     the files named (a commit message), not the tree
set -euo pipefail
named=("$@")
root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"
patterns="scripts/forbidden.local.txt"
[ -f "$patterns" ] || { echo "missing $patterns" >&2; exit 2; }

if [ ${#named[@]} -gt 0 ]; then
  files() { printf '%s\0' "${named[@]}"; }
elif git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  files() { git ls-files -co --exclude-standard -z; }
else
  # No git repo yet: approximate .gitignore.
  files() {
    find . \( -path ./.git -o -path ./.tmp -o -path ./.cache -o -path ./data -o -path ./web/node_modules \) -prune -o \
      -type f ! -name 'env.local.sh' ! -name 'forbidden.local.txt' ! -name 'settings.local.json' -print0
  }
fi

regex="$(grep -v -e '^#' -e '^[[:space:]]*$' "$patterns" | paste -sd'|')"
if files | xargs -0 grep -s -I -n -i -E "$regex" --; then
  echo "check-leaks: FAILED (see matches above)" >&2; exit 1
fi
echo "check-leaks: OK"
