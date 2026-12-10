#!/usr/bin/env bash
# Write the third-party notices of a build (spec 072): the licence texts of Go,
# of the Go modules and of the npm packages the gateway is built from, and what
# else the container image holds. A module or a package without a licence file
# fails it. Needs web/node_modules (scripts/build-ui.sh).
#   scripts/notices.sh .cache/image/licenses/THIRD_PARTY_NOTICES.txt
set -euo pipefail
cd "$(dirname "$0")/.."
. scripts/lib/env.sh
die() { echo "notices: $*" >&2; exit 1; }

out="${1:-}"
[ -n "$out" ] || die "usage: scripts/notices.sh <file>"
[ -d web/node_modules ] || die "no web/node_modules: run scripts/build-ui.sh"
mkdir -p "$(dirname "$out")"

rule="------------------------------------------------------------------------------"
section() { printf '\n==============================================================================\n%s\n==============================================================================\n\n' "$1"; }
# One licence file under its heading, with Unix line ends.
entry() { printf '%s\n%s\n%s\n\n' "$rule" "$1" "$rule"; tr -d '\r' < "$2"; printf '\n\n'; }

# The modules of the three builds of scripts/release.sh, the main one left out.
modules="$(for target in linux/amd64 linux/arm64 windows/amd64; do
  CGO_ENABLED=0 GOOS="${target%/*}" GOARCH="${target#*/}" go list -deps \
    -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}{{"\t"}}{{.Dir}}{{end}}{{end}}' ./cmd/rsg
done | LC_ALL=C sort -u)"
[ -n "$modules" ] || die "go list named no module"

{
  cat << 'EOF'
Repository Secure Gateway: third-party notices

The gateway is built from the software named here. Each part keeps its own
licence, reproduced below. The gateway's own licence is in the file LICENSE.

  1. Go and the Go modules in the binary
  2. The packages and the fonts in the web UI
  3. What else the container image holds
EOF

  section "1. Go and the Go modules in the binary"
  entry "Go $(go env GOVERSION | sed 's/^go//'): the runtime and the standard library (LICENSE)" "$(go env GOROOT)/LICENSE"
  while IFS=$'\t' read -r module dir; do
    files="$(ls "$dir" | grep -iE '^(LICEN[SC]E|COPYING|UNLICEN[SC]E|NOTICE)' || true)"
    echo "$files" | grep -qivE '^(NOTICE|$)' || die "$module has no licence file"
    while IFS= read -r file; do entry "$module ($file)" "$dir/$file"; done <<< "$files"
  done <<< "$modules"

  section "2. The packages and the fonts in the web UI"
  (cd web && bun ../scripts/lib/npm-licenses.js)

  section "3. What else the container image holds"
  cat << 'EOF'
The image scanner, Trivy (https://github.com/aquasecurity/trivy), as the
unchanged binary its publisher releases, under the Apache License 2.0, whose
text is in the file LICENSE. Its notice:

    Trivy
    Copyright 2019-2020 Aqua Security Software Ltd.

    This product includes software developed by Aqua Security (https://aquasec.com).

The licences of the software built into that binary are in its source.

The base image, distroless static on Debian
(https://github.com/GoogleContainerTools/distroless): the Debian packages
base-files, ca-certificates, media-types, netbase and tzdata. The image keeps
the copyright file of each in /usr/share/doc/<package>/copyright.
EOF
} > "$out"
echo "notices: $out ($(grep -c "^$rule\$" "$out" | awk '{print $1 / 2}') licence texts)"
