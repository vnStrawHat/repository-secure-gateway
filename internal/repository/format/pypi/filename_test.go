package pypi

import "testing"

func TestNormalize(t *testing.T) {
	for _, in := range []string{"Friendly-Bard", "FRIENDLY-BARD", "friendly.bard", "friendly_bard", "friendly--bard", "FrIeNdLy-._.-bArD"} {
		if got := Normalize(in); got != "friendly-bard" {
			t.Errorf("Normalize(%q) = %q", in, got)
		}
	}
}

func TestParseFilename(t *testing.T) {
	for _, tc := range []struct {
		file string
		want Dist
	}{
		{"six-1.16.0-py2.py3-none-any.whl", Dist{"six", "1.16.0", "wheel"}},
		{"demo_pkg-2.0-1-cp312-cp312-manylinux_2_17_x86_64.whl", Dist{"demo-pkg", "2.0", "wheel"}},
		{"zope.interface-6.4-cp312-cp312-win_amd64.whl", Dist{"zope-interface", "6.4", "wheel"}},
		{"Friendly_Bard-1.0rc1-py3-none-any.whl", Dist{"friendly-bard", "1.0rc1", "wheel"}},
		{"python-dateutil-2.9.0.tar.gz", Dist{"python-dateutil", "2.9.0", "sdist"}},
		{"zope.interface-6.4.tar.gz", Dist{"zope-interface", "6.4", "sdist"}},
		{"six-1.16.0.zip", Dist{"six", "1.16.0", "sdist"}},
		{"Old_Pkg-0.1.tar.bz2", Dist{"old-pkg", "0.1", "sdist"}},
		{"old-pkg-0.2.tgz", Dist{"old-pkg", "0.2", "sdist"}},
		{"pkg-1.0-post1.tar.gz", Dist{"pkg", "1.0-post1", "sdist"}},
	} {
		got, err := ParseFilename(tc.file)
		if err != nil || got != tc.want {
			t.Errorf("ParseFilename(%q) = %+v, %v; want %+v", tc.file, got, err, tc.want)
		}
	}
}

func TestParseFilenameErrors(t *testing.T) {
	for _, file := range []string{
		"six-1.16.0-py2.7.egg",
		"pkg-1.0.win32.exe",
		"pkg.tar.gz",
		"pkg-dev.tar.gz",
		"-1.0.tar.gz",
		"six-1.16.0-any.whl",
		"six-1.16.0-x1-py3-none-any.whl",
		"six-1.16.0-1-2-py3-none-any.whl",
		"six--py3-none-any.whl",
		"README",
	} {
		if d, err := ParseFilename(file); err == nil {
			t.Errorf("ParseFilename(%q) = %+v, want error", file, d)
		}
	}
}
