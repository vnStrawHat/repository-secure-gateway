package maven_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"rsg/internal/repository/format"
	"rsg/internal/repository/format/maven"
)

// TestRebuild: versions removed from the stored maven-metadata.xml, or the
// whole document, come back from the stored artifacts; fields the client
// wrote stay; a version without an artifact is dropped; checksums follow; a
// second run changes nothing (spec 050).
func TestRebuild(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	rp, err := e.Svc.Repos.Get(ctx, "maven-hosted")
	if err != nil {
		t.Fatal(err)
	}
	const base = "/org/example/lib/"
	const meta = base + "maven-metadata.xml"
	for _, v := range []string{"1.0", "1.1", "1.2"} {
		e.Want("PUT", "/repo/maven-hosted"+base+v+"/lib-"+v+".jar", "jar "+v, 201)
	}
	// The client's metadata lacks 1.0; 1.2 loses its artifact.
	e.Want("PUT", "/repo/maven-hosted"+meta, `<metadata modelVersion="1.1.0"><groupId>org.example</groupId><artifactId>lib</artifactId>`+
		`<versioning><latest>1.2</latest><release>1.2</release><versions><version>1.1</version><version>1.2</version></versions>`+
		`<lastUpdated>20200101000000</lastUpdated></versioning></metadata>`, 201)
	e.Want("PUT", "/repo/maven-hosted"+meta+".sha1", "stale", 201)
	plugins := `<metadata><plugins><plugin><name>Demo</name><prefix>demo</prefix><artifactId>demo-plugin</artifactId></plugin></plugins></metadata>`
	e.Want("PUT", "/repo/maven-hosted/org/plugins/maven-metadata.xml", plugins, 201)
	if err := e.Svc.Assets.Delete(ctx, rp.ID, base+"1.2/lib-1.2.jar"); err != nil {
		t.Fatal(err)
	}

	rebuild := func() {
		t.Helper()
		if err := maven.Rebuild(ctx, e.Svc, rp, format.RebuildOptions{}, t.Logf); err != nil {
			t.Fatal(err)
		}
	}
	sha := func() string {
		t.Helper()
		a, err := e.Svc.Assets.Get(ctx, rp.ID, meta)
		if err != nil {
			t.Fatal(err)
		}
		return a.SHA256
	}
	// Served checksums are computed; the stored one the client wrote must follow.
	checkSum := func(got string) {
		t.Helper()
		a, err := e.Svc.Assets.Get(ctx, rp.ID, meta+".sha1")
		if err != nil {
			t.Fatal(err)
		}
		b, _ := e.Svc.ReadAll(ctx, a)
		if sum, _ := maven.Checksum("sha1", []byte(got)); string(b) != sum {
			t.Fatal("the stored .sha1 does not match the metadata")
		}
	}

	rebuild()
	got := e.Want("GET", "/repo/maven-hosted"+meta, "", 200)
	if !strings.Contains(got, `modelVersion="1.1.0"`) || !strings.Contains(got, "<version>1.0</version>\n      <version>1.1</version>\n    </versions>") ||
		!strings.Contains(got, "<latest>1.1</latest>") || !strings.Contains(got, "<release>1.1</release>") || strings.Contains(got, "20200101000000") {
		t.Fatalf("metadata after removing a version: %s", got)
	}
	checkSum(got)
	if e.Want("GET", "/repo/maven-hosted/org/plugins/maven-metadata.xml", "", 200) != plugins {
		t.Fatal("group-level plugin metadata was touched")
	}
	before := sha()
	rebuild()
	if sha() != before {
		t.Fatal("a second rebuild rewrote the metadata")
	}

	// The document is gone: created from the artifacts.
	if err := e.Svc.Assets.Delete(ctx, rp.ID, meta); err != nil {
		t.Fatal(err)
	}
	rebuild()
	got = e.Want("GET", "/repo/maven-hosted"+meta, "", 200)
	if !strings.Contains(got, "<groupId>org.example</groupId>") || !strings.Contains(got, "<artifactId>lib</artifactId>") ||
		!strings.Contains(got, "<version>1.0</version>\n      <version>1.1</version>\n    </versions>") || !strings.Contains(got, "<lastUpdated>") {
		t.Fatalf("recreated metadata: %s", got)
	}
	checkSum(got)
	before = sha()
	rebuild()
	if sha() != before {
		t.Fatal("a second rebuild rewrote the recreated metadata")
	}

	// A document with no version left is deleted, checksums included.
	for _, v := range []string{"1.0", "1.1"} {
		e.Svc.Assets.Delete(ctx, rp.ID, base+v+"/lib-"+v+".jar")
	}
	rebuild()
	e.Want("GET", "/repo/maven-hosted"+meta, "", 404)
	e.Want("GET", "/repo/maven-hosted"+meta+".sha1", "", 404)

	proxy, _ := e.Svc.Repos.Get(ctx, "maven-proxy")
	if err := maven.Rebuild(ctx, e.Svc, proxy, format.RebuildOptions{}, t.Logf); err != nil {
		t.Fatal(err)
	}
	g, _ := e.Svc.Repos.Get(ctx, "maven-public")
	if maven.Rebuild(ctx, e.Svc, g, format.RebuildOptions{}, t.Logf) == nil {
		t.Fatal("a group was rebuilt")
	}
}

