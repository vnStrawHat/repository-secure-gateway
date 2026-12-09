package intel

import (
	"testing"

	"rsg/internal/storage/asset"
)

func TestPackageKey(t *testing.T) {
	for _, c := range []struct {
		format string
		coord  asset.Coord
		eco    string
		osv    string // OSV package name that must give the same key
		want   string
	}{
		{"maven", asset.Coord{Namespace: "org.example", Name: "core-lib"}, "Maven", "org.example:core-lib", "org.example:core-lib"},
		{"npm", asset.Coord{Namespace: "@acme", Name: "widget"}, "npm", "@acme/widget", "@acme/widget"},
		{"npm", asset.Coord{Name: "tiny-pad"}, "npm", "tiny-pad", "tiny-pad"},
		{"pypi", asset.Coord{Name: "Acme.Http_Utils"}, "PyPI", "acme_http-utils", "acme-http-utils"},
		{"pypi", asset.Coord{Name: "my__pkg"}, "PyPI", "My-.Pkg", "my-pkg"},
		{"go", asset.Coord{Name: "example.com/mod/v2"}, "Go", "example.com/mod/v2", "example.com/mod/v2"},
		{"docker", asset.Coord{Name: "library/app"}, "", "", ""},
	} {
		if got := Ecosystem(c.format); got != c.eco {
			t.Errorf("Ecosystem(%q) = %q, want %q", c.format, got, c.eco)
		}
		if got := PackageKey(c.format, c.coord); got != c.want {
			t.Errorf("PackageKey(%q, %+v) = %q, want %q", c.format, c.coord, got, c.want)
		}
		if c.eco != "" {
			if got := NormalizeKey(c.eco, c.osv); got != c.want {
				t.Errorf("NormalizeKey(%q, %q) = %q, want %q", c.eco, c.osv, got, c.want)
			}
		}
	}
}
