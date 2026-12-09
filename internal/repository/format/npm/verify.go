package npm

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"strings"

	"rsg/internal/repository/format"
	"rsg/internal/repository/repo"
	"rsg/internal/repository/upstream"
)

// distOf returns the check for a proxied tarball: it must match the dist
// (shasum, integrity) of its version in the same proxy repository's
// packument (spec 032 finding: a corrupted upstream tarball was cached).
func (m *Module) distOf(svc *format.Services, p Path) func(context.Context, *repo.Repository) upstream.Digests {
	return func(ctx context.Context, leaf *repo.Repository) upstream.Digests {
		doc := Path{Kind: KindPackument, Package: p.Package, Scope: p.Scope, Name: p.Name}
		a, _, err := svc.Locate(ctx, leaf, doc.StoragePath(), "metadata", nil)
		if err != nil {
			return upstream.Digests{}
		}
		b, err := svc.ReadAll(ctx, a)
		if err != nil {
			return upstream.Digests{}
		}
		pk, err := ParsePackument(b)
		if err != nil {
			return upstream.Digests{}
		}
		return digestsOf(pk.Versions[p.Version])
	}
}

// digestsOf reads a version manifest's dist.shasum and sha512 integrity.
func digestsOf(manifest map[string]any) upstream.Digests {
	dist, _ := manifest["dist"].(map[string]any)
	var d upstream.Digests
	if s, _ := dist["shasum"].(string); len(s) == 40 {
		d.SHA1 = strings.ToLower(s)
	}
	if s, _ := dist["integrity"].(string); s != "" {
		for _, part := range strings.Fields(s) { // several hashes may be listed
			if enc, ok := strings.CutPrefix(part, "sha512-"); ok {
				if raw, err := base64.StdEncoding.DecodeString(enc); err == nil {
					d.SHA512 = hex.EncodeToString(raw)
				}
			}
		}
	}
	return d
}
