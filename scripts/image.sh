#!/usr/bin/env bash
# Build the container image: web UI, static linux binary, the licences, then the image (wslc, or docker).
#   scripts/image.sh [tag] [version]        defaults: rsg:dev, dev
set -euo pipefail
cd "$(dirname "$0")/.."
. scripts/lib/env.sh
tag="${1:-rsg:dev}"
version="${2:-dev}"
bash scripts/build-ui.sh
mkdir -p .cache/image/data
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath \
  -ldflags "-s -w -X rsg/internal/platform/version.Version=$version" -o .cache/image/rsg ./cmd/rsg
# /licenses in the image: the gateway's own, and those of what it is built from.
rm -rf .cache/image/licenses
mkdir -p .cache/image/licenses
cp LICENSE NOTICE .cache/image/licenses/
bash scripts/notices.sh .cache/image/licenses/THIRD_PARTY_NOTICES.txt
base=gcr.io/distroless/static-debian12:nonroot
# Image scanner version (spec 031). On a new one, compare its NOTICE with the one in scripts/notices.sh.
trivy=ghcr.io/aquasecurity/trivy:0.77.0
if [ -n "${RSG_REGISTRY:-}" ]; then
  base="$RSG_REGISTRY/distroless/static-debian12:nonroot"
  trivy="$RSG_REGISTRY/${trivy#ghcr.io/}"
fi
"$RSG_CONTAINER" image build -t "$tag" --build-arg "BASE=$base" --build-arg "TRIVY=$trivy" --build-arg "VERSION=$version" .
echo "built $tag"
