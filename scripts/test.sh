#!/usr/bin/env bash
# Vet and test everything. Integration tests need scripts/dev-services.sh up.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
. scripts/lib/env.sh

go vet ./...
go test "$@" ./...
