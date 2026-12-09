package maven_test

import (
	"context"
	"rsg/internal/repository/cleanup"
	"strings"
	"testing"

	"rsg/internal/repository/format/maven"
)

// TestReindex: after cleanup removes versions, the hosted metadata keeps only
// what is stored (spec 034).
func TestReindex(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	base := "/repo/maven-hosted/org/example/lib/"
	for _, v := range []string{"1.0", "2.0"} {
		e.Want("PUT", base+v+"/lib-"+v+".jar", "jar "+v, 201)
	}
	e.Want("PUT", base+"3.0-SNAPSHOT/lib-3.0-20261203.101500-1.jar", "snap", 201)
	e.Want("PUT", base+"3.0-SNAPSHOT/maven-metadata.xml", `<metadata><groupId>org.example</groupId><artifactId>lib</artifactId><version>3.0-SNAPSHOT</version></metadata>`, 201)
	meta := `<metadata><groupId>org.example</groupId><artifactId>lib</artifactId><versioning><latest>3.0-SNAPSHOT</latest><release>2.0</release>` +
		`<versions><version>1.0</version><version>2.0</version><version>3.0-SNAPSHOT</version></versions></versioning></metadata>`
	e.Want("PUT", base+"maven-metadata.xml", meta, 201)
	e.Want("PUT", base+"maven-metadata.xml.sha1", "stale", 201)

	reindex := func() {
		t.Helper()
		if err := maven.Reindex(ctx, e.Svc, "maven-hosted", cleanup.Removed{Names: [][2]string{{"org.example", "lib"}}}); err != nil {
			t.Fatal(err)
		}
	}
	e.Pool.Exec(ctx, `DELETE FROM component WHERE version IN ('2.0', '3.0-SNAPSHOT')`) // as a cleanup run does
	reindex()
	got := e.Want("GET", base+"maven-metadata.xml", "", 200)
	if !strings.Contains(got, "<version>1.0</version>") || strings.Contains(got, "2.0") || strings.Contains(got, "SNAPSHOT") ||
		!strings.Contains(got, "<latest>1.0</latest>") || !strings.Contains(got, "<release>1.0</release>") {
		t.Fatalf("metadata: %s", got)
	}
	if sum, _ := maven.Checksum("sha1", []byte(got)); e.Want("GET", base+"maven-metadata.xml.sha1", "", 200) != sum {
		t.Fatal("the checksum was not rewritten")
	}
	e.Want("GET", base+"3.0-SNAPSHOT/maven-metadata.xml", "", 404)

	e.Pool.Exec(ctx, `DELETE FROM component`)
	reindex()
	e.Want("GET", base+"maven-metadata.xml", "", 404)
	e.Want("GET", base+"maven-metadata.xml.sha1", "", 404)
}
