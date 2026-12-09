#!/usr/bin/env bash
# Use-case tests with the real binary and real clients (spec 032).
# Needs scripts/dev-services.sh up.   scripts/e2e.sh [-run Name] [-short] [-v]
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
. scripts/lib/env.sh
go test -tags e2e -count=1 -timeout 60m ./internal/e2e/ "$@"
