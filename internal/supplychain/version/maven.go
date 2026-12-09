// Package version orders version strings by the rules of each ecosystem.
package version

import (
	"strconv"
	"strings"
)

// CompareMaven returns -1, 0 or 1 as a is lower than, equal to or higher
// than b under the Maven ordering rules (the classic 3.x item model):
//
//   - The version is lowercased and split into items on '.', '-' and on
//     every transition between digits and letters. '-' and a transition
//     open a nested list, so "1-1" is [1, [1]] and "1a1" is [1, [alpha, [1]]].
//     An empty item ("1..1") is the number 0.
//   - Numeric items compare numerically (any size).
//   - Qualifiers order alpha < beta < milestone < rc = cr < snapshot <
//     "" = ga = final = release < sp < any unknown qualifier; unknown
//     qualifiers compare lexically (case-insensitively, as everything is
//     lowercased). a, b and m directly followed by a digit mean alpha, beta
//     and milestone, so "1a1" == "1-alpha-1".
//   - Trailing null items (0, release qualifiers, empty lists) are trimmed
//     from every list, so 1 == 1.0 == 1.0.0 == 1.0.0.final and
//     1.0-alpha == 1-alpha.
//   - Item kinds compare as number > list > qualifier, so
//     1.1 > 1-1 > 1 > 1-rc and 1-sp > 1.
//   - A missing item compares like a null one: 1-1 > 1, 1-rc < 1.
func CompareMaven(a, b string) int {
	return sign(compareItems(parseMaven(a), parseMaven(b)))
}

type item interface{ isNull() bool }

// intItem holds the digits without leading zeros ("" is 0).
type intItem string

// strItem holds a qualifier after alias resolution.
type strItem string

type listItem struct{ items []item }

func (i intItem) isNull() bool   { return i == "" }
func (s strItem) isNull() bool   { return s == "" }
func (l *listItem) isNull() bool { return len(l.items) == 0 }

func (l *listItem) add(it item) { l.items = append(l.items, it) }

// normalize trims trailing null items, walking past non-null lists.
func (l *listItem) normalize() {
	for i := len(l.items) - 1; i >= 0; i-- {
		it := l.items[i]
		if it.isNull() {
			l.items = append(l.items[:i], l.items[i+1:]...)
		} else if _, ok := it.(*listItem); !ok {
			break
		}
	}
}

func parseMaven(v string) *listItem {
	v = strings.ToLower(v)
	root := &listItem{}
	list := root
	stack := []*listItem{root}
	push := func() {
		l := &listItem{}
		list.add(l)
		list = l
		stack = append(stack, l)
	}
	isDigit, start := false, 0
	for i := 0; i < len(v); i++ {
		c := v[i]
		switch {
		case c == '.' || c == '-':
			if i == start {
				list.add(intItem(""))
			} else {
				list.add(parseItem(isDigit, v[start:i], false))
			}
			start = i + 1
			if c == '-' {
				push()
			}
		case c >= '0' && c <= '9':
			if !isDigit && i > start {
				list.add(parseItem(false, v[start:i], true))
				start = i
				push()
			}
			isDigit = true
		default:
			if isDigit && i > start {
				list.add(parseItem(true, v[start:i], false))
				start = i
				push()
			}
			isDigit = false
		}
	}
	if len(v) > start {
		list.add(parseItem(isDigit, v[start:], false))
	}
	for i := len(stack) - 1; i >= 0; i-- {
		stack[i].normalize()
	}
	return root
}

func parseItem(isDigit bool, s string, followedByDigit bool) item {
	if isDigit {
		return intItem(strings.TrimLeft(s, "0"))
	}
	if followedByDigit && len(s) == 1 {
		switch s {
		case "a":
			s = "alpha"
		case "b":
			s = "beta"
		case "m":
			s = "milestone"
		}
	}
	switch s {
	case "ga", "final", "release":
		s = ""
	case "cr":
		s = "rc"
	}
	return strItem(s)
}

var qualifiers = []string{"alpha", "beta", "milestone", "rc", "snapshot", "", "sp"}

// releaseRank is the rank of the release qualifier "".
var releaseRank = rank("")

// rank maps a qualifier to a string that sorts in qualifier order; unknown
// qualifiers sort after all known ones, then lexically.
func rank(q string) string {
	for i, k := range qualifiers {
		if q == k {
			return strconv.Itoa(i)
		}
	}
	return strconv.Itoa(len(qualifiers)) + "-" + q
}

// compareItems compares a with b; b may be nil (a missing item).
func compareItems(a, b item) int {
	switch a := a.(type) {
	case intItem:
		switch b := b.(type) {
		case nil:
			if a.isNull() {
				return 0
			}
			return 1
		case intItem:
			if len(a) != len(b) {
				return len(a) - len(b)
			}
			return strings.Compare(string(a), string(b))
		default:
			return 1
		}
	case strItem:
		switch b := b.(type) {
		case nil:
			return strings.Compare(rank(string(a)), releaseRank)
		case strItem:
			return strings.Compare(rank(string(a)), rank(string(b)))
		default:
			return -1
		}
	case *listItem:
		switch b := b.(type) {
		case nil:
			if len(a.items) == 0 {
				return 0
			}
			return compareItems(a.items[0], nil)
		case intItem:
			return -1
		case strItem:
			return 1
		case *listItem:
			for i := 0; i < len(a.items) || i < len(b.items); i++ {
				var c int
				switch {
				case i >= len(a.items):
					c = -compareItems(b.items[i], nil)
				case i >= len(b.items):
					c = compareItems(a.items[i], nil)
				default:
					c = compareItems(a.items[i], b.items[i])
				}
				if c != 0 {
					return c
				}
			}
			return 0
		}
	}
	return 0
}

func sign(c int) int {
	switch {
	case c < 0:
		return -1
	case c > 0:
		return 1
	}
	return 0
}
