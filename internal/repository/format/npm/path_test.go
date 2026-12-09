package npm

import (
	"testing"

	"rsg/internal/storage/asset"
)

func TestParsePath(t *testing.T) {
	for _, tc := range []struct {
		path, storage string
		want          Path
	}{
		{"/lib-a", "/lib-a", Path{Kind: "packument", Package: "lib-a", Name: "lib-a"}},
		{"/@demo/lib-a", "/@demo%2flib-a", Path{Kind: "packument", Package: "@demo/lib-a", Scope: "@demo", Name: "lib-a"}},
		{"/@demo%2flib-a", "/@demo%2flib-a", Path{Kind: "packument", Package: "@demo/lib-a", Scope: "@demo", Name: "lib-a"}},
		{"/@demo%2Flib-a", "/@demo%2flib-a", Path{Kind: "packument", Package: "@demo/lib-a", Scope: "@demo", Name: "lib-a"}},
		{"/OldName", "/OldName", Path{Kind: "packument", Package: "OldName", Name: "OldName"}},
		{"/lib-a/-/lib-a-1.2.3.tgz", "/lib-a/-/lib-a-1.2.3.tgz",
			Path{Kind: "tarball", Package: "lib-a", Name: "lib-a", File: "lib-a-1.2.3.tgz", Version: "1.2.3"}},
		{"/@demo/lib-a/-/lib-a-1.0.0-beta.1.tgz", "/@demo/lib-a/-/lib-a-1.0.0-beta.1.tgz",
			Path{Kind: "tarball", Package: "@demo/lib-a", Scope: "@demo", Name: "lib-a", File: "lib-a-1.0.0-beta.1.tgz", Version: "1.0.0-beta.1"}},
		{"/@demo%2flib-a/-/lib-a-2.0.0.tgz", "/@demo/lib-a/-/lib-a-2.0.0.tgz",
			Path{Kind: "tarball", Package: "@demo/lib-a", Scope: "@demo", Name: "lib-a", File: "lib-a-2.0.0.tgz", Version: "2.0.0"}},
		{"/-/whoami", "", Path{Kind: "whoami"}},
	} {
		got, err := ParsePath(tc.path)
		if err != nil {
			t.Errorf("ParsePath(%q): %v", tc.path, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParsePath(%q) = %+v, want %+v", tc.path, got, tc.want)
		}
		if s := got.StoragePath(); s != tc.storage {
			t.Errorf("ParsePath(%q).StoragePath() = %q, want %q", tc.path, s, tc.storage)
		}
	}
}

func TestParsePathErrors(t *testing.T) {
	for _, p := range []string{
		"", "/", "lib-a", "/-/npm/v1/security/audits", "/-/whoami/x", "/-",
		"/lib-a/-/other-1.0.0.tgz", "/lib-a/-/lib-a-.tgz", "/lib-a/-/lib-a-1.0.0.tar",
		"/@demo/lib-a/-/@demo/lib-a-1.0.0.tgz", "/lib-a/1.0.0", "/lib-a/-",
		"/../lib-a", "/lib-a/-/..", "/@demo", "/@/lib-a", "/@demo/@lib-a", "/lib-a//x",
	} {
		if got, err := ParsePath(p); err == nil {
			t.Errorf("ParsePath(%q) = %+v, want error", p, got)
		}
	}
}

func TestCoord(t *testing.T) {
	p, _ := ParsePath("/@demo/lib-a/-/lib-a-1.2.3.tgz")
	if got, want := p.Coord(), (asset.Coord{Namespace: "@demo", Name: "lib-a", Version: "1.2.3"}); got != want {
		t.Errorf("Coord() = %+v, want %+v", got, want)
	}
}

func TestParseEndpoints(t *testing.T) {
	for in, want := range map[string]Path{
		"/-/ping":                               {Kind: KindPing},
		"/-/v1/search":                          {Kind: KindSearch},
		"/-/npm/v1/security/advisories/bulk":    {Kind: KindAudit},
		"/-/user/org.couchdb.user:alice":        {Kind: KindUser, Tag: "alice"},
		"/-/user/token/rsg_x":                   {Kind: KindToken, Tag: "rsg_x"},
		"/-/package/is-odd/dist-tags":           {Kind: KindDistTags, Package: "is-odd", Name: "is-odd"},
		"/-/package/@a/ui/dist-tags/beta":       {Kind: KindDistTags, Package: "@a/ui", Scope: "@a", Name: "ui", Tag: "beta"},
		"/-/package/@a%2fui/dist-tags/beta":     {Kind: KindDistTags, Package: "@a/ui", Scope: "@a", Name: "ui", Tag: "beta"},
		"/is-odd/-rev/3-abc":                    {Kind: KindPackument, Package: "is-odd", Name: "is-odd", Rev: "3-abc"},
		"/@a/ui/-/ui-1.0.0.tgz/-rev/1-x":        {Kind: KindTarball, Package: "@a/ui", Scope: "@a", Name: "ui", File: "ui-1.0.0.tgz", Version: "1.0.0", Rev: "1-x"},
	} {
		got, err := ParsePath(in)
		if err != nil || got != want {
			t.Errorf("%s: %+v %v, want %+v", in, got, err, want)
		}
	}
	for _, bad := range []string{"/-/package/dist-tags", "/-/package/x/dist-tags/a/b", "/-/user/bob", "/-/v1/other", "/x/-rev"} {
		if p, err := ParsePath(bad); err == nil {
			t.Errorf("%s: parsed as %+v", bad, p)
		}
	}
}
