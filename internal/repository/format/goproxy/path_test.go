package goproxy

import "testing"

func TestParsePath(t *testing.T) {
	good := []struct {
		in         string
		kind, mod  string
		ver, store string
	}{
		{"/github.com/!burnt!sushi/toml/@v/list", KindList, "github.com/BurntSushi/toml", "", "metadata"},
		{"/golang.org/x/text/@latest", KindLatest, "golang.org/x/text", "", "metadata"},
		{"/golang.org/x/text/@v/v0.3.7.info", KindInfo, "golang.org/x/text", "v0.3.7", "artifact"},
		{"/golang.org/x/text/@v/v0.3.7.mod", KindMod, "golang.org/x/text", "v0.3.7", "artifact"},
		{"/golang.org/x/text/@v/v0.0.0-20170915032832-14c0d48ead0c.zip", KindZip, "golang.org/x/text", "v0.0.0-20170915032832-14c0d48ead0c", "artifact"},
		{"/example.com/m/@v/v1.0.0-!r!c1.zip", KindZip, "example.com/m", "v1.0.0-RC1", "artifact"},
		{"/sumdb/sum.golang.org/supported", KindSumDB, "", "", "metadata"},
		{"/sumdb/sum.golang.org/latest", KindSumDB, "", "", "metadata"},
		{"/sumdb/sum.golang.org/lookup/golang.org/x/text@v0.3.7", KindSumDB, "", "", "artifact"},
		{"/sumdb/sum.golang.org/tile/8/0/x001/234", KindSumDB, "", "", "artifact"},
		{"/sumdb/sum.golang.org/tile/8/0/x001/234.p/5", KindSumDB, "", "", "metadata"},
	}
	for _, c := range good {
		p, err := ParsePath(c.in)
		if err != nil || p.Kind != c.kind || p.Module != c.mod || p.Version != c.ver || p.StorageKind(c.in) != c.store {
			t.Errorf("%s: %+v %v (store %s)", c.in, p, err, p.StorageKind(c.in))
		}
	}
	for _, in := range []string{"/", "/x/@v/list", "/github.com/Upper/m/@v/list", "/example.com/m/@v/v1.zip/x",
		"/example.com/m/@v/.zip", "/example.com/m/@v/v1.tar", "/example.com/!/@v/list", "/sumdb/", "/sumdb/x",
		"/example.com/../m/@v/list", "/example.com//m/@v/list", "/example.com/m"} {
		if p, err := ParsePath(in); err == nil {
			t.Errorf("%s: want error, got %+v", in, p)
		}
	}
}
