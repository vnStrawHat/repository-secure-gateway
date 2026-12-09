package version

import "testing"

func TestCompareSemverPairs(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"1.10.0", "1.9.0", 1},
		{"1.0.0+build", "1.0.0", 0},
		{"1.0.0+a", "1.0.0+b", 0},
		{"v1.2.3", "1.2.3", 0},
		{"01.2.3", "1.2.3", 0},
		{"2.0.0", "10.0.0", -1},
		{"1.0.0", "1.0.1", -1},
		{"1.0.0-rc.1", "1.0.0", -1},
		{"1.0.0-1", "1.0.0-a", -1},
		{"1.0.0-2", "1.0.0-10", -1},
		{"1.0.0-a.b", "1.0.0-a.b", 0},
		{"99999999999999999999.0.0", "99999999999999999998.0.0", 1},
		{"0.0.1", "1.0", 1},              // invalid sorts below valid
		{"1.0", "latest", -1},            // invalid: lexical
		{"1.0.0-", "1.0.0-alpha", -1},    // empty prerelease is invalid
		{"1.0.0-a..b", "0.0.0", -1},      // empty identifier is invalid
		{"1.0.0-a_b", "0.0.1-alpha", -1}, // bad character is invalid
	} {
		if got := CompareSemver(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareSemver(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
		if got := CompareSemver(tc.b, tc.a); got != -tc.want {
			t.Errorf("CompareSemver(%q, %q) = %d, want %d", tc.b, tc.a, got, -tc.want)
		}
	}
}

func TestCompareSemverChain(t *testing.T) {
	chain := []string{"1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-alpha.beta", "1.0.0-beta",
		"1.0.0-beta.2", "1.0.0-beta.11", "1.0.0-rc.1", "1.0.0"}
	for i := range chain {
		for j := range chain {
			want := sign(i - j)
			if got := CompareSemver(chain[i], chain[j]); got != want {
				t.Errorf("CompareSemver(%q, %q) = %d, want %d", chain[i], chain[j], got, want)
			}
		}
	}
}

func TestIsPrerelease(t *testing.T) {
	for v, want := range map[string]bool{
		"1.0.0":         false,
		"1.0.0-beta.1":  true,
		"v2.0.0-rc.1":   true,
		"1.0.0+build-7": false,
		"1.0-beta":      true,
		"latest":        false,
	} {
		if got := IsPrerelease(v); got != want {
			t.Errorf("IsPrerelease(%q) = %v, want %v", v, got, want)
		}
	}
}
