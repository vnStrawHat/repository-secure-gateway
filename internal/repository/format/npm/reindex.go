package npm

import (
	"bytes"
	"context"
	"errors"

	"rsg/internal/repository/cleanup"
	"rsg/internal/repository/format"
	"rsg/internal/storage/asset"
)

// Reindex rewrites a hosted repository's packuments after a cleanup run
// (spec 034): each keeps only versions that still have a component, with
// dist-tags repaired, and is deleted with none left.
func Reindex(ctx context.Context, svc *format.Services, repository string, removed cleanup.Removed) error {
	rp, err := svc.Repos.Get(ctx, repository)
	if err != nil || rp.Type != "hosted" { // proxies refetch
		return err
	}
	for _, n := range removed.Names {
		path := Path{Kind: KindPackument, Scope: n[0], Name: n[1]}.StoragePath()
		a, err := svc.Assets.Get(ctx, rp.ID, path)
		if errors.Is(err, asset.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		stored, err := svc.StoredVersions(ctx, rp.ID, n[0], n[1])
		if err != nil {
			return err
		}
		if len(stored) == 0 {
			if err := svc.DeleteIfStored(ctx, rp.ID, path); err != nil {
				return err
			}
			continue
		}
		b, err := svc.ReadAll(ctx, a)
		if err != nil {
			return err
		}
		doc, err := ParsePackument(b)
		if err != nil || !doc.Filter(func(v string) bool { return stored[v] }) {
			continue
		}
		if _, err := svc.Store(ctx, rp, path, "metadata", "application/json", nil, bytes.NewReader(doc.Bytes())); err != nil {
			return err
		}
	}
	return nil
}
