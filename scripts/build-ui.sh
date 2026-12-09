#!/usr/bin/env bash
# Build the web UI into web/dist (embedded by the next `go build`). Spec 013.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
. scripts/lib/env.sh

cd web
bun install --frozen-lockfile
bun run build
