package intel

import "testing"

func TestAffects(t *testing.T) {
	intro := func(v string) Event { return Event{Introduced: v} }
	fixed := func(v string) Event { return Event{Fixed: v} }
	last := func(v string) Event { return Event{LastAffected: v} }
	limit := func(v string) Event { return Event{Limit: v} }
	rng := func(typ string, ev ...Event) Affected { return Affected{Ranges: []Range{{Type: typ, Events: ev}}} }

	twoRanges := Affected{Ranges: []Range{
		{Type: "ECOSYSTEM", Events: []Event{intro("1.0.0"), fixed("1.2.0")}},
		{Type: "ECOSYSTEM", Events: []Event{intro("2.0.0"), fixed("2.0.3")}},
	}}
	// Events of one range listed out of order.
	unsorted := rng("SEMVER", fixed("4.0.0"), intro("3.0.0"), fixed("2.0.0"), intro("0"))

	for _, c := range []struct {
		name, eco, v string
		a            Affected
		want         bool
	}{
		{"introduced 0 below fix", "npm", "1.4.9", rng("SEMVER", intro("0"), fixed("1.5.0")), true},
		{"introduced 0 at fix", "npm", "1.5.0", rng("SEMVER", intro("0"), fixed("1.5.0")), false},
		{"introduced 0 prerelease of fix", "npm", "1.5.0-rc.1", rng("SEMVER", intro("0"), fixed("1.5.0")), true},
		{"before introduced", "npm", "0.9.0", rng("SEMVER", intro("1.0.0"), fixed("1.5.0")), false},
		{"at introduced", "npm", "1.0.0", rng("SEMVER", intro("1.0.0"), fixed("1.5.0")), true},
		{"no end", "npm", "99.0.0", rng("SEMVER", intro("1.0.0")), true},
		{"last_affected inclusive", "npm", "2.3.4", rng("SEMVER", intro("0"), last("2.3.4")), true},
		{"after last_affected", "npm", "2.3.5", rng("SEMVER", intro("0"), last("2.3.4")), false},
		{"limit exclusive", "npm", "3.0.0", rng("SEMVER", intro("1.0.0"), limit("3.0.0")), false},
		{"below limit", "npm", "2.9.0", rng("SEMVER", intro("1.0.0"), limit("3.0.0")), true},
		{"limit star", "npm", "9.0.0", rng("SEMVER", intro("1.0.0"), limit("*")), true},
		{"first of two ranges", "Maven", "1.1", twoRanges, true},
		{"between two ranges", "Maven", "1.5.0", twoRanges, false},
		{"second of two ranges", "Maven", "2.0.2", twoRanges, true},
		{"after both ranges", "Maven", "2.0.3", twoRanges, false},
		{"maven qualifier", "Maven", "1.2.0-beta-1", twoRanges, true},
		{"unsorted first interval", "npm", "1.0.0", unsorted, true},
		{"unsorted gap", "npm", "2.5.0", unsorted, false},
		{"unsorted second interval", "npm", "3.5.0", unsorted, true},
		{"unsorted after", "npm", "4.0.0", unsorted, false},
		{"go v prefix", "Go", "v1.2.3", rng("SEMVER", intro("1.2.0"), fixed("1.2.4")), true},
		{"go v prefix fixed", "Go", "v1.2.4", rng("SEMVER", intro("1.2.0"), fixed("1.2.4")), false},
		{"go pseudo-version", "Go", "v0.0.0-20230101000000-abcdefabcdef", rng("SEMVER", intro("0"), fixed("0.1.0")), true},
		{"pypi pre-release in range", "PyPI", "2.0rc1", rng("ECOSYSTEM", intro("1.0"), fixed("2.0")), true},
		{"pypi final fixed", "PyPI", "2.0", rng("ECOSYSTEM", intro("1.0"), fixed("2.0")), false},
		{"pypi post of fix", "PyPI", "2.0.post1", rng("ECOSYSTEM", intro("1.0"), fixed("2.0")), false},
		{"pypi dev before introduced", "PyPI", "1.0.dev3", rng("ECOSYSTEM", intro("1.0"), fixed("2.0")), false},
		{"pypi normalized spelling", "PyPI", "1.5.0", rng("ECOSYSTEM", intro("1.5"), last("1.5")), true},
		{"unknown ecosystem", "Hex", "1.0.0", rng("ECOSYSTEM", intro("0")), false},
		{"unknown range type", "npm", "1.0.0", rng("GIT", intro("0")), false},
		{"invalid version under introduced 0", "npm", "latest", rng("SEMVER", intro("0"), fixed("1.0.0")), true},
		{"versions list", "npm", "1.0.1", Affected{Versions: []string{"1.0.0", "1.0.1"}}, true},
		{"versions list miss", "npm", "1.0.2", Affected{Versions: []string{"1.0.0", "1.0.1"}}, false},
		{"go versions list v prefix", "Go", "v1.0.1", Affected{Versions: []string{"1.0.1"}}, true},
		{"empty", "npm", "1.0.0", Affected{}, false},
	} {
		if got := Affects(c.eco, c.v, c.a); got != c.want {
			t.Errorf("%s: Affects(%q, %q) = %v, want %v", c.name, c.eco, c.v, got, c.want)
		}
	}
}
