#!/usr/bin/env bash
# Fail on a break of a rule a machine can see: where files live, how they are
# named and formatted, what they are written in. The pre-commit hook
# (scripts/hooks/) and CI run it; each rule prints what breaks it.
set -euo pipefail
cd "$(dirname "$0")/.."
shopt -s lastpipe # rule() ends a pipeline and sets bad in this shell
me=scripts/check-repo.sh
bad=0

# rule "what is wrong and what to do": fails when stdin lists anything.
rule() {
  local out
  out=$(cat)
  [ -z "$out" ] && return 0
  printf 'check-repo: %s\n' "$1" >&2
  printf '%s\n' "$out" | sed 's/^/  /' >&2
  bad=1
}
# Tracked files and what a commit could add, less what the work tree deleted.
files() {
  git ls-files -co --exclude-standard -- "$@" | while IFS= read -r f; do
    if [ -e "$f" ]; then echo "$f"; fi
  done
}

files '*.md' | grep -vxE 'docs/.*|README\.md|CLAUDE\.md|web/THIRD-PARTY-NOTICES\.md' |
  rule "a document lives in docs/ (the root README.md is the one front page)" || true

# Builtins only in the loops: a hook that takes seconds gets passed around.
for f in scripts/*.sh; do
  case $f in *.local.sh | *.example.sh) continue ;; esac
  n=${f##*/} n=${n%.sh} twin=
  if [ -f "scripts/$n.cmd" ]; then twin=$(<"scripts/$n.cmd"); fi
  [ "${twin%$'\r'}" = "@bash \"%~dp0$n.sh\" %*" ] || echo "scripts/$n.cmd"
  case $'\n'$(<"$f")$'\n' in *$'\nset -euo pipefail\n'*) ;; *) echo "$f: no 'set -euo pipefail'" ;; esac
done | rule "a script is bash with 'set -euo pipefail' and has a .cmd twin holding: @bash \"%~dp0<name>.sh\" %*" || true

{
  files '*.ps1' '*.psm1'
  git grep -nIiwE 'powershell|pwsh' -- scripts .github '*.cmd' ":!$me" || true
} | rule "no PowerShell: scripts are bash, run from cmd through their .cmd twin" || true

git grep -nIE '(^|[^.[:alnum:]_-])/tmp/|\bmktemp\b' -- scripts .github .claude ":!$me" |
  rule "temp files stay inside the project: use \$TMP (.tmp/), set by scripts/lib/env.sh" || true

# Letters only Vietnamese has, as UTF-8 bytes: a file is written in English.
# grep, not git grep: git's own matcher does not take bytes.
git ls-files -z -- . ":!$me" | LC_ALL=C xargs -0 grep -snIE $'\xe1\xba[\xa0-\xbf]|\xe1\xbb[\x80-\xb9]|\xc4[\x82\x83\x90\x91]|\xc6[\xa0\xa1\xaf\xb0]' -- |
  rule "files are written in English (code, comments, documents)" || true

git grep -nI -e '~~' -- '*.md' |
  rule "a document states the present: delete what was dropped, no strikethrough" || true

files '*.go' '*.ts' '*.tsx' | grep -iE '(^|/)(util|utils|helper|helpers|common|misc)\.[a-z]+$' | grep -vx 'web/src/lib/utils.ts' |
  rule "no catch-all file: name a file after the one concern it holds" || true

gofmt -l cmd internal web/*.go 2>&1 |
  rule "not formatted: gofmt -w <file>" || true

git grep -nE 'os\.TempDir\(\)|(CreateTemp|MkdirTemp)\(""' -- '*.go' ':!*_test.go' |
  rule "the gateway writes inside its data_dir only: pass the configured temp directory, not the system's" || true

for f in internal/platform/db/migrations/*.sql; do
  grep -q '^-- +goose Down' "$f" || echo "$f"
done | rule "a migration can be undone: add its '-- +goose Down' part" || true

git grep -nE '#([0-9a-fA-F]{3}|[0-9a-fA-F]{6})\b' -- web/src ':!web/src/styles/theme.css' | grep -v '&#' |
  rule "a colour is a theme token (web/src/styles/theme.css), never a literal" || true

git grep -nE 'https?://' -- web/index.html web/src ':!*.test.ts' ':!*.test.tsx' | grep -vE 'www\.w3\.org|example\.(com|org)' |
  rule "the web UI loads nothing from another origin" || true

grep -nE 'gin-gonic|labstack/echo|go-chi|gorilla/mux|go-redis|nats-io|rabbitmq|kafka' go.mod |
  rule "the router is net/http's; jobs, schedules and locks live in Postgres: no web framework, no broker" || true

# A path into docs/ named by a script or by code must exist.
git grep -noIE 'docs/[A-Za-z0-9_./-]+\.(md|svg|png)' -- . ':!*.md' ":!$me" |
  while IFS=: read -r f n p; do [ -e "$p" ] || echo "$f:$n: $p"; done |
  rule "a file names a document that does not exist" || true

[ $bad = 0 ] || { echo "check-repo: FAILED" >&2; exit 1; }
echo "check-repo: OK"
