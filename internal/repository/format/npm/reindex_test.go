package npm_test

import (
	"context"
	"encoding/json"
	"rsg/internal/repository/cleanup"
	"testing"

	"rsg/internal/repository/format/npm"
)

// TestReindex: after cleanup removes versions, the hosted packument keeps
// only what is stored, with dist-tags repaired (spec 034).
func TestReindex(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	for _, v := range []string{"1.0.0", "1.1.0"} {
		e.Want("PUT", "/repo/npm-hosted/is-thing", publishBody("is-thing", v, "tgz "+v), 201)
	}
	reindex := func() {
		t.Helper()
		if err := npm.Reindex(ctx, e.Svc, "npm-hosted", cleanup.Removed{Names: [][2]string{{"", "is-thing"}}}); err != nil {
			t.Fatal(err)
		}
	}
	e.Pool.Exec(ctx, `DELETE FROM component WHERE version = '1.1.0'`)
	reindex()
	var doc struct {
		Versions map[string]any
		DistTags map[string]string `json:"dist-tags"`
	}
	if err := json.Unmarshal([]byte(e.Want("GET", "/repo/npm-hosted/is-thing", "", 200)), &doc); err != nil {
		t.Fatal(err)
	}
	if _, ok := doc.Versions["1.1.0"]; ok || doc.Versions["1.0.0"] == nil || doc.DistTags["latest"] != "1.0.0" {
		t.Fatalf("packument: %+v", doc)
	}
	e.Pool.Exec(ctx, `DELETE FROM component WHERE name = 'is-thing'`)
	reindex()
	e.Want("GET", "/repo/npm-hosted/is-thing", "", 404)

	// A scoped package: its packument is stored as /@scope%2fname.
	for _, v := range []string{"1.0.0", "1.1.0"} {
		e.Want("PUT", "/repo/npm-hosted/@acme%2fui", publishBody("@acme/ui", v, "ui "+v), 201)
	}
	e.Pool.Exec(ctx, `DELETE FROM component WHERE namespace = '@acme' AND version = '1.1.0'`)
	if err := npm.Reindex(ctx, e.Svc, "npm-hosted", cleanup.Removed{Names: [][2]string{{"@acme", "ui"}}}); err != nil {
		t.Fatal(err)
	}
	doc.Versions = nil
	if err := json.Unmarshal([]byte(e.Want("GET", "/repo/npm-hosted/@acme%2fui", "", 200)), &doc); err != nil {
		t.Fatal(err)
	}
	if _, ok := doc.Versions["1.1.0"]; ok || doc.Versions["1.0.0"] == nil {
		t.Fatalf("scoped packument: %+v", doc)
	}
}
