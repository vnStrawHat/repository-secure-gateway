package maven

import (
	"reflect"
	"testing"

	"rsg/internal/storage/asset"
)

func TestParsePath(t *testing.T) {
	lib := &asset.Coord{Namespace: "org.example", Name: "lib", Version: "1.0"}
	snap := &asset.Coord{Namespace: "g", Name: "a", Version: "1.0-SNAPSHOT"}
	for _, tc := range []struct {
		path, storage string
		want          Path
	}{
		{"/org/example/lib/1.0/lib-1.0.jar", "artifact", Path{Kind: "artifact", Coord: lib, Payload: true}},
		{"/org/example/lib/1.0/lib-1.0.pom", "artifact", Path{Kind: "artifact", Coord: lib}},
		{"/org/example/lib/1.0/lib-1.0.module", "artifact", Path{Kind: "artifact", Coord: lib}},
		{"/org/example/lib/1.0/lib-1.0-sources.jar", "artifact", Path{Kind: "artifact", Coord: lib, Payload: true}},
		{"/org/example/lib/1.0/lib-1.0-javadoc.jar", "artifact", Path{Kind: "artifact", Coord: lib, Payload: true}},
		{"/org/example/lib/1.0/lib-1.0-dist.tar.gz", "artifact", Path{Kind: "artifact", Coord: lib, Payload: true}},
		{"/org/example/lib/1.0/lib-1.0.war", "artifact", Path{Kind: "artifact", Coord: lib, Payload: true}},
		{"/g/a/1.0-SNAPSHOT/a-1.0-SNAPSHOT.jar", "artifact", Path{Kind: "artifact", Coord: snap, Payload: true, Snapshot: true}},
		{"/g/a/1.0-SNAPSHOT/a-1.0-20261202.101500-3.jar", "artifact", Path{Kind: "artifact", Coord: snap, Payload: true, Snapshot: true}},
		{"/g/a/1.0-SNAPSHOT/a-1.0-20261202.101500-3.pom", "artifact", Path{Kind: "artifact", Coord: snap, Snapshot: true}},
		{"/org/example/lib/1.0/lib-1.0.jar.sha1", "artifact",
			Path{Kind: "checksum", Coord: lib, Target: "/org/example/lib/1.0/lib-1.0.jar", Algo: "sha1"}},
		{"/org/example/lib/1.0/lib-1.0.pom.md5", "artifact",
			Path{Kind: "checksum", Coord: lib, Target: "/org/example/lib/1.0/lib-1.0.pom", Algo: "md5"}},
		{"/org/example/lib/1.0/lib-1.0.jar.sha256", "artifact",
			Path{Kind: "checksum", Coord: lib, Target: "/org/example/lib/1.0/lib-1.0.jar", Algo: "sha256"}},
		{"/org/example/lib/1.0/lib-1.0.jar.asc", "artifact",
			Path{Kind: "signature", Coord: lib, Target: "/org/example/lib/1.0/lib-1.0.jar"}},
		{"/org/example/lib/1.0/lib-1.0.jar.asc.sha1", "artifact",
			Path{Kind: "checksum", Coord: lib, Target: "/org/example/lib/1.0/lib-1.0.jar.asc", Algo: "sha1"}},
		{"/org/example/lib/maven-metadata.xml", "metadata",
			Path{Kind: "metadata", Coord: &asset.Coord{Namespace: "org.example", Name: "lib"}}},
		{"/g/a/maven-metadata.xml", "metadata", Path{Kind: "metadata", Coord: &asset.Coord{Namespace: "g", Name: "a"}}},
		{"/g/a/1.0-SNAPSHOT/maven-metadata.xml", "metadata", Path{Kind: "metadata", Coord: snap, Snapshot: true}},
		{"/g/maven-metadata.xml", "metadata", Path{Kind: "metadata"}},
		{"/g/a/maven-metadata.xml.sha512", "metadata", Path{Kind: "checksum",
			Coord: &asset.Coord{Namespace: "g", Name: "a"}, Target: "/g/a/maven-metadata.xml", Algo: "sha512"}},
		{"/g/a/1.0-SNAPSHOT/maven-metadata.xml.sha1", "metadata", Path{Kind: "checksum",
			Coord: snap, Snapshot: true, Target: "/g/a/1.0-SNAPSHOT/maven-metadata.xml", Algo: "sha1"}},
		{"/g/maven-metadata.xml.asc", "metadata", Path{Kind: "signature", Target: "/g/maven-metadata.xml"}},
	} {
		got, err := ParsePath(tc.path)
		if err != nil {
			t.Errorf("ParsePath(%q): %v", tc.path, err)
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("ParsePath(%q) = %+v (coord %+v), want %+v (coord %+v)", tc.path, got, got.Coord, tc.want, tc.want.Coord)
		}
		if s := got.StorageKind(); s != tc.storage {
			t.Errorf("ParsePath(%q).StorageKind() = %q, want %q", tc.path, s, tc.storage)
		}
	}
}

func TestParsePathErrors(t *testing.T) {
	for _, p := range []string{
		"",
		"org/example/lib/1.0/lib-1.0.jar",
		"/org//lib/1.0/lib-1.0.jar",
		"/org/example/lib/1.0/",
		"/org/../lib/1.0/lib-1.0.jar",
		"/org/example/./1.0/lib-1.0.jar",
		"/lib/1.0/lib-1.0.jar",
		"/maven-metadata.xml",
		"/org/example/lib/1.0/other-1.0.jar",
		"/org/example/lib/1.0/lib-1.1.jar",
		"/org/example/lib/1.0/lib-1.0x.jar",
		"/org/example/lib/1.0/lib-1.0.jar.sha1/x",
		"/g/a/1.0/a-20261202.101500-3.jar",
		"/g/a/1.0-SNAPSHOT/a-2.0-20261202.101500-3.jar",
		"/org/example/lib/1.0/other-1.0.jar.sha1",
	} {
		if got, err := ParsePath(p); err == nil {
			t.Errorf("ParsePath(%q) = %+v, want error", p, got)
		}
	}
}
