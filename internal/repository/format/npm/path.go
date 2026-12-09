package npm

import (
	"fmt"
	"slices"
	"strings"

	"rsg/internal/storage/asset"
)

// Path kinds.
const (
	KindPackument = "packument"
	KindTarball   = "tarball"
	KindWhoami    = "whoami"
	KindPing      = "ping"
	KindSearch    = "search"
	KindAudit     = "audit"
	KindUser      = "user"      // /-/user/org.couchdb.user:<name> (login)
	KindToken     = "token"     // /-/user/token/<token> (logout)
	KindDistTags  = "dist-tags" // /-/package/<pkg>/dist-tags[/<tag>]
)

// registry endpoints under /-/ with a fixed path.
var fixed = map[string]string{"whoami": KindWhoami, "ping": KindPing, "v1/search": KindSearch,
	"npm/v1/security/advisories/bulk": KindAudit}

// Path is a parsed repository path.
type Path struct {
	Kind    string // one of the Kind constants
	Package string // "name" or "@scope/name", case kept as given
	Scope   string // "@scope" or ""
	Name    string // unscoped name
	File    string // tarball file name
	Version string // tarball version (from the file name)
	Rev     string // "/-rev/<rev>" suffix of write requests
	Tag     string // dist-tag (KindDistTags), user (KindUser) or token (KindToken)
}

var slashes = strings.NewReplacer("%2f", "/", "%2F", "/")

// ParsePath parses p, which starts with "/" and is already URL-decoded; a
// "%2f" still present (scoped names sent as "@scope%2fname") reads as "/".
//
// Accepted: /name, /@scope/name, /name/-/name-1.2.3.tgz,
// /@scope/name/-/name-1.2.3.tgz, each optionally followed by /-rev/<rev>,
// and the /-/ endpoints of spec 035. A tarball file must be
// "<unscoped name>-<version>.tgz". Uppercase names (old packages) are kept.
func ParsePath(p string) (Path, error) {
	if !strings.HasPrefix(p, "/") {
		return Path{}, fmt.Errorf("npm path %q: must start with /", p)
	}
	segs := strings.Split(slashes.Replace(p[1:]), "/")
	for _, s := range segs {
		if s == "" || s == "." || s == ".." {
			return Path{}, fmt.Errorf("npm path %q: empty, . or .. segment", p)
		}
	}
	if segs[0] == "-" {
		return parseEndpoint(p, segs[1:])
	}
	var r Path
	if n := len(segs); n >= 3 && segs[n-2] == "-rev" {
		r.Rev, segs = segs[n-1], segs[:n-2]
	}
	rest := segs[1:]
	if strings.HasPrefix(segs[0], "@") {
		if len(segs[0]) == 1 || len(segs) < 2 {
			return Path{}, fmt.Errorf("npm path %q: scope without name", p)
		}
		r.Scope, r.Name, rest = segs[0], segs[1], segs[2:]
		r.Package = r.Scope + "/" + r.Name
	} else {
		r.Name, r.Package = segs[0], segs[0]
	}
	if strings.HasPrefix(r.Name, "@") {
		return Path{}, fmt.Errorf("npm path %q: invalid package name", p)
	}
	switch {
	case len(rest) == 0:
		r.Kind = KindPackument
		return r, nil
	case len(rest) == 2 && rest[0] == "-":
		v, ok := strings.CutPrefix(rest[1], r.Name+"-")
		v, ok2 := strings.CutSuffix(v, ".tgz")
		if !ok || !ok2 || v == "" {
			return Path{}, fmt.Errorf("npm path %q: tarball must be named %s-<version>.tgz", p, r.Name)
		}
		r.Kind, r.File, r.Version = KindTarball, rest[1], v
		return r, nil
	}
	return Path{}, fmt.Errorf("npm path %q: not a packument or tarball path", p)
}

// StoragePath is the asset path: "/name" or "/@scope%2fname" for a
// packument (also its upstream path), "/<package>/-/<file>" for a tarball,
// "" for whoami.
func (p Path) StoragePath() string {
	switch p.Kind {
	case KindPackument:
		if p.Scope != "" {
			return "/" + p.Scope + "%2f" + p.Name
		}
		return "/" + p.Name
	case KindTarball:
		return "/" + p.Package + "/-/" + p.File
	}
	return ""
}

// Coord is the component coordinate: Namespace = scope, Name = unscoped
// name, Version (tarballs only).
func (p Path) Coord() asset.Coord {
	return asset.Coord{Namespace: p.Scope, Name: p.Name, Version: p.Version}
}

func parseEndpoint(p string, segs []string) (Path, error) {
	if k, ok := fixed[strings.Join(segs, "/")]; ok {
		return Path{Kind: k}, nil
	}
	switch {
	case len(segs) == 2 && segs[0] == "user" && strings.HasPrefix(segs[1], "org.couchdb.user:"):
		return Path{Kind: KindUser, Tag: strings.TrimPrefix(segs[1], "org.couchdb.user:")}, nil
	case len(segs) == 3 && segs[0] == "user" && segs[1] == "token":
		return Path{Kind: KindToken, Tag: segs[2]}, nil
	case len(segs) >= 3 && segs[0] == "package":
		i := slices.Index(segs, "dist-tags")
		if i < 2 || len(segs) > i+2 {
			break
		}
		pkg, err := ParsePath("/" + strings.Join(segs[1:i], "/"))
		if err != nil || pkg.Kind != KindPackument || pkg.Rev != "" {
			break
		}
		pkg.Kind = KindDistTags
		if len(segs) == i+2 {
			pkg.Tag = segs[i+1]
		}
		return pkg, nil
	}
	return Path{}, fmt.Errorf("npm path %q: unsupported endpoint", p)
}
