// Package goproxy implements the Go module proxy protocol (spec 015).
package goproxy

import (
	"errors"
	"strings"

	"rsg/internal/storage/asset"
)

// Path kinds.
const (
	KindList   = "list"   // /<module>/@v/list
	KindLatest = "latest" // /<module>/@latest
	KindInfo   = "info"   // /<module>/@v/<v>.info
	KindMod    = "mod"    // /<module>/@v/<v>.mod
	KindZip    = "zip"    // /<module>/@v/<v>.zip
	KindSumDB  = "sumdb"  // /sumdb/<name>/...
)

// Path is a parsed request path inside a Go repository.
type Path struct {
	Kind    string
	Module  string // decoded module path ("" for sumdb)
	Escaped string // module path as on the wire
	Version string
}

var errPath = errors.New("not a module proxy path")

// ParsePath parses p (starting with "/").
func ParsePath(p string) (Path, error) {
	if strings.Contains(p, "/../") || strings.HasSuffix(p, "/..") || strings.Contains(p, "//") {
		return Path{}, errPath
	}
	if rest, ok := strings.CutPrefix(p, "/sumdb/"); ok {
		if name, sub, _ := strings.Cut(rest, "/"); name == "" || sub == "" {
			return Path{}, errPath
		}
		return Path{Kind: KindSumDB}, nil
	}
	if esc, ok := strings.CutSuffix(p, "/@latest"); ok {
		return module(Path{Kind: KindLatest}, esc)
	}
	esc, file, ok := strings.Cut(p, "/@v/")
	if !ok || strings.Contains(file, "/") {
		return Path{}, errPath
	}
	if file == "list" {
		return module(Path{Kind: KindList}, esc)
	}
	for _, k := range []string{KindInfo, KindMod, KindZip} {
		if v, ok := strings.CutSuffix(file, "."+k); ok && v != "" {
			dv, err := unescape(v)
			if err != nil {
				return Path{}, err
			}
			out, err := module(Path{Kind: k}, esc)
			out.Version = dv
			return out, err
		}
	}
	return Path{}, errPath
}

func module(p Path, esc string) (Path, error) {
	esc = strings.TrimPrefix(esc, "/")
	if esc == "" || !strings.Contains(esc, "/") && !strings.Contains(esc, ".") {
		return Path{}, errPath
	}
	m, err := unescape(esc)
	if err != nil {
		return Path{}, err
	}
	p.Module, p.Escaped = m, esc
	return p, nil
}

// unescape reverses the proxy case encoding ("!x" → "X"); upper-case
// letters are not allowed in the escaped form.
func unescape(s string) (string, error) {
	var b strings.Builder
	bang := false
	for _, r := range s {
		switch {
		case bang:
			if r < 'a' || r > 'z' {
				return "", errPath
			}
			b.WriteRune(r - 'a' + 'A')
			bang = false
		case r == '!':
			bang = true
		case r >= 'A' && r <= 'Z':
			return "", errPath
		default:
			b.WriteRune(r)
		}
	}
	if bang {
		return "", errPath
	}
	return b.String(), nil
}

// StorageKind is the cache class of a path: metadata (short TTL) or artifact.
func (p Path) StorageKind(raw string) string {
	switch p.Kind {
	case KindList, KindLatest:
		return "metadata"
	case KindSumDB:
		if strings.HasSuffix(raw, "/supported") || strings.HasSuffix(raw, "/latest") || strings.Contains(raw, ".p/") {
			return "metadata"
		}
	}
	return "artifact"
}

// Coord is the component coordinate of a versioned path.
func (p Path) Coord() *asset.Coord {
	if p.Version == "" {
		return nil
	}
	return &asset.Coord{Name: p.Module, Version: p.Version}
}
