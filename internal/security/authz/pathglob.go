package authz

import (
	"path"
	"regexp"
	"strings"
)

// PathMatch reports whether p matches pattern segment by segment: `*` and the
// other path.Match syntax work inside one segment, `**` matches any number of
// segments (also none). Both must start with "/".
func PathMatch(pattern, p string) bool {
	if !strings.HasPrefix(pattern, "/") || !strings.HasPrefix(p, "/") {
		return false
	}
	return segs(strings.Split(pattern[1:], "/"), strings.Split(p[1:], "/"))
}

func segs(pat, s []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			for i := 0; i <= len(s); i++ {
				if segs(pat[1:], s[i:]) {
					return true
				}
			}
			return false
		}
		if len(s) == 0 {
			return false
		}
		if ok, err := path.Match(pat[0], s[0]); err != nil || !ok {
			return false
		}
		pat, s = pat[1:], s[1:]
	}
	return len(s) == 0
}

// ValidPathPattern reports whether pattern is usable in a privilege's paths.
func ValidPathPattern(pattern string) bool {
	if !strings.HasPrefix(pattern, "/") || len(pattern) > 200 || strings.ContainsAny(pattern, " \t\r\n") {
		return false
	}
	for _, seg := range strings.Split(pattern[1:], "/") {
		if _, err := path.Match(seg, ""); err != nil {
			return false
		}
	}
	return true
}

// PathRegex returns an anchored regular expression matching the paths that
// PathMatch(pattern, ·) matches, in syntax both Go and PostgreSQL accept
// (spec 034). ok is false for a pattern that can match nothing.
func PathRegex(pattern string) (re string, ok bool) {
	if !ValidPathPattern(pattern) {
		return "", false
	}
	var b strings.Builder
	b.WriteString("^")
	for _, seg := range strings.Split(pattern[1:], "/") {
		if seg == "**" {
			b.WriteString("(?:/[^/]*)*")
			continue
		}
		b.WriteString("/")
		if !segRegex(&b, seg) {
			return "", false
		}
	}
	b.WriteString("$")
	return b.String(), true
}

// PathsRegex joins the patterns' expressions; with none usable, the result
// matches no path.
func PathsRegex(patterns []string) string {
	var res []string
	for _, p := range patterns {
		if re, ok := PathRegex(p); ok {
			res = append(res, re)
		}
	}
	if len(res) == 0 {
		return "^$" // paths start with "/"
	}
	return strings.Join(res, "|")
}

// segRegex writes one path.Match segment (already valid). Classes never
// match "/", as a segment holds none.
func segRegex(b *strings.Builder, seg string) bool {
	rs := []rune(seg)
	for i := 0; i < len(rs); i++ {
		switch c := rs[i]; c {
		case '*':
			b.WriteString("[^/]*")
		case '?':
			b.WriteString("[^/]")
		case '\\':
			i++
			b.WriteString(regexp.QuoteMeta(string(rs[i])))
		case '[':
			i++
			neg := i < len(rs) && rs[i] == '^'
			if neg {
				i++
			}
			var ranges [][2]rune
			for n := 0; rs[i] != ']' || n == 0; n++ {
				lo := rs[i]
				if lo == '\\' {
					i++
					lo = rs[i]
				}
				i++
				hi := lo
				if rs[i] == '-' {
					hi = rs[i+1]
					i += 2
					if hi == '\\' {
						hi = rs[i]
						i++
					}
				}
				if lo <= hi {
					ranges = append(ranges, [2]rune{lo, hi})
				}
			}
			if !neg { // keep "/" out of positive ranges
				var out [][2]rune
				for _, r := range ranges {
					if r[0] < '/' {
						out = append(out, [2]rune{r[0], min(r[1], '/'-1)})
					}
					if r[1] > '/' {
						out = append(out, [2]rune{max(r[0], '/'+1), r[1]})
					}
				}
				if ranges = out; len(ranges) == 0 {
					return false
				}
			}
			b.WriteString("[")
			if neg {
				b.WriteString("^/")
			}
			for _, r := range ranges {
				b.WriteString(classChar(r[0]))
				if r[1] != r[0] {
					b.WriteString("-" + classChar(r[1]))
				}
			}
			b.WriteString("]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	return true
}

func classChar(r rune) string {
	if strings.ContainsRune(`\]-^[`, r) {
		return `\` + string(r)
	}
	return string(r)
}
