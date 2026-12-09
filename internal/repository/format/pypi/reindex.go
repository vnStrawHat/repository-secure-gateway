package pypi

import (
	"bytes"
	"context"
	"errors"
	"slices"

	"rsg/internal/repository/cleanup"
	"rsg/internal/repository/format"
	"rsg/internal/storage/asset"
)

// Reindex rewrites a hosted repository's project pages after a cleanup run
// (spec 034): each keeps only files still stored under /packages/, and is
// deleted with none left.
func Reindex(ctx context.Context, svc *format.Services, repository string, removed cleanup.Removed) error {
	rp, err := svc.Repos.Get(ctx, repository)
	if err != nil || rp.Type != "hosted" { // proxies refetch
		return err
	}
	for _, n := range removed.Names {
		project := n[1]
		path := "/simple/" + project + "/"
		a, err := svc.Assets.Get(ctx, rp.ID, path)
		if errors.Is(err, asset.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		b, err := svc.ReadAll(ctx, a)
		if err != nil {
			return err
		}
		pg, err := Parse(a.ContentType, b, project)
		if err != nil {
			continue
		}
		before := len(pg.Files)
		var lookupErr error
		pg.Files = slices.DeleteFunc(pg.Files, func(f File) bool {
			_, err := svc.Assets.Get(ctx, rp.ID, "/packages/"+project+"/"+f.Filename)
			if err != nil && !errors.Is(err, asset.ErrNotFound) {
				lookupErr = err
			}
			return err != nil
		})
		switch {
		case lookupErr != nil:
			return lookupErr
		case len(pg.Files) == before:
			continue
		case len(pg.Files) == 0:
			if err := svc.DeleteIfStored(ctx, rp.ID, path); err != nil {
				return err
			}
		default:
			doc := pg.JSON(func(f File) string { return f.Filename })
			if _, err := svc.Store(ctx, rp, path, "metadata", jsonType, nil, bytes.NewReader(doc)); err != nil {
				return err
			}
		}
	}
	return nil
}
