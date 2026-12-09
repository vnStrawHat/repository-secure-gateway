package maven_test

import (
	"strings"
	"testing"
	"time"
)

// Overwritten metadata is not confirmed to a client that only sends
// If-Modified-Since (spec 051: Last-Modified follows last_verified).
func TestLastModifiedAfterOverwrite(t *testing.T) {
	e := setup(t)
	meta := "/repo/maven-hosted/org/example/lm/maven-metadata.xml"
	doc := func(v string) string {
		return "<metadata><groupId>org.example</groupId><artifactId>lm</artifactId><versioning><latest>" + v + "</latest><versions><version>" + v + "</version></versions></versioning></metadata>"
	}
	for _, v := range []string{"1.0", "1.1"} {
		e.Want("PUT", "/repo/maven-hosted/org/example/lm/"+v+"/lm-"+v+".jar", "jar "+v, 201)
	}
	e.Want("PUT", meta, doc("1.0"), 201)
	_, _, h := e.Do("GET", meta, "")
	since := h.Get("Last-Modified")
	if since == "" {
		t.Fatal("no Last-Modified")
	}
	time.Sleep(1100 * time.Millisecond) // HTTP dates have one-second precision
	if c, _, _ := e.Do("PUT", meta, doc("1.1")); c >= 300 {
		t.Fatalf("overwrite: %d", c)
	}
	if c, body, _ := e.Do("GET", meta, "", "If-Modified-Since", since); c != 200 || !strings.Contains(body, "<version>1.1</version>") {
		t.Fatalf("after overwrite: %d %s", c, body)
	}
}
