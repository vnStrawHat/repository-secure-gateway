#!/usr/bin/env bash
# Performance scenarios of spec 033 against the real binary. Needs
# scripts/dev-services.sh up. Report: .tmp/perf/<date>.md
#   scripts/perf.sh -run P3 -v            one scenario
#   scripts/perf.sh -perf.scale=0.25      smaller counts and sizes
#   scripts/perf.sh -perf.soak=10m        a longer soak (P10)
set -euo pipefail
cd "$(dirname "$0")/.."
. scripts/lib/env.sh
exec go test -tags perf -count=1 -timeout 60m ./internal/perf/ "$@"
