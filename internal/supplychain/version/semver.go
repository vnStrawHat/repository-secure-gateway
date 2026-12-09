package version

import "strings"

// CompareSemver returns -1, 0 or 1 as a is lower than, equal to or higher
// than b under SemVer 2.0.0 precedence:
//
//   - major.minor.patch compare numerically (any size; leading zeros are
//     tolerated and ignored).
//   - A version with a prerelease is lower than the same version without.
//     Prerelease identifiers compare left to right: numeric ones
//     numerically, alphanumeric ones lexically (ASCII), numeric < alphanumeric,
//     and a shorter set is lower when all its identifiers are equal.
//   - Build metadata ("+...") is ignored; a leading "v" is tolerated.
//   - Strings that do not parse (e.g. "1.0", "latest") sort below every valid
//     version and compare lexically among themselves.
func CompareSemver(a, b string) int {
	pa, okA := parseSemver(a)
	pb, okB := parseSemver(b)
	switch {
	case !okA && !okB:
		return strings.Compare(a, b)
	case !okA:
		return -1
	case !okB:
		return 1
	}
	for i := range 3 {
		if c := compareNumeric(pa.core[i], pb.core[i]); c != 0 {
			return c
		}
	}
	switch {
	case len(pa.pre) == 0 && len(pb.pre) == 0:
		return 0
	case len(pa.pre) == 0:
		return 1
	case len(pb.pre) == 0:
		return -1
	}
	for i := 0; i < len(pa.pre) && i < len(pb.pre); i++ {
		if c := compareIdent(pa.pre[i], pb.pre[i]); c != 0 {
			return c
		}
	}
	return sign(len(pa.pre) - len(pb.pre))
}

// IsPrerelease reports whether v carries a prerelease part ("-..." before
// any build metadata). It does not require v to be a valid version, so
// "1.0-beta" is a prerelease too.
func IsPrerelease(v string) bool {
	v, _, _ = strings.Cut(strings.TrimPrefix(v, "v"), "+")
	return strings.Contains(v, "-")
}

type semver struct {
	core [3]string // digits
	pre  []string
}

func parseSemver(v string) (semver, bool) {
	v, _, _ = strings.Cut(strings.TrimPrefix(v, "v"), "+")
	core, pre, hasPre := strings.Cut(v, "-")
	var s semver
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return s, false
	}
	for i, p := range parts {
		if !isDigits(p) {
			return s, false
		}
		s.core[i] = p
	}
	if hasPre {
		s.pre = strings.Split(pre, ".")
		for _, id := range s.pre {
			if id == "" || strings.Trim(id, "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ-") != "" {
				return s, false
			}
		}
	}
	return s, true
}

func isDigits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

// compareNumeric compares digit strings by value without overflow.
func compareNumeric(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	if len(a) != len(b) {
		return sign(len(a) - len(b))
	}
	return strings.Compare(a, b)
}

func compareIdent(a, b string) int {
	na, nb := isDigits(a), isDigits(b)
	switch {
	case na && nb:
		return compareNumeric(a, b)
	case na:
		return -1
	case nb:
		return 1
	}
	return strings.Compare(a, b)
}

// IsSemver reports whether v is a SemVer 2.0.0 version (a leading "v" is tolerated).
func IsSemver(v string) bool {
	_, ok := parseSemver(v)
	return ok
}