// TestRebuildSnapshot: the version-level maven-metadata.xml of a unique
// SNAPSHOT follows its timestamped files (one entry per classifier and
// extension, at its newest build); a document as Maven writes it is left
// alone; a missing, blob-less or corrupt document is recreated; a
// non-unique SNAPSHOT is not touched (spec 051).
func TestRebuildSnapshot(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	rp, err := e.Svc.Repos.Get(ctx, "maven-hosted")
	if err != nil {
		t.Fatal(err)
	}
	const repoBase = "/repo/maven-hosted"
	const dir = "/org/example/lib/2.0-SNAPSHOT/"
	const meta = dir + "maven-metadata.xml"
	const artMeta = "/org/example/lib/maven-metadata.xml"
	b1, b2 := "lib-2.0-20261201.100000-1", "lib-2.0-20261202.110000-2"
	for _, f := range []string{b1 + ".jar", b1 + ".jar.sha1", b1 + ".pom", b2 + ".jar", b2 + ".pom", b2 + "-sources.jar", b2 + "-sources.jar.sha1", b2 + ".jar.asc"} {
		e.Want("PUT", repoBase+dir+f, "content of "+f, 201)
	}
	entry := func(classifier, ext, value, updated string) string {
		if classifier != "" {
			classifier = "<classifier>" + classifier + "</classifier>"
		}
		return "<snapshotVersion>" + classifier + "<extension>" + ext + "</extension><value>" + value + "</value><updated>" + updated + "</updated></snapshotVersion>"
	}
	sources := entry("sources", "jar", "2.0-20261202.110000-2", "20261202110000")
	// As Maven writes it after the second deploy.
	mavenDoc := func(entries string) string {
		return `<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<metadata modelVersion="1.1.0"><groupId>org.example</groupId><artifactId>lib</artifactId>` +
			`<version>2.0-SNAPSHOT</version><versioning><snapshot><timestamp>20261202.110000</timestamp><buildNumber>2</buildNumber></snapshot>` +
			`<lastUpdated>20261202110000</lastUpdated><snapshotVersions>` + entries + `</snapshotVersions></versioning></metadata>`
	}
	full := entry("", "jar", "2.0-20261202.110000-2", "20261202110000") + entry("", "pom", "2.0-20261202.110000-2", "20261202110000") +
		entry("", "jar.asc", "2.0-20261202.110000-2", "20261202110000")
	e.Want("PUT", repoBase+meta, mavenDoc(full+sources), 201)
	e.Want("PUT", repoBase+meta+".sha1", "stale", 201)
	e.Want("PUT", repoBase+artMeta, `<metadata><groupId>org.example</groupId><artifactId>lib</artifactId><versioning>`+
		`<versions><version>2.0-SNAPSHOT</version><version>3.0-SNAPSHOT</version></versions></versioning></metadata>`, 201)
	// A non-unique SNAPSHOT: its document stays as the client wrote it.
	plain := `<metadata><groupId>org.example</groupId><artifactId>lib</artifactId><version>3.0-SNAPSHOT</version></metadata>`
	e.Want("PUT", repoBase+"/org/example/lib/3.0-SNAPSHOT/lib-3.0-SNAPSHOT.jar", "plain", 201)
	e.Want("PUT", repoBase+"/org/example/lib/3.0-SNAPSHOT/maven-metadata.xml", plain, 201)

	rebuild := func() {
		t.Helper()
		if err := maven.Rebuild(ctx, e.Svc, rp, format.RebuildOptions{}, t.Logf); err != nil {
			t.Fatal(err)
		}
	}
	sha := func(p string) string {
		t.Helper()
		a, err := e.Svc.Assets.Get(ctx, rp.ID, p)
		if err != nil {
			t.Fatal(err)
		}
		return a.SHA256
	}
	// served is the document a client resolves, checked against what the
	// stored files say.
	served := func(wantSources bool) string {
		t.Helper()
		got := e.Want("GET", repoBase+meta, "", 200)
		md, err := maven.ParseMetadata([]byte(got))
		if err != nil || md.Version != "2.0-SNAPSHOT" || md.Versioning == nil || md.Versioning.Snapshot == nil {
			t.Fatalf("version-level metadata: %v\n%s", err, got)
		}
		v := md.Versioning
		if v.Snapshot.Timestamp != "20261202.110000" || v.Snapshot.BuildNumber != 2 || v.LastUpdated != "20261202110000" {
			t.Fatalf("snapshot: %s", got)
		}
		want := map[string]bool{"/jar": true, "/pom": true, "/jar.asc": true}
		if wantSources {
			want["sources/jar"] = true
		}
		if len(v.SnapshotVersions) != len(want) {
			t.Fatalf("snapshotVersions: %s", got)
		}
		for _, sv := range v.SnapshotVersions {
			if !want[sv.Classifier+"/"+sv.Extension] || sv.Value != "2.0-20261202.110000-2" || sv.Updated != "20261202110000" {
				t.Fatalf("snapshotVersions: %s", got)
			}
			f := "lib-" + sv.Value
			if sv.Classifier != "" {
				f += "-" + sv.Classifier
			}
			e.Want("GET", repoBase+dir+f+"."+sv.Extension, "content of "+f+"."+sv.Extension, 200)
		}
		return got
	}
	stable := func() {
		t.Helper()
		before := sha(meta)
		rebuild()
		if sha(meta) != before {
			t.Fatal("a second rebuild rewrote the version-level metadata")
		}
	}

	// As Maven wrote it: nothing to change.
	before := sha(meta)
	rebuild()
	if sha(meta) != before {
		t.Fatal("a document as Maven writes it was rewritten")
	}
	if e.Want("GET", repoBase+"/org/example/lib/3.0-SNAPSHOT/maven-metadata.xml", "", 200) != plain {
		t.Fatal("the non-unique SNAPSHOT's metadata was touched")
	}

	// An entry lost: re-added; the checksum the client wrote follows.
	e.Want("PUT", repoBase+meta, mavenDoc(full), 201)
	rebuild()
	got := served(true)
	if a, err := e.Svc.Assets.Get(ctx, rp.ID, meta+".sha1"); err != nil {
		t.Fatal(err)
	} else if b, _ := e.Svc.ReadAll(ctx, a); string(b) != func() string { s, _ := maven.Checksum("sha1", []byte(got)); return s }() {
		t.Fatal("the stored .sha1 does not match the metadata")
	}
	stable()

	// The document deleted: recreated.
	if err := e.Svc.Assets.Delete(ctx, rp.ID, meta); err != nil {
		t.Fatal(err)
	}
	rebuild()
	if got := served(true); !strings.Contains(got, `modelVersion="1.1.0"`) || !strings.Contains(got, "<groupId>org.example</groupId>") {
		t.Fatalf("recreated metadata: %s", got)
	}
	stable()

	// Its blob gone from the blob store: recreated.
	e.Want("PUT", repoBase+meta, mavenDoc(full+sources)+"\n<!-- blob to lose -->", 201)
	a, err := e.Svc.Assets.Get(ctx, rp.ID, meta)
	if err != nil {
		t.Fatal(err)
	}
	in, _ := e.Svc.Blobs.ByID(rp.BlobStoreID)
	if err := in.Store.Delete(ctx, a.SHA256); err != nil {
		t.Fatal(err)
	}
	rebuild()
	served(true)
	stable()

	// Corrupt XML at both levels: recreated.
	e.Want("PUT", repoBase+meta, "<metadata><versioning>", 201)
	e.Want("PUT", repoBase+artMeta, "not xml <", 201)
	rebuild()
	served(true)
	if got := e.Want("GET", repoBase+artMeta, "", 200); !strings.Contains(got, "<version>2.0-SNAPSHOT</version>") || !strings.Contains(got, "<version>3.0-SNAPSHOT</version>") {
		t.Fatalf("recreated artifact-level metadata: %s", got)
	}
	stable()

	// The artifact-level document's blob gone: the same bytes come back.
	want := e.Want("GET", repoBase+artMeta, "", 200)
	a, err = e.Svc.Assets.Get(ctx, rp.ID, artMeta)
	if err != nil {
		t.Fatal(err)
	}
	if err := in.Store.Delete(ctx, a.SHA256); err != nil {
		t.Fatal(err)
	}
	rebuild()
	if got := e.Want("GET", repoBase+artMeta, "", 200); got != want {
		t.Fatalf("artifact-level metadata after its blob went: %s", got)
	}

	// A later deploy restarted the build number (its client found no
	// metadata): the newest build is the latest timestamp.
	b3 := "lib-2.0-20261203.120000-1"
	for _, f := range []string{b3 + ".jar", b3 + ".pom"} {
		e.Want("PUT", repoBase+dir+f, "content of "+f, 201)
	}
	restarted := strings.NewReplacer("<timestamp>20261202.110000</timestamp><buildNumber>2</buildNumber>", "<timestamp>20261203.120000</timestamp><buildNumber>1</buildNumber>",
		"<lastUpdated>20261202110000</lastUpdated>", "<lastUpdated>20261203120000</lastUpdated>").Replace(mavenDoc(
		entry("", "jar", "2.0-20261203.120000-1", "20261203120000") + entry("", "pom", "2.0-20261203.120000-1", "20261203120000") +
			entry("", "jar.asc", "2.0-20261202.110000-2", "20261202110000") + sources))
	e.Want("PUT", repoBase+meta, restarted, 201)
	stable()

	// The newest builds gone: entries and snapshot step back to build 1.
	for _, f := range []string{b3 + ".jar", b3 + ".pom", b2 + ".jar", b2 + ".pom", b2 + "-sources.jar", b2 + ".jar.asc"} {
		if err := e.Svc.Assets.Delete(ctx, rp.ID, dir+f); err != nil {
			t.Fatal(err)
		}
	}
	rebuild()
	got = e.Want("GET", repoBase+meta, "", 200)
	if !strings.Contains(got, "<timestamp>20261201.100000</timestamp>") || !strings.Contains(got, "<buildNumber>1</buildNumber>") ||
		!strings.Contains(got, "<lastUpdated>20261201100000</lastUpdated>") || strings.Contains(got, "sources") ||
		strings.Count(got, "<value>2.0-20261201.100000-1</value>") != 2 || strings.Contains(got, "-2</value>") {
		t.Fatalf("metadata after the newest build went: %s", got)
	}
	stable()
}

