package asset_test

import (
	"context"
	"errors"
	"testing"

	"rsg/internal/storage/asset"
)

func TestListAndLink(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	for _, p := range []string{"/img/blobs/a", "/img/blobs/b", "/img/manifests/1", "/img_x/blobs/c", "/img2/blobs/d"} {
		e.mustPut(t, p, "artifact", "content "+p, nil)
	}
	got, err := e.s.List(ctx, e.repoID, "/img/blobs/", "", 10)
	if err != nil || len(got) != 2 || got[0].Path != "/img/blobs/a" {
		t.Fatalf("list: %v %v", got, err)
	}
	if got, _ := e.s.List(ctx, e.repoID, "/img/blobs/", "/img/blobs/a", 10); len(got) != 1 || got[0].Path != "/img/blobs/b" {
		t.Fatalf("list after: %v", got)
	}
	if got, _ := e.s.List(ctx, e.repoID, "/img_", "", 10); len(got) != 1 { // "_" is literal, not a wildcard
		t.Fatalf("list escape: %v", got)
	}

	src := e.mustPut(t, "/img/blobs/big", "artifact", "layer bytes", nil)
	a, err := e.s.Link(ctx, e.repoID, src.StoreID, "/other/blobs/big", "artifact", "application/octet-stream", src.SHA256, src.Size)
	if err != nil || e.read(t, a) != "layer bytes" {
		t.Fatalf("link: %v %v", a, err)
	}
	if e.count(t, `SELECT count(*) FROM blob WHERE sha256 = $1`, src.SHA256) != 1 {
		t.Fatal("link copied the blob")
	}
	if _, err := e.s.Link(ctx, e.repoID, src.StoreID, "/x", "artifact", "", "00", 1); !errors.Is(err, asset.ErrNoBlob) {
		t.Fatalf("missing blob: %v", err)
	}
}
