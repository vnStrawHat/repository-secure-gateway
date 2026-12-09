package version

import (
	"strconv"
	"strings"
)

// CompareRPM orders RPM versions ([epoch:]version[-release]) as rpm does,
// a missing epoch being 0.
func CompareRPM(a, b string) int {
	ea, va, ra := splitRPM(a)
	eb, vb, rb := splitRPM(b)
	if ea != eb {
		return sign(ea - eb)
	}
	if c := Rpmvercmp(va, vb); c != 0 {
		return c
	}
	return Rpmvercmp(ra, rb)
}

func splitRPM(v string) (epoch int, version, release string) {
	if e, rest, ok := strings.Cut(v, ":"); ok {
		epoch, _ = strconv.Atoi(e)
		v = rest
	}
	version, release, _ = strings.Cut(v, "-")
	return epoch, version, release
}

// Rpmvercmp compares one version or release field (rpm 4.15+: ~ sorts
// before everything, ^ after the end but before anything else).
func Rpmvercmp(a, b string) int {
	if a == b {
		return 0
	}
	i, j := 0, 0
	sep := func(c byte) bool { return !isDigit(c) && !isAlpha(c) && c != '~' && c != '^' }
	for i < len(a) || j < len(b) {
		for i < len(a) && sep(a[i]) {
			i++
		}
		for j < len(b) && sep(b[j]) {
			j++
		}
		ai, bj := i < len(a), j < len(b)
		if ai && a[i] == '~' || bj && b[j] == '~' {
			if !ai || a[i] != '~' {
				return 1
			}
			if !bj || b[j] != '~' {
				return -1
			}
			i, j = i+1, j+1
			continue
		}
		if ai && a[i] == '^' || bj && b[j] == '^' {
			switch {
			case !ai:
				return -1
			case !bj:
				return 1
			case a[i] != '^':
				return 1
			case b[j] != '^':
				return -1
			}
			i, j = i+1, j+1
			continue
		}
		if !ai || !bj {
			break
		}
		si, sj := i, j
		num := isDigit(a[i])
		class := isAlpha
		if num {
			class = isDigit
		}
		for i < len(a) && class(a[i]) {
			i++
		}
		for j < len(b) && class(b[j]) {
			j++
		}
		if j == sj { // different kinds: a number is newer than letters
			if num {
				return 1
			}
			return -1
		}
		x, y := a[si:i], b[sj:j]
		if num {
			x, y = strings.TrimLeft(x, "0"), strings.TrimLeft(y, "0")
			if len(x) != len(y) {
				return sign(len(x) - len(y))
			}
		}
		if c := strings.Compare(x, y); c != 0 {
			return c
		}
	}
	switch {
	case i >= len(a) && j >= len(b):
		return 0
	case i < len(a):
		return 1
	}
	return -1
}
