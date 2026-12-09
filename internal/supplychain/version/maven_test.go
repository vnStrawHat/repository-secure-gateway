package version

import "testing"

func TestCompareMavenPairs(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"1-alpha", "1-beta", -1},
		{"1-beta", "1-milestone", -1},
		{"1-milestone", "1-rc", -1},
		{"1-rc", "1-SNAPSHOT", -1},
		{"1-SNAPSHOT", "1", -1},
		{"1", "1-sp", -1},
		{"1-sp", "1-foo", -1},
		{"1.0", "1", 0},
		{"1.0.0", "1", 0},
		{"1.0.0", "1.0", 0},
		{"1.0.1", "1.0", 1},
		{"1.10", "1.9", 1},
		{"1-1", "1", 1},
		{"1.1", "1-1", 1},
		{"2.0-RC1", "2.0", -1},
		{"2.0-RC1", "2.0-RC2", -1},
		{"1.0.0.Final", "1.0.0", 0},
		{"1.0.0.GA", "1", 0},
		{"1-release", "1", 0},
		{"1a1", "1-alpha-1", 0},
		{"1b2", "1-beta-2", 0},
		{"1m3", "1-milestone-3", 0},
		{"1cr", "1rc", 0},
		{"1-cr-1", "1-rc-1", 0},
		{"1.0rc1", "1-rc-1", 0},
		{"1.0-alpha", "1-alpha", 0},
		{"1a", "1-a", 0},
		{"1a", "1.0.0-a", 0},
		{"1X", "1x", 0},
		{"1.0-beta-10", "1.0-beta-9", 1},
		{"1.0-SNAPSHOT", "1.0", -1},
		{"1.0-SNAPSHOT", "1.0-rc1", 1},
		{"1.0-foo", "1.0", 1},
		{"1.0-foo", "1.0-bar", 1},
		{"1.0-FOO", "1.0-foo", 0},
		{"1.0.0-alpha", "1.0.0", -1},
		{"2", "10", -1},
		{"0002", "2", 0},
		{"1.2.3", "1.2.3.0.0", 0},
		{"1.2.3.1", "1.2.3", 1},
		{"123456789012345678901", "123456789012345678900", 1},
		{"1..1", "1.0.1", 0},
		{"1", "1-1-snapshot", -1},
		{"3.0", "2.99.99", 1},
		{"1.0-jre", "1.0-android", 1},
		{"", "0", 0},
	} {
		if got := CompareMaven(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareMaven(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
		if got := CompareMaven(tc.b, tc.a); got != -tc.want {
			t.Errorf("CompareMaven(%q, %q) = %d, want %d", tc.b, tc.a, got, -tc.want)
		}
	}
}

// Strictly ascending lists from the Maven ordering rules.
var ascending = [][]string{
	{"1-alpha2snapshot", "1-alpha2", "1-alpha-123", "1-beta-2", "1-beta123", "1-m2", "1-m11",
		"1-rc", "1-cr2", "1-rc123", "1-SNAPSHOT", "1", "1-sp", "1-sp2", "1-sp123", "1-abc",
		"1-def", "1-pom-1", "1-1-snapshot", "1-1", "1-2", "1-123"},
	{"2.0", "2-1", "2.0.a", "2.0.0.a", "2.0.2", "2.0.123", "2.1.0", "2.1-a", "2.1b", "2.1-c",
		"2.1-1", "2.1.0.1", "2.2", "2.123", "11.a2", "11.a11", "11.b2", "11.b11", "11.m2",
		"11.m11", "11", "11.a", "11b", "11c", "11m"},
}

// TestCompareMavenSorted checks every pair of each list: reflexivity,
// antisymmetry and the order (which implies transitivity along the list).
func TestCompareMavenSorted(t *testing.T) {
	for _, list := range ascending {
		for i, a := range list {
			for j, b := range list {
				want := 0
				if i < j {
					want = -1
				} else if i > j {
					want = 1
				}
				if got := CompareMaven(a, b); got != want {
					t.Errorf("CompareMaven(%q, %q) = %d, want %d", a, b, got, want)
				}
			}
		}
	}
}
