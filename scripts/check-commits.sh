#!/usr/bin/env bash
# Fail if a commit subject in the range is not a Conventional Commit (spec 003).
#   scripts/check-commits.sh [range]        default range: main..HEAD
set -euo pipefail
cd "$(dirname "$0")/.."
range="${1:-main..HEAD}"
types='feat|fix|docs|style|refactor|perf|test|build|ci|chore|revert'
bad=$(git log --format=%s "$range" | grep -v -E "^($types)(\([a-z0-9][a-z0-9.-]*\))?!?: [^ ].{0,70}[^. ]$" || true)
if [ -n "$bad" ]; then
  printf '%s\n' "$bad"
  echo "check-commits: FAILED (subjects above; see docs/specs/003-dev-environment/spec.md)" >&2; exit 1
fi
echo "check-commits: OK ($(git rev-list --count "$range") in $range)"