// TestRebuildContentCheck: with a content check, a version none of whose
// files has content leaves the artifact-level metadata (a SNAPSHOT its
// version-level metadata too), and a SNAPSHOT file whose content is missing
// leaves the version-level metadata; each is logged. Without a check the
// entries stay (spec 052).
func TestRebuildContentCheck(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	rp, err := e.Svc.Repos.Get(ctx, "maven-hosted")
	if err != nil {
		t.Fatal(err)
	}
	const repoBase = "/repo/maven-hosted"
	const base = "/org/example/lib/"
	b1, b2 := "2.0-SNAPSHOT/lib-2.0-20261201.100000-1", "2.0-SNAPSHOT/lib-2.0-20261202.110000-2"
	gone := "3.0-SNAPSHOT/lib-3.0-20261201.100000-1.jar"
	for _, f := range []string{"1.0/lib-1.0.jar", "1.1/lib-1.1.jar", b1 + ".jar", b1 + ".pom", b2 + ".jar", b2 + ".pom", gone} {
		e.Want("PUT", repoBase+base+f, "content of "+f, 201)
	}
	missing := map[string]bool{}
	for _, f := range []string{"1.1/lib-1.1.jar", b2 + ".jar", b2 + ".pom", gone} {
		a, err := e.Svc.Assets.Get(ctx, rp.ID, base+f)
		if err != nil {
			t.Fatal(err)
		}
		in, _ := e.Svc.Blobs.ByID(a.StoreID)
		if err := in.Store.Delete(ctx, a.SHA256); err != nil {
			t.Fatal(err)
		}
		missing[base+f] = true
	}
	var log strings.Builder
	rebuild := func(opt format.RebuildOptions) {
		t.Helper()
		log.Reset()
		if err := maven.Rebuild(ctx, e.Svc, rp, opt, func(f string, a ...any) { fmt.Fprintf(&log, f+"\n", a...) }); err != nil {
			t.Fatal(err)
		}
	}
	versions := func() []string {
		t.Helper()
		md, err := maven.ParseMetadata([]byte(e.Want("GET", repoBase+base+"maven-metadata.xml", "", 200)))
		if err != nil {
			t.Fatal(err)
		}
		return md.Versions()
	}
	build := func() int {
		t.Helper()
		md, err := maven.ParseMetadata([]byte(e.Want("GET", repoBase+base+"2.0-SNAPSHOT/maven-metadata.xml", "", 200)))
		if err != nil || md.Versioning == nil || md.Versioning.Snapshot == nil {
			t.Fatalf("version-level metadata: %v", err)
		}
		return md.Versioning.Snapshot.BuildNumber
	}

	rebuild(format.RebuildOptions{})
	if v := versions(); !slices.Equal(v, []string{"1.0", "1.1", "2.0-SNAPSHOT", "3.0-SNAPSHOT"}) || build() != 2 || strings.Contains(log.String(), "content missing") {
		t.Fatalf("without a content check: %q, build %d\n%s", v, build(), log.String())
	}
	e.Want("GET", repoBase+base+"3.0-SNAPSHOT/maven-metadata.xml", "", 200)

	rebuild(format.RebuildOptions{Missing: func(_ context.Context, p string) bool { return missing[p] }})
	if v := versions(); !slices.Equal(v, []string{"1.0", "2.0-SNAPSHOT"}) || build() != 1 {
		t.Fatalf("with a content check: %q, build %d\n%s", v, build(), log.String())
	}
	e.Want("GET", repoBase+base+"3.0-SNAPSHOT/maven-metadata.xml", "", 404)
	for _, l := range []string{"org.example:lib:1.1: content missing", "org.example:lib:3.0-SNAPSHOT: content missing", base + b2 + ".jar: content missing"} {
		if !strings.Contains(log.String(), l) {
			t.Fatalf("no log line %q in\n%s", l, log.String())
		}
	}
}
