#!/usr/bin/env bash
# Run any command with the project environment.  Example: scripts/dev.sh go test ./...
set -euo pipefail
. "$(dirname "$0")/lib/env.sh"
[ $# -gt 0 ] || { echo "usage: dev.sh <command> [args...]" >&2; exit 2; }
exec "$@"
