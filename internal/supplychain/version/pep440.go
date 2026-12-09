package version

import (
	"regexp"
	"strings"
)

// pep440Pattern is the version grammar of PEP 440 (appendix B), applied to a
// lowercased, trimmed string.
var pep440Pattern = regexp.MustCompile(`^v?` +
	`(?:(?P<epoch>[0-9]+)!)?` +
	`(?P<release>[0-9]+(?:\.[0-9]+)*)` +
	`(?:[-_.]?(?P<pre_l>alpha|beta|preview|pre|rc|a|b|c)[-_.]?(?P<pre_n>[0-9]+)?)?` +
	`(?:-(?P<post_n1>[0-9]+)|[-_.]?(?P<post_l>post|rev|r)[-_.]?(?P<post_n2>[0-9]+)?)?` +
	`(?:[-_.]?(?P<dev_l>dev)[-_.]?(?P<dev_n>[0-9]+)?)?` +
	`(?:\+(?P<local>[a-z0-9]+(?:[-_.][a-z0-9]+)*))?$`)

// Pre-release ranks; pep440DevOnly puts "1.0.dev1" below every pre-release
// of 1.0 and pep440Final puts a version without a pre-release above them.
const (
	pep440DevOnly = iota
	pep440Alpha
	pep440Beta
	pep440RC
	pep440Final
)

type pep440 struct {
	epoch   string
	release []string
	preRank int
	preN    string
	post    bool
	postN   string
	dev     bool
	devN    string
	local   []string // nil when absent
}

// ComparePEP440 returns -1, 0 or 1 as a is lower than, equal to or higher
// than b under PEP 440 ordering:
//
//   - epoch ("N!"), then the release compared numerically with trailing
//     zeros ignored (1.0 == 1.0.0);
//   - for one release: dev < pre-release (a < b < rc) < final < post, with
//     a dev release of a pre or post release just below it;
//   - a local version ("+...") sorts above the same public version; local
//     segments compare numerically when all digits, else lexically, and a
//     numeric segment is above an alphanumeric one.
//
// Spellings are normalized (case, separators, alpha/beta/c/pre/preview,
// rev/r, "-N" post releases, implicit 0). Strings that do not parse sort
// below every valid version and compare lexically among themselves.
func ComparePEP440(a, b string) int {
	pa, okA := parsePEP440(a)
	pb, okB := parsePEP440(b)
	switch {
	case !okA && !okB:
		return strings.Compare(a, b)
	case !okA:
		return -1
	case !okB:
		return 1
	}
	if c := compareNumeric(pa.epoch, pb.epoch); c != 0 {
		return c
	}
	for i := 0; i < len(pa.release) || i < len(pb.release); i++ {
		if c := compareNumeric(pep440At(pa.release, i), pep440At(pb.release, i)); c != 0 {
			return c
		}
	}
	if c := sign(pa.preRank - pb.preRank); c != 0 {
		return c
	}
	if c := compareNumeric(pa.preN, pb.preN); c != 0 {
		return c
	}
	if c := pep440Flag(pa.post, pb.post, false); c != 0 {
		return c
	}
	if c := compareNumeric(pa.postN, pb.postN); c != 0 {
		return c
	}
	if c := pep440Flag(pa.dev, pb.dev, true); c != 0 {
		return c
	}
	if c := compareNumeric(pa.devN, pb.devN); c != 0 {
		return c
	}
	return pep440CompareLocal(pa.local, pb.local)
}

func parsePEP440(v string) (pep440, bool) {
	m := pep440Pattern.FindStringSubmatch(strings.ToLower(strings.TrimSpace(v)))
	if m == nil {
		return pep440{}, false
	}
	g := func(name string) string { return m[pep440Pattern.SubexpIndex(name)] }
	p := pep440{epoch: g("epoch"), release: strings.Split(g("release"), "."), preRank: pep440Final}
	switch g("pre_l") {
	case "a", "alpha":
		p.preRank = pep440Alpha
	case "b", "beta":
		p.preRank = pep440Beta
	case "rc", "c", "pre", "preview":
		p.preRank = pep440RC
	}
	p.preN = g("pre_n")
	if g("post_n1") != "" || g("post_l") != "" {
		p.post, p.postN = true, g("post_n1")+g("post_n2")
	}
	p.dev, p.devN = g("dev_l") != "", g("dev_n")
	if p.dev && !p.post && p.preRank == pep440Final {
		p.preRank = pep440DevOnly
	}
	if l := g("local"); l != "" {
		p.local = strings.FieldsFunc(l, func(r rune) bool { return r == '-' || r == '_' || r == '.' })
	}
	return p, true
}

func pep440At(s []string, i int) string {
	if i < len(s) {
		return s[i]
	}
	return "0"
}

// pep440Flag orders presence of a suffix: absent is lower, or higher when
// absentHigh (a version without a dev part is above its dev releases).
func pep440Flag(a, b, absentHigh bool) int {
	if a == b {
		return 0
	}
	if a != absentHigh {
		return 1
	}
	return -1
}

func pep440CompareLocal(a, b []string) int {
	if c := pep440Flag(a != nil, b != nil, false); c != 0 {
		return c
	}
	for i := 0; i < len(a) && i < len(b); i++ {
		na, nb := isDigits(a[i]), isDigits(b[i])
		var c int
		switch {
		case na && nb:
			c = compareNumeric(a[i], b[i])
		case na:
			c = 1
		case nb:
			c = -1
		default:
			c = strings.Compare(a[i], b[i])
		}
		if c != 0 {
			return c
		}
	}
	return sign(len(a) - len(b))
}
