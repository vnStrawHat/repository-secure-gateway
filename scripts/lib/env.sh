# Project environment. Source it; do not execute. Single source of env values:
# every script sources it, and .claude/hooks/session-env.sh exports it to a
# Claude Code session. In a terminal: scripts/dev.sh <command>.

RSG_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
# Native Windows tools (go, npm, wslc) need D:/... paths, not /d/...
if command -v cygpath >/dev/null 2>&1; then RSG_ROOT="$(cygpath -m "$RSG_ROOT")"; fi
export RSG_ROOT

export TMP="$RSG_ROOT/.tmp"
export TEMP="$TMP" TMPDIR="$TMP" GOTMPDIR="$TMP"
export GOPATH="$RSG_ROOT/.cache/go"
export GOMODCACHE="$GOPATH/pkg/mod"
export GOCACHE="$GOPATH/build"
export GOENV="$GOPATH/env"
export GOFLAGS="-modcacherw"
export npm_config_cache="$RSG_ROOT/.cache/npm"
export BUN_INSTALL_CACHE_DIR="$RSG_ROOT/.cache/bun"
export GOLANGCI_LINT_CACHE="$RSG_ROOT/.cache/lint"

export RSG_TEST_PG_DSN="postgres://rsg:rsg@127.0.0.1:15432/rsg?sslmode=disable"
export RSG_TEST_S3_ENDPOINT="http://127.0.0.1:18333"
export RSG_TEST_S3_ACCESS_KEY="rsgdev"
export RSG_TEST_S3_SECRET_KEY="rsgdevsecret"
export RSG_TEST_LDAP_URL="ldap://127.0.0.1:13389"
export RSG_TEST_LDAP_BIND_DN="cn=admin,dc=example,dc=org"
export RSG_TEST_LDAP_PASSWORD="ldapadmin"
export RSG_TEST_IDP_URL="http://127.0.0.1:18081/realms/rsg"
export RSG_TEST_IDP_ADMIN_PASSWORD="idpadmin"

# Container CLI: wslc on the Windows dev machine, docker elsewhere (a CI runner).
if command -v wslc >/dev/null 2>&1; then RSG_CONTAINER=wslc; else RSG_CONTAINER=docker; fi
export RSG_CONTAINER

mkdir -p "$TMP" "$GOPATH" "$npm_config_cache" "$BUN_INSTALL_CACHE_DIR" "$GOLANGCI_LINT_CACHE"

# Git checks a commit itself (scripts/hooks/: no confidential value, the
# repository's rules, the message's form) and merges fast-forward only.
if git -C "$RSG_ROOT" rev-parse --git-dir >/dev/null 2>&1; then
  git -C "$RSG_ROOT" config core.hooksPath scripts/hooks
  git -C "$RSG_ROOT" config merge.ff only
fi

# Internal repository endpoints (gitignored file; template: scripts/env.local.example.sh).
if [ -f "$RSG_ROOT/scripts/env.local.sh" ]; then
  . "$RSG_ROOT/scripts/env.local.sh"
else
  echo "warning: scripts/env.local.sh missing (copy scripts/env.local.example.sh)" >&2
fi

# Variables exported to Claude Code sessions by .claude/hooks/session-env.sh.
RSG_ENV_VARS="TMP TEMP TMPDIR GOTMPDIR GOPATH GOMODCACHE GOCACHE GOENV GOFLAGS npm_config_cache BUN_INSTALL_CACHE_DIR GOLANGCI_LINT_CACHE
RSG_TEST_PG_DSN RSG_TEST_S3_ENDPOINT RSG_TEST_S3_ACCESS_KEY RSG_TEST_S3_SECRET_KEY RSG_TEST_LDAP_URL RSG_TEST_LDAP_BIND_DN RSG_TEST_LDAP_PASSWORD RSG_TEST_IDP_URL RSG_TEST_IDP_ADMIN_PASSWORD
GOPROXY GOSUMDB npm_config_registry RSG_REGISTRY RSG_OSV_BASE RSG_CONTAINER"
