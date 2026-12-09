package maven

import (
	"reflect"
	"strings"
	"testing"
)

const artifactMeta = `<?xml version="1.0" encoding="UTF-8"?>
<metadata modelVersion="1.1.0">
  <groupId>org.example</groupId>
  <artifactId>lib</artifactId>
  <versioning>
    <latest>2.0-SNAPSHOT</latest>
    <release>1.10</release>
    <versions>
      <version>1.0</version>
      <version>1.9</version>
      <version>1.10</version>
      <version>2.0-SNAPSHOT</version>
    </versions>
    <lastUpdated>20261201093000</lastUpdated>
  </versioning>
</metadata>
`

const snapshotMeta = `<?xml version="1.0" encoding="UTF-8"?>
<metadata modelVersion="1.1.0">
  <groupId>g</groupId>
  <artifactId>a</artifactId>
  <version>1.0-SNAPSHOT</version>
  <versioning>
    <snapshot>
      <timestamp>20261202.101500</timestamp>
      <buildNumber>3</buildNumber>
    </snapshot>
    <lastUpdated>20261202101500</lastUpdated>
    <snapshotVersions>
      <snapshotVersion>
        <extension>jar</extension>
        <value>1.0-20261202.101500-3</value>
        <updated>20261202101500</updated>
      </snapshotVersion>
      <snapshotVersion>
        <classifier>sources</classifier>
        <extension>jar</extension>
        <value>1.0-20261202.101500-3</value>
        <updated>20261202101500</updated>
      </snapshotVersion>
      <snapshotVersion>
        <extension>pom</extension>
        <value>1.0-20261202.101500-3</value>
        <updated>20261202101500</updated>
      </snapshotVersion>
    </snapshotVersions>
  </versioning>
</metadata>
`

const groupMeta = `<?xml version="1.0" encoding="UTF-8"?>
<metadata>
  <plugins>
    <plugin>
      <name>Example Plugin</name>
      <prefix>example</prefix>
      <artifactId>example-maven-plugin</artifactId>
    </plugin>
  </plugins>
</metadata>
`

func mustParse(t *testing.T, s string) *Metadata {
	t.Helper()
	m, err := ParseMetadata([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestMetadataRoundTrip(t *testing.T) {
	for _, doc := range []string{artifactMeta, snapshotMeta, groupMeta} {
		m := mustParse(t, doc)
		b := m.Bytes()
		if string(b) != doc {
			t.Errorf("Bytes() =\n%s\nwant\n%s", b, doc)
		}
		if again := mustParse(t, string(b)); !reflect.DeepEqual(again, m) {
			t.Errorf("round trip: %+v, want %+v", again, m)
		}
	}
	snap := string(mustParse(t, snapshotMeta).Bytes())
	for _, absent := range []string{"<versions>", "<plugins>", "<latest>", "<localCopy>"} {
		if strings.Contains(snap, absent) {
			t.Errorf("snapshot metadata contains empty %s", absent)
		}
	}
	if got := string((&Metadata{}).Bytes()); strings.Contains(got, "versioning") {
		t.Errorf("empty metadata: %s", got)
	}
	if _, err := ParseMetadata([]byte("<metadata>")); err == nil {
		t.Error("ParseMetadata of broken XML: no error")
	}
}

func TestMetadataFilter(t *testing.T) {
	m := mustParse(t, artifactMeta)
	if m.Filter(func(string) bool { return true }) {
		t.Error("Filter keeping all reported a change")
	}
	if !m.Filter(func(v string) bool { return v != "1.10" && v != "2.0-SNAPSHOT" }) {
		t.Error("Filter removing versions reported no change")
	}
	v := m.Versioning
	if !reflect.DeepEqual(m.Versions(), []string{"1.0", "1.9"}) || v.Latest != "1.9" || v.Release != "1.9" {
		t.Errorf("after filter: versions %v latest %q release %q", m.Versions(), v.Latest, v.Release)
	}
	m.Filter(func(v string) bool { return v == "1.0-SNAPSHOT" })
	if len(m.Versions()) != 0 || v.Latest != "" || v.Release != "" {
		t.Errorf("after filtering all: %+v", v)
	}
	if strings.Contains(string(m.Bytes()), "<versions>") {
		t.Errorf("empty versions encoded: %s", m.Bytes())
	}
	if (&Metadata{}).Filter(func(string) bool { return false }) {
		t.Error("Filter of metadata without versioning reported a change")
	}
}

func TestMerge(t *testing.T) {
	a := mustParse(t, artifactMeta)
	a.Plugins = []Plugin{{Name: "First", Prefix: "x", ArtifactID: "x-plugin"}}
	b := &Metadata{GroupID: "org.example", ArtifactID: "lib", Versioning: &Versioning{
		Latest: "1.9", Release: "1.9", Versions: []string{"0.9", "1.9", "1.10.1", "1.0"}, LastUpdated: "20261202080000"},
		Plugins: []Plugin{{Name: "Second", Prefix: "x", ArtifactID: "other"}, {Name: "Y", Prefix: "y", ArtifactID: "y-plugin"}}}
	m := Merge([]*Metadata{nil, a, b})
	v := m.Versioning
	want := []string{"0.9", "1.0", "1.9", "1.10", "1.10.1", "2.0-SNAPSHOT"}
	if !reflect.DeepEqual(v.Versions, want) {
		t.Errorf("versions %v, want %v", v.Versions, want)
	}
	if v.Latest != "2.0-SNAPSHOT" || v.Release != "1.10.1" || v.LastUpdated != "20261202080000" {
		t.Errorf("latest %q release %q lastUpdated %q", v.Latest, v.Release, v.LastUpdated)
	}
	if m.GroupID != "org.example" || m.ArtifactID != "lib" || m.ModelVersion != "1.1.0" {
		t.Errorf("ids: %+v", m)
	}
	if len(m.Plugins) != 2 || m.Plugins[0].Name != "First" || m.Plugins[1].Prefix != "y" {
		t.Errorf("plugins: %+v", m.Plugins)
	}

	s := Merge([]*Metadata{{GroupID: "g"}, mustParse(t, snapshotMeta), mustParse(t, snapshotMeta)})
	if s.Version != "1.0-SNAPSHOT" || s.Versioning.Snapshot.BuildNumber != 3 || len(s.Versioning.SnapshotVersions) != 3 {
		t.Errorf("snapshot merge: %+v", s.Versioning)
	}
	for _, in := range [][]*Metadata{nil, {}, {nil}} {
		if got := Merge(in); !reflect.DeepEqual(got, &Metadata{}) {
			t.Errorf("Merge(%v) = %+v, want empty", in, got)
		}
	}
}

func TestChecksum(t *testing.T) {
	for algo, want := range map[string]string{
		"md5":    "900150983cd24fb0d6963f7d28e17f72",
		"sha1":   "a9993e364706816aba3e25717850c26c9cd0d89d",
		"sha256": "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
		"sha512": "ddaf35a193617abacc417349ae20413112e6fa4e89a97ea20a9eeee64b55d39a2192992a274fc1a836ba3c23a3feebbd454d4423643ce80e2a9ac94fa54ca49f",
	} {
		if got, err := Checksum(algo, []byte("abc")); err != nil || got != want {
			t.Errorf("Checksum(%s) = %q, %v; want %q", algo, got, err, want)
		}
	}
	if _, err := Checksum("crc32", nil); err == nil {
		t.Error("Checksum(crc32): no error")
	}
}
