package repo

import (
	"fmt"
	"regexp"
	"strings"
)

// PathFilter limits which paths a proxy repository requests upstream.
// Patterns match the path without its leading "/": "*" stays inside one
// segment, "**" crosses segments, "?" is one character.
type PathFilter struct {
	Mode     string   `json:"mode"` // allow | block
	Patterns []string `json:"patterns"`
}

func globRE(p string) (*regexp.Regexp, error) {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(p); i++ {
		switch c := p[i]; {
		case c == '*' && i+1 < len(p) && p[i+1] == '*':
			b.WriteString(".*")
			i++
		case c == '*':
			b.WriteString("[^/]*")
		case c == '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}

// Allows reports whether path (with or without a leading "/") may go
// upstream. A nil filter allows everything.
func (f *PathFilter) Allows(path string) bool {
	if f == nil {
		return true
	}
	path = strings.TrimPrefix(path, "/")
	matched := false
	for _, p := range f.Patterns {
		if re, err := globRE(p); err == nil && re.MatchString(path) {
			matched = true
			break
		}
	}
	return matched == (f.Mode == "allow")
}

// validate adds field errors under prefix ("proxy.path_filter").
func (f *PathFilter) validate(prefix string, fields map[string]string) {
	if f.Mode != "allow" && f.Mode != "block" {
		fields[prefix+".mode"] = "must be allow or block"
	}
	if len(f.Patterns) == 0 || len(f.Patterns) > 100 {
		fields[prefix+".patterns"] = "1 to 100 patterns"
	}
	for i, p := range f.Patterns {
		if _, err := globRE(p); err != nil || p == "" {
			fields[fmt.Sprintf("%s.patterns[%d]", prefix, i)] = "invalid pattern"
		}
	}
}
