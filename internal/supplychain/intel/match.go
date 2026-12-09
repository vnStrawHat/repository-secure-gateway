package intel

import (
	"slices"
	"strings"

	"rsg/internal/supplychain/version"
)

// Affects reports whether version of a package in ecosystem is affected:
// it is listed in a.Versions or lies in one of a.Ranges under the OSV
// evaluation rules. A version that does not parse sorts below every valid
// one, so it falls inside ranges introduced at "0".
func Affects(ecosystem, v string, a Affected) bool {
	for _, x := range a.Versions {
		if x == v || ecosystem == ecoGo && strings.TrimPrefix(x, "v") == strings.TrimPrefix(v, "v") {
			return true
		}
	}
	for _, r := range a.Ranges {
		if cmp := matchComparer(ecosystem, r.Type); cmp != nil && matchRange(v, r.Events, cmp) {
			return true
		}
	}
	return false
}

// matchComparer returns the version order of a range, or nil when unknown.
// CompareSemver tolerates the leading "v" of Go versions.
func matchComparer(ecosystem, rangeType string) func(a, b string) int {
	if rangeType == "SEMVER" {
		return version.CompareSemver
	}
	if rangeType != "ECOSYSTEM" {
		return nil
	}
	switch ecosystem {
	case ecoMaven:
		return version.CompareMaven
	case ecoNPM, ecoGo:
		return version.CompareSemver
	case ecoPyPI:
		return version.ComparePEP440
	case "Alpine":
		return version.CompareAPK
	case "Debian", "Ubuntu":
		return version.CompareDpkg
	case "AlmaLinux", "Rocky Linux", "Red Hat":
		return version.CompareRPM
	}
	return nil
}

// matchRange walks the events sorted by version: introduced opens the
// range, fixed and limit close it before their version, last_affected
// closes it after its version.
func matchRange(v string, events []Event, cmp func(a, b string) int) bool {
	affected := false
	for _, e := range sortEvents(events, cmp) {
		switch {
		case e.Introduced != "":
			if e.Introduced == "0" || cmp(v, e.Introduced) >= 0 {
				affected = true
			}
		case e.Fixed != "":
			if cmp(v, e.Fixed) >= 0 {
				affected = false
			}
		case e.LastAffected != "":
			if cmp(v, e.LastAffected) > 0 {
				affected = false
			}
		case e.Limit != "" && e.Limit != "*":
			if cmp(v, e.Limit) >= 0 {
				affected = false
			}
		}
	}
	return affected
}

// SortEvents returns the events of a range in the order a version is matched
// against them, or as stored when the range's version order is unknown (such
// a range matches nothing).
func SortEvents(ecosystem string, r Range) []Event {
	if cmp := matchComparer(ecosystem, r.Type); cmp != nil {
		return sortEvents(r.Events, cmp)
	}
	return r.Events
}

// sortEvents orders a copy of the events by version, "introduced: 0" first.
func sortEvents(events []Event, cmp func(a, b string) int) []Event {
	at := func(e Event) string { return e.Introduced + e.Fixed + e.LastAffected + e.Limit }
	sorted := slices.Clone(events)
	slices.SortStableFunc(sorted, func(x, y Event) int {
		switch {
		case x.Introduced == "0" && y.Introduced == "0":
			return 0
		case x.Introduced == "0":
			return -1
		case y.Introduced == "0":
			return 1
		}
		return cmp(at(x), at(y))
	})
	return sorted
}
