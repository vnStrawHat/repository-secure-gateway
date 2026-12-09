package policy

import (
	"strings"

	"rsg/internal/supplychain/version"
)

// Compare orders two versions with the format's comparer.
func Compare(format, a, b string) int {
	switch format {
	case "maven":
		return version.CompareMaven(a, b)
	case "pypi":
		return version.ComparePEP440(a, b)
	case "go":
		return version.CompareSemver(strings.TrimPrefix(a, "v"), strings.TrimPrefix(b, "v"))
	case "apk":
		return version.CompareAPK(a, b)
	case "apt":
		return version.CompareDpkg(a, b)
	case "yum":
		return version.CompareRPM(a, b)
	default:
		return version.CompareSemver(a, b)
	}
}

// glob matches s against a pattern where * is any run of characters.
func glob(pattern, s string) bool {
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		return pattern == s
	}
	if !strings.HasPrefix(s, parts[0]) {
		return false
	}
	s = s[len(parts[0]):]
	for _, p := range parts[1 : len(parts)-1] {
		i := strings.Index(s, p)
		if i < 0 {
			return false
		}
		s = s[i+len(p):]
	}
	return strings.HasSuffix(s, parts[len(parts)-1])
}

// PackageMatches reports whether a package key matches a pattern (spec 018).
func PackageMatches(format, pattern, key string) bool {
	if format == "npm" || format == "pypi" {
		pattern, key = strings.ToLower(pattern), strings.ToLower(key)
	}
	return glob(pattern, key)
}

// VersionMatches reports whether v is in a range: "" or "*" for all; a
// Docker tag glob; else comma-separated comparators that must all hold.
func VersionMatches(format, rng, v string) bool {
	rng = strings.TrimSpace(rng)
	if rng == "" || rng == "*" {
		return true
	}
	if format == "docker" {
		return glob(rng, v)
	}
	for _, c := range strings.Split(rng, ",") {
		op, want := splitOp(c)
		d := Compare(format, v, want)
		ok := map[string]bool{"": d == 0, "=": d == 0, ">=": d >= 0, ">": d > 0, "<=": d <= 0, "<": d < 0}[op]
		if !ok {
			return false
		}
	}
	return true
}

// ValidRange reports whether a version range parses.
func ValidRange(format, rng string) bool {
	rng = strings.TrimSpace(rng)
	if rng == "" || rng == "*" || format == "docker" {
		return true
	}
	for _, c := range strings.Split(rng, ",") {
		if _, want := splitOp(c); want == "" || strings.ContainsAny(want, "<>= ") {
			return false
		}
	}
	return true
}

// splitOp splits a comparator into its operator ("" for equality) and version.
func splitOp(c string) (string, string) {
	c = strings.TrimSpace(c)
	for _, op := range []string{">=", "<=", ">", "<", "="} {
		if rest, ok := strings.CutPrefix(c, op); ok {
			return op, strings.TrimSpace(rest)
		}
	}
	return "", c
}

var severityRank = map[string]int{"LOW": 1, "MEDIUM": 2, "HIGH": 3, "CRITICAL": 4}
