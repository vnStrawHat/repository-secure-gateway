package docker_test

import (
	"context"
	"testing"

	"rsg/internal/repository/cleanup"
	"rsg/internal/repository/format/docker"
	"rsg/internal/security/audit"
)

// TestCleanupRelease: a cleanup run that removes tags frees their images;
// what a kept tag reaches stays pullable (spec 036).
func TestCleanupRelease(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	tok := e.token("repository:docker-hosted/demo/app:pull,push")
	base := "/v2/docker-hosted/demo/app/"
	for _, b := range []string{"c1", "c2", "c4", "shared", "only1", "only4"} {
		e.want(tok, "POST", base+"blobs/uploads/?digest="+digest(b), b, 201)
	}
	m1, m2, m4 := manifest("c1", "only1"), manifest("c2", "shared"), manifest("c4", "only4")
	e.want(tok, "PUT", base+"manifests/1", m1, 201, "Content-Type", ociType)
	e.want(tok, "PUT", base+"manifests/2", m2, 201, "Content-Type", ociType)
	e.want(tok, "PUT", base+"manifests/"+digest(m4), m4, 201, "Content-Type", ociType)
	idx := index(m4)
	e.want(tok, "PUT", base+"manifests/multi", idx, 201, "Content-Type", indexType)
	e.want(tok, "PUT", base+"manifests/latest", m2, 201, "Content-Type", ociType)

	store := cleanup.New(e.Pool)
	store.Reindex = map[string]func(context.Context, string, cleanup.Removed) error{
		"docker": func(ctx context.Context, repo string, r cleanup.Removed) error {
			return docker.Release(ctx, e.Svc, repo, r)
		},
	}
	keep, retain := "/manifests/latest$", 1
	if err := store.Save(ctx, cleanup.Policy{Name: "old-tags", Format: "docker", Retain: &retain, KeepRegex: &keep,
		Repositories: []string{"docker-hosted"}}, true, audit.Entry{Actor: "test"}); err != nil {
		t.Fatal(err)
	}
	// Tags were stored in order 1, 2, multi, latest: retain 1 keeps "latest"
	// (also kept by keep_regex); "2" is not newest, but shares its image with
	// "latest".
	prev, err := store.Preview(ctx, "old-tags", "docker-hosted")
	if err != nil || prev.Components != 3 {
		t.Fatalf("preview: %+v %v", prev, err)
	}
	if err := store.Run(ctx, func(string, ...any) {}); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"1", "2", "multi", digest(m1), digest(idx), digest(m4)} {
		e.want(tok, "GET", base+"manifests/"+ref, "", 404)
	}
	e.want(tok, "GET", base+"manifests/latest", "", 200)
	e.want(tok, "GET", base+"manifests/"+digest(m2), "", 200) // reached by "latest"

	e.Pool.Exec(ctx, `UPDATE asset SET created_at = now() - interval '2 days'`)
	if _, removed, err := e.mod.GC(ctx); err != nil || removed != 4 { // c1, only1, c4, only4
		t.Fatalf("gc: %d %v", removed, err)
	}
	for _, b := range []string{"c2", "shared"} {
		e.want(tok, "HEAD", base+"blobs/"+digest(b), "", 200)
	}
	e.want(tok, "HEAD", base+"blobs/"+digest("only1"), "", 404)
}
