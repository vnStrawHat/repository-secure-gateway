package version

import "strings"

// apk version tokens, in the order apk-tools gives them.
const (
	apkInvalid = iota - 1
	apkDigitOrZero
	apkDigit
	apkLetter
	apkSuffix
	apkSuffixNo
	apkRevisionNo
	apkEnd
)

var (
	apkPreSuffixes  = []string{"alpha", "beta", "pre", "rc"}
	apkPostSuffixes = []string{"cvs", "svn", "git", "hg", "p"}
)

// apkTokens reads an Alpine version (1.2.3a_rc1_p2-r4) token by token, as
// apk-tools does.
type apkTokens struct {
	s   string
	typ int
}

func (t *apkTokens) next() {
	n := apkInvalid
	s := t.s
	switch {
	case s == "":
		n = apkEnd
	case (t.typ == apkDigit || t.typ == apkDigitOrZero) && s[0] >= 'a' && s[0] <= 'z':
		n = apkLetter
	case t.typ == apkLetter && isDigit(s[0]):
		n = apkDigit
	case t.typ == apkSuffix && isDigit(s[0]):
		n = apkSuffixNo
	default:
		switch s[0] {
		case '.':
			n = apkDigitOrZero
		case '_':
			n = apkSuffix
		case '-':
			if len(s) > 1 && s[1] == 'r' {
				n = apkRevisionNo
				s = s[1:]
			}
		}
		s = s[1:]
	}
	if n < t.typ && !(n == apkDigitOrZero && t.typ == apkDigit || n == apkSuffix && t.typ == apkSuffixNo || n == apkDigit && t.typ == apkLetter) {
		n = apkInvalid
	}
	t.s, t.typ = s, n
}

// value reads the token of the current type and moves to the next one.
func (t *apkTokens) value() int {
	if t.s == "" {
		t.typ = apkEnd
		return 0
	}
	v, i := 0, 0
	nt := apkInvalid
	switch t.typ {
	case apkDigitOrZero:
		if t.s[0] == '0' { // leading zeros: a fraction, compared as a smaller value
			for i < len(t.s) && t.s[i] == '0' {
				i++
			}
			nt, v = apkDigit, -i
			break
		}
		fallthrough
	case apkDigit, apkSuffixNo, apkRevisionNo:
		for i < len(t.s) && isDigit(t.s[i]) && v < 1<<40 {
			v = v*10 + int(t.s[i]-'0')
			i++
		}
	case apkLetter:
		v, i = int(t.s[0]), 1
	case apkSuffix:
		found := false
		for k, p := range apkPreSuffixes {
			if strings.HasPrefix(t.s, p) {
				v, i, found = k-len(apkPreSuffixes), len(p), true
				break
			}
		}
		if !found {
			for k, p := range apkPostSuffixes {
				if strings.HasPrefix(t.s, p) {
					v, i, found = k, len(p), true
					break
				}
			}
		}
		if !found {
			t.typ = apkInvalid
			return -1
		}
	default:
		t.typ = apkInvalid
		return -1
	}
	t.s = t.s[i:]
	switch {
	case nt != apkInvalid:
		t.typ = nt
	case t.s == "":
		t.typ = apkEnd
	default:
		t.next()
	}
	return v
}

// CompareAPK orders Alpine package versions as apk version -t does.
func CompareAPK(a, b string) int {
	ta, tb := &apkTokens{s: a, typ: apkDigit}, &apkTokens{s: b, typ: apkDigit}
	av, bv := 0, 0
	for ta.typ == tb.typ && ta.typ != apkEnd && ta.typ != apkInvalid && av == bv {
		av, bv = ta.value(), tb.value()
	}
	switch {
	case av < bv:
		return -1
	case av > bv:
		return 1
	case ta.typ == tb.typ:
		return 0
	}
	// Equal so far: the longer version is newer unless it goes on with a pre-release suffix.
	if ta.typ == apkSuffix && ta.value() < 0 {
		return -1
	}
	if tb.typ == apkSuffix && tb.value() < 0 {
		return 1
	}
	switch {
	case ta.typ > tb.typ:
		return -1
	case tb.typ > ta.typ:
		return 1
	}
	return 0
}
