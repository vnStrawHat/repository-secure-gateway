package pypi

import (
	"regexp"
	"strings"
)

var separators = regexp.MustCompile(`[-_.]+`)

// Normalize returns the PEP 503 normalized project name: lowercase, with
// every run of "-", "_" and "." replaced by a single "-".
func Normalize(name string) string {
	return separators.ReplaceAllString(strings.ToLower(name), "-")
}
