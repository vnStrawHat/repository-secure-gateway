#!/usr/bin/env bash
# Build the artifacts of a release into .cache/release/<version>/ (spec 072):
# the binaries, the container image as a tar, the chart package and SHA256SUMS.
# It checks, tests, builds and scans. It does not tag and does not publish: the
# Release workflow does (.github/workflows/release.yml).
#   scripts/release.sh 0.1.0               every stage, in order
#   scripts/release.sh 0.1.0 build scan    only these: check, test, build, scan
# The test stage needs scripts/dev-services.sh up.
set -euo pipefail
cd "$(dirname "$0")/.."
. scripts/lib/env.sh
die() { echo "release: $*" >&2; exit 1; }

v="${1:-}"
[[ "$v" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] || die "usage: scripts/release.sh <version> [check|test|build|scan ...], e.g. 0.1.0"
stages=("${@:2}")
[ ${#stages[@]} -gt 0 ] || stages=(check test build scan)
for s in "${stages[@]}"; do
  case "$s" in check | test | build | scan) ;; *) die "unknown stage \"$s\": check, test, build or scan" ;; esac
done
helm=".cache/bin/helm$(go env GOEXE)"
[ -x "$helm" ] || helm="$(command -v helm || true)"
[ -n "$helm" ] || die "no helm in .cache/bin or on PATH: GOBIN=\$PWD/.cache/bin go install helm.sh/helm/v3/cmd/helm@v3.19.0"
# A path as native tools want it: D:\... under Git Bash, unchanged elsewhere.
native() { cygpath -w "$1" 2>/dev/null || echo "$1"; }
patterns="scripts/forbidden.local.txt" # gitignored: absent on a CI runner, which holds nothing internal
out=".cache/release/$v"

# The tree is what the tag will name.
stage_check() {
  [ "$(git branch --show-current)" = main ] || die "not on main"
  [ -z "$(git status --porcelain)" ] || die "the working tree is not clean"
  grep -qx "version: $v" deploy/helm/rsg/Chart.yaml || die "deploy/helm/rsg/Chart.yaml: version is not $v"
  grep -qx "appVersion: \"$v\"" deploy/helm/rsg/Chart.yaml || die "deploy/helm/rsg/Chart.yaml: appVersion is not \"$v\""
  grep -q "^## $v " docs/CHANGELOG.md || die "docs/CHANGELOG.md has no section for $v"
  if [ -f "$patterns" ]; then bash scripts/check-leaks.sh; else echo "release: no $patterns, leak check skipped"; fi
}

stage_test() {
  bash scripts/test.sh -count=1 -timeout 30m
  (cd web && bun install --frozen-lockfile && bun run typecheck && bun test src)
}

stage_build() {
  rm -rf "$out"
  mkdir -p "$out"
  bash scripts/image.sh "rsg:$v" "$v" # builds the web UI the binaries below embed
  local target os arch ext
  for target in linux/amd64 linux/arm64 windows/amd64; do
    os="${target%/*}" arch="${target#*/}" ext=""
    [ "$os" = windows ] && ext=".exe"
    CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath \
      -ldflags "-s -w -X rsg/internal/platform/version.Version=$v" -o "$out/rsg-$v-$os-$arch$ext" ./cmd/rsg
  done
  "$RSG_CONTAINER" image save -o "$(native "$out/rsg-$v-image-linux-amd64.tar")" "rsg:$v"
  "$helm" package deploy/helm/rsg -d "$out" >/dev/null
  cp rsg.example.yaml docker-compose.yml docs/INSTALL.md docs/CHANGELOG.md LICENSE NOTICE .cache/image/licenses/THIRD_PARTY_NOTICES.txt "$out/"
  # The release's notes: its section of the changelog, without the heading.
  awk -v v="$v" 'index($0, "## " v " ") == 1 { on = 1; next } /^## / { on = 0 } on' docs/CHANGELOG.md | sed '1{/^$/d}' > "$out/RELEASE_NOTES.md"
  [ -s "$out/RELEASE_NOTES.md" ] || die "the section of $v in docs/CHANGELOG.md is empty"
}

# Nothing of this machine or of the internal network in what leaves it: the
# project's and the home directory's paths, and the patterns under the heading
# "# confidential" of the pattern file. Its other patterns are for the text of
# tracked files: a binary's symbols match them by chance. Then the checksums.
stage_scan() {
  [ -f "$out/rsg-$v-image-linux-amd64.tar" ] || die "nothing built in $out: run the build stage first"
  esc() { printf '%s' "$1" | sed 's/[][\\.*^$()+?{|]/\\&/g'; }
  # A runner's home is every runner's: a binary built on one, like the bundled
  # scanner, carries it, so there the project's path alone is looked for.
  local dirs=("$PWD") regex="" d conf scan=".tmp/release-scan" found=0 f hit
  [ -n "${GITHUB_ACTIONS:-}" ] || dirs+=("$HOME")
  for d in "${dirs[@]}"; do
    regex="$regex|$(esc "$d")"
    if command -v cygpath >/dev/null 2>&1; then regex="$regex|$(esc "$(cygpath -m "$d")")|$(esc "$(cygpath -w "$d")")"; fi
  done
  regex="${regex#|}"
  if [ -f "$patterns" ]; then
    conf="$(awk '/^# *confidential/{on=1; next} /^#/{on=0} on && NF' "$patterns" | paste -sd'|')"
    [ -n "$conf" ] || die "$patterns has no pattern under a \"# confidential\" heading"
    regex="$regex|$conf"
  fi
  rm -rf "$scan"
  mkdir -p "$scan"
  tar -xf "$out/rsg-$v-image-linux-amd64.tar" -C "$scan"
  while IFS= read -r -d '' f; do
    if gzip -t "$f" 2>/dev/null; then hit=$(gzip -dc "$f" | grep -a -i -E -c "$regex" || true); else hit=$(grep -a -i -E -c "$regex" "$f" || true); fi
    [ "$hit" = 0 ] || { echo "release: $hit line(s) of ${f#"$scan"/} hold a path of this machine or a confidential pattern" >&2; found=1; }
  done < <(find "$scan" "$out" -type f ! -name '*.tar' -print0)
  rm -rf "$scan"
  [ "$found" = 0 ] || die "the artifacts hold what must not leave this machine"
  (cd "$out" && sha256sum rsg-* rsg.example.yaml docker-compose.yml INSTALL.md CHANGELOG.md RELEASE_NOTES.md LICENSE NOTICE THIRD_PARTY_NOTICES.txt > SHA256SUMS)
  ls -l "$out"
  echo "release: $v is built in $out"
}

for s in "${stages[@]}"; do "stage_$s"; done
