package version

import "testing"

// assertAscending checks every pair of an ascending list in both directions.
func assertAscending(t *testing.T, cmp func(a, b string) int, list []string) {
	t.Helper()
	for i, a := range list {
		for j, b := range list {
			want := sign(i - j)
			if got := cmp(a, b); got != want {
				t.Errorf("compare(%q, %q) = %d, want %d", a, b, got, want)
			}
		}
	}
}

func TestComparePEP440Ordering(t *testing.T) {
	// The ordering example of PEP 440 ("Summary of permitted suffixes and
	// relative ordering").
	assertAscending(t, ComparePEP440, []string{
		"1.dev0",
		"1.0.dev456",
		"1.0a1",
		"1.0a2.dev456",
		"1.0a12.dev456",
		"1.0a12",
		"1.0b1.dev456",
		"1.0b2",
		"1.0b2.post345.dev456",
		"1.0b2.post345",
		"1.0rc1.dev456",
		"1.0rc1",
		"1.0",
		"1.0+abc.5",
		"1.0+abc.7",
		"1.0+5",
		"1.0.post456.dev34",
		"1.0.post456",
		"1.0.15",
		"1.1.dev1",
	})
	assertAscending(t, ComparePEP440, []string{
		"bogus", "latest",
		"0.9", "1.0.dev1", "1.0a1.dev1", "1.0a1", "1.0a1.post1.dev1", "1.0a1.post1",
		"1.0b1", "1.0rc1", "1.0", "1.0+local", "1.0.post1.dev1", "1.0.post1",
		"1.0.1", "2.0", "1!0.1",
	})
}

func TestComparePEP440Equal(t *testing.T) {
	for _, c := range [][2]string{
		{"1.0", "1.0.0"},
		{"v1.0", "1.0"},
		{"1.0-alpha.1", "1.0A1"},
		{"1.0c1", "1.0rc1"},
		{"1.0pre1", "1.0rc1"},
		{"1.0preview1", "1.0rc1"},
		{"1.0beta", "1.0b0"},
		{"1.0-1", "1.0.post1"},
		{"1.0-r1", "1.0.post1"},
		{"1.0rev", "1.0.post0"},
		{"1.0-dev", "1.0.dev0"},
		{"1.0+a-b", "1.0+a.b"},
		{"1.0+A", "1.0+a"},
		{"0!1.0", "1.0"},
		{"01.02", "1.2"},
		{" 1.0 ", "1.0"},
	} {
		if got := ComparePEP440(c[0], c[1]); got != 0 {
			t.Errorf("ComparePEP440(%q, %q) = %d, want 0", c[0], c[1], got)
		}
	}
}

func TestComparePEP440Invalid(t *testing.T) {
	for _, v := range []string{"", "1.0-foo", "1..0", "1.0+", "a1.0", "1.0+a..b"} {
		if _, ok := parsePEP440(v); ok {
			t.Errorf("parsePEP440(%q) accepted", v)
		}
		if ComparePEP440(v, "0.0.dev0") != -1 {
			t.Errorf("invalid %q not below a valid version", v)
		}
	}
}
