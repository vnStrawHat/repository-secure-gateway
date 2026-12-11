#!/usr/bin/env bash
# Check commit messages: Conventional Commits 1.0.0, in this project's form.
#
#   type(scope)!: description      one line, at most 72 characters; the
#                                  description starts lower case, no full stop
#   body: what changed and why
#
#   BREAKING CHANGE: what a user must do
#
# type    feat (a user gets something new; raises the minor version), fix (a
#         fault is repaired; the patch), docs, style, refactor, perf, test,
#         build (scripts, image, chart, dependencies), ci, chore, revert.
#         A change of two kinds is two commits.
# scope   the part of the code the change is in: web, a package group under
#         internal/, image, chart, release (chore(release): X sets a version),
#         dev (the dev environment, its scripts and checks, CI). Left out when
#         the change is in no one part: "docs: ...".
# !       the change breaks a user (an API field or route, a config key, a
#         stored format); the footer BREAKING CHANGE: says what to do. Raises
#         the major version, the minor before 1.0.0.
#
#   scripts/check-commits.sh [range]     the commits of a range, default main..HEAD
#   scripts/check-commits.sh -m <file>   one message in a file (the commit-msg hook)
set -euo pipefail
cd "$(dirname "$0")/.."
types='feat|fix|docs|style|refactor|perf|test|build|ci|chore|revert'
scopes="web|image|chart|release|dev|$(ls internal | paste -sd'|')"
form="^($types)(\(($scopes)\))?!?: [^ A-Z].*[^. ]$"

# check <name>: the message on stdin; prints what is wrong with it.
check() {
  local msg s
  msg=$(grep -v '^#' || true)
  s=${msg%%$'\n'*}
  if [ ${#s} -gt 72 ] || ! grep -qE "$form" <<<"$s"; then echo "$1: $s"; fi
}

if [ "${1:-}" = -m ]; then
  bad=$(check message <"$2")
  what="the message"
else
  range="${1:-main..HEAD}"
  bad=$(git rev-list "$range" | while read -r c; do git log -1 --format=%B "$c" | check "${c:0:7}"; done)
  what="$(git rev-list --count "$range") in $range"
fi
if [ -n "$bad" ]; then
  printf '%s\n' "$bad"
  { echo "check-commits: FAILED. The form:"; sed -n '4,20p' "$0" | sed 's/^# \{0,1\}/  /'; } >&2
  exit 1
fi
echo "check-commits: OK ($what)"
