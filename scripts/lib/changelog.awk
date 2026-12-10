# The body of a release's section of the changelog, for scripts/bump.sh (spec
# 072), from the commits of the release (003, "Commit messages"):
#   git log --format='%s%x1f%b%x1e' <last>..HEAD | awk -f changelog.awk
# Breaking changes first, each with what its BREAKING CHANGE footer asks of a
# user; then what a user gets, by part of the product and by kind. A commit of
# another type changes nothing a user sees. POSIX awk: a runner's is mawk.
BEGIN {
  RS = "\036"; FS = "\037"
  # The parts, in the order they are printed; "" is a commit without a scope.
  nparts = split("repository supplychain security api web storage platform image chart release dev", parts, " ")
  parts[++nparts] = ""
  name["repository"] = "Repositories"; name["supplychain"] = "Supply chain"; name["security"] = "Security"
  name["api"] = "API"; name["web"] = "Web UI"; name["storage"] = "Storage"; name["platform"] = "Platform"
  name["image"] = "Container image"; name["chart"] = "Helm chart"; name["release"] = "Release"
  name["dev"] = "Development"; name[""] = "General"
  nkinds = split("feat fix perf", kinds, " ")
  kind["feat"] = "Added"; kind["fix"] = "Fixed"; kind["perf"] = "Faster"
}
{
  subject = $1; body = $2
  gsub(/^[ \n]+|[ \n]+$/, "", subject)
  if (!match(subject, /^[a-z]+(\([^)]*\))?!?: /)) next
  head = substr(subject, 1, RLENGTH); text = substr(subject, RLENGTH + 1)
  type = head; sub(/[(!:].*$/, "", type)
  scope = ""
  if (match(head, /\([^)]*\)/)) scope = substr(head, RSTART + 1, RLENGTH - 2)
  if (!(scope in name)) scope = ""

  # The footer runs to the next footer or to a blank line.
  must = ""
  if (match(body, /(^|\n)BREAKING[ -]CHANGE: /)) {
    must = substr(body, RSTART + RLENGTH)
    if (match(must, /\n\n|\n[A-Za-z-]+: /)) must = substr(must, 1, RSTART - 1)
    gsub(/[ \n]+/, " ", must); sub(/ $/, "", must)
  }
  if (head ~ /!: $/ || must != "") {
    breaking = breaking "- **" name[scope] "**: " text "\n"
    if (must != "") breaking = breaking "  " must "\n"
    next
  }
  if (type in kind) items[scope, type] = items[scope, type] "- " text "\n"
}
END {
  if (breaking != "") { printf "### Breaking changes\n\n%s\n", breaking; any = 1 }
  for (p = 1; p <= nparts; p++) {
    scope = parts[p]; titled = 0
    for (k = 1; k <= nkinds; k++) {
      type = kinds[k]
      if (!((scope, type) in items)) continue
      if (!titled) { printf "### %s\n\n", name[scope]; titled = 1 }
      printf "#### %s\n\n%s\n", kind[type], items[scope, type]
      any = 1
    }
  }
  if (!any) print "Nothing a user sees changed.\n"
}
