#!/usr/bin/env bash
# Set the version of the next release (spec 072): raise the last release's by
# one part, write it into the chart and give the changelog its section, dated
# today. It changes files; committing and tagging is the Release workflow's.
#   scripts/bump.sh patch|minor|major [-n]      -n: print the version, change nothing
#   RELEASE_NOTES="..."   a summary of the release, put at the top of its section
# The last release is the highest tag vX.Y.Z; without one it is 0.0.0, so the
# first release is "minor" (0.1.0) or "major" (1.0.0). Prints the new version.
set -euo pipefail
cd "$(dirname "$0")/.."
die() { echo "bump: $*" >&2; exit 1; }

part="${1:-}"
dry="${2:-}"
chart=deploy/helm/rsg/Chart.yaml
log=docs/CHANGELOG.md

last=$(git tag --list 'v[0-9]*.[0-9]*.[0-9]*' --sort=-v:refname | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | head -n 1 || true)
IFS=. read -r major minor patch <<<"${last#v}"
major=${major:-0} minor=${minor:-0} patch=${patch:-0}
case "$part" in
  patch) next="$major.$minor.$((patch + 1))" ;;
  minor) next="$major.$((minor + 1)).0" ;;
  major) next="$((major + 1)).0.0" ;;
  *) die "usage: scripts/bump.sh patch|minor|major [-n]" ;;
esac
[ -z "$(git tag --list "v$next")" ] || die "the tag v$next exists"

# The chart never goes back: a version prepared by hand is reached, not undercut.
current=$(sed -n 's/^version: //p' "$chart")
[ "$(printf '%s\n%s\n' "$current" "$next" | sort -V | tail -n 1)" = "$next" ] ||
  die "$part of ${last:-no release} is $next, below the chart's $current"

if [ "$dry" = -n ]; then echo "$next"; exit 0; fi
[ -z "$dry" ] || die "usage: scripts/bump.sh patch|minor|major [-n]"

sed -i -e "s/^version: .*/version: $next/" -e "s/^appVersion: .*/appVersion: \"$next\"/" "$chart"

today=$(date -u +%F)
mkdir -p .tmp
if ! grep -q "^## $next " "$log"; then
  # From the commits since the last release (003, "Commit messages"): what a
  # user gets or must do. Other types change nothing a user sees.
  section=".tmp/bump-section.md"
  subjects=$(git log --format=%s ${last:+"$last"..}HEAD)
  list() { # <heading> <extended regex over the subject>
    local found
    found=$(grep -E "$2" <<<"$subjects" | sed -E 's/^[a-z]+(\(([^)]*)\))?!?: (.*)$/- \3 (\2)/; s/ \(\)$//' || true)
    [ -z "$found" ] || printf '### %s\n\n%s\n\n' "$1" "$found"
  }
  {
    printf '## %s - %s\n\n' "$next" "$today"
    body=$(list "Breaking changes" '^[a-z]+(\([^)]*\))?!: '; list "Added" '^feat(\([^)]*\))?: '
           list "Fixed" '^fix(\([^)]*\))?: '; list "Faster" '^perf(\([^)]*\))?: ')
    if [ -n "$body" ]; then printf '%s\n\n' "$body"; else printf 'Nothing a user sees changed.\n\n'; fi
  } > "$section"
  # Before the first section, after the introduction.
  awk -v f="$section" '!done && /^## / { while ((getline line < f) > 0) print line; done = 1 } { print }' "$log" > "$log.new"
  grep -q "^## $next " "$log.new" || { rm -f "$log.new"; die "$log has no section to put $next before"; }
  mv "$log.new" "$log"
  rm -f "$section"
fi
# A section written by hand is kept as it is. Its date becomes the release's,
# and the notes given for this release go right under its heading.
sed -i "s/^## $next .*/## $next - $today/" "$log"
if [ -n "${RELEASE_NOTES:-}" ]; then
  notes=".tmp/bump-notes.md"
  printf '%s\n' "$RELEASE_NOTES" > "$notes"
  awk -v h="## $next - $today" -v f="$notes" '{ print } $0 == h { print ""; while ((getline line < f) > 0) print line }' "$log" > "$log.new"
  mv "$log.new" "$log"
  rm -f "$notes"
fi
echo "$next"
