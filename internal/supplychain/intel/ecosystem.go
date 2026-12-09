// Package intel loads vulnerability and malware data in the OSV format and
// matches it against package versions (spec 017).
package intel

import (
	"regexp"
	"strings"

	"rsg/internal/storage/asset"
)

// OSV ecosystem names.
const (
	ecoMaven = "Maven"
	ecoNPM   = "npm"
	ecoPyPI  = "PyPI"
	ecoGo    = "Go"
)

// Ecosystem returns the OSV ecosystem of a repository format, or "" when the
// format has none.
func Ecosystem(format string) string {
	switch format {
	case "maven":
		return ecoMaven
	case "npm":
		return ecoNPM
	case "pypi":
		return ecoPyPI
	case "go":
		return ecoGo
	}
	return ""
}

// PackageKey returns the key under which advisories of the component c are
// stored: "group:artifact" for Maven, "@scope/name" or "name" for npm, the
// PEP 503 normalized name for PyPI and the module path for Go. It returns ""
// for formats without an ecosystem.
func PackageKey(format string, c asset.Coord) string {
	switch format {
	case "maven":
		return c.Namespace + ":" + c.Name
	case "npm":
		if c.Namespace != "" {
			return c.Namespace + "/" + c.Name
		}
		return c.Name
	case "pypi", "go":
		return NormalizeKey(Ecosystem(format), c.Name)
	}
	return ""
}

// Locate returns the ecosystem and package key under which advisories of
// the component c are stored, or "" when none apply. OS package formats
// (spec 044) use the distribution ecosystem and release their repository
// names, and the source package (apk, apt; namespace) or the binary
// package (yum) as OSV names them.
func Locate(format, ecosystem, release string, c asset.Coord) (string, string) {
	switch format {
	case "apk", "apt", "yum":
		if ecosystem == "" {
			return "", ""
		}
		name := c.Name
		if format != "yum" && c.Namespace != "" {
			name = c.Namespace
		}
		return ecosystem, release + "/" + name
	}
	return Ecosystem(format), PackageKey(format, c)
}

var pep503Separators = regexp.MustCompile(`[-_.]+`)

// NormalizeKey turns an OSV package name into the key PackageKey produces:
// PyPI names are PEP 503 normalized, other names are kept as is.
func NormalizeKey(ecosystem, name string) string {
	if ecosystem == ecoPyPI {
		return pep503Separators.ReplaceAllString(strings.ToLower(name), "-")
	}
	return name
}

// releases are the release shapes OSV uses per distribution ecosystem.
var releases = map[string]*regexp.Regexp{
	"Alpine":      regexp.MustCompile(`^(v[0-9]+\.[0-9]+|edge)$`),
	"Debian":      regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`),
	"AlmaLinux":   regexp.MustCompile(`^[0-9]+$`),
	"Rocky Linux": regexp.MustCompile(`^[0-9]+$`),
	"Ubuntu":      regexp.MustCompile(`^([A-Za-z][A-Za-z-]*:)*[0-9]{2}\.[0-9]{2}(:LTS)?$`), // 24.04:LTS, Pro:20.04:LTS, 25.10
	"Red Hat":     regexp.MustCompile(`^[a-z][a-z0-9_]*:[0-9]+(\.[0-9]+)*$`),               // enterprise_linux:9, rhel_eus:9.4
}

// ValidRelease reports whether release has the shape OSV uses for ecosystem.
func ValidRelease(ecosystem, release string) bool {
	re := releases[ecosystem]
	if ecosystem == "Ubuntu" && ubuntuLTS.MatchString(release) { // OSV keys LTS releases "24.04:LTS"; "24.04" would match nothing
		return false
	}
	return re != nil && re.MatchString(release)
}

// ubuntuLTS matches an LTS release (April of an even year) written without ":LTS".
var ubuntuLTS = regexp.MustCompile(`(^|:)[0-9][02468]\.04$`)
