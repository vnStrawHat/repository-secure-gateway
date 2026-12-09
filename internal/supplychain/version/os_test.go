package version

import "testing"

// Each pair is in increasing order; the cases come from the tools' own
// documentation and tests.
func TestOSOrder(t *testing.T) {
	for _, c := range []struct {
		name string
		cmp  func(a, b string) int
		asc  [][2]string
	}{
		{"dpkg", CompareDpkg, [][2]string{
			{"1.0", "1.0-1"}, {"1.0~rc1", "1.0"}, {"1.0~~a", "1.0~"}, {"2.0", "1:0.1"}, {"1.0", "1.0+dfsg"},
			{"1.2-3", "1.2-3+b1"}, {"1.2-3+b1", "1.2-3+deb12u1"}, {"2.4-1", "2.30-1"}, {"1.0", "1.0a"}, {"1.0a", "1.0+"},
			{"3.0.0~~alpha1-1", "3.0.0-1"}, {"1.1.1n-0+deb10u6", "1.1.1n-1"},
		}},
		{"rpm", CompareRPM, [][2]string{
			{"1.0", "1.0.1"}, {"1.0~rc1", "1.0"}, {"1.0", "1.0^git1"}, {"1.0^git1", "1.0.1"}, {"2.0-1", "1:1.0-1"},
			{"1.0-1.el9", "1.0-1.el9_1"}, {"9", "10"}, {"a", "1"}, {"1.0", "1.0a"}, {"0:3.0.7-6.el9_5", "1:3.0.1-43.el9_0"},
			{"1:3.0.7-27.el9", "1:3.0.7-28.el9_4"}, {"2.34-100.el9", "2.34-100.el9_4.2"},
		}},
		{"apk", CompareAPK, [][2]string{
			{"1.0", "1.0-r1"}, {"1.0_alpha1", "1.0_beta"}, {"1.0_rc1", "1.0"}, {"1.0", "1.0_p1"}, {"1.0", "1.0a"},
			{"1.0", "1.0.1"}, {"1.2", "1.10"}, {"1.02", "1.1"}, {"2.4.54-r3", "2.4.55-r0"}, {"1.0_rc1", "1.0_rc2"},
			{"3.3.1-r0", "3.3.2-r0"}, {"1.36.1-r29", "1.36.1-r31"},
		}},
	} {
		for _, p := range c.asc {
			if got := c.cmp(p[0], p[1]); got != -1 {
				t.Errorf("%s %s vs %s: %d, want -1", c.name, p[0], p[1], got)
			}
			if got := c.cmp(p[1], p[0]); got != 1 {
				t.Errorf("%s %s vs %s: %d, want 1", c.name, p[1], p[0], got)
			}
			if c.cmp(p[0], p[0]) != 0 {
				t.Errorf("%s %s not equal to itself", c.name, p[0])
			}
		}
	}
	for _, eq := range [][2]string{{"1.01", "1.1"}, {"0:1.0-1", "1.0-1"}} {
		if CompareRPM(eq[0], eq[1]) != 0 {
			t.Errorf("rpm %s == %s", eq[0], eq[1])
		}
	}
	if CompareDpkg("0:1.0", "1.0") != 0 || CompareDpkg("1.0-0", "1.0") != 0 {
		t.Error("dpkg equal forms")
	}
}
