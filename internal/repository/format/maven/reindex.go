package maven

import (
	"context"
	"errors"
	"strings"

	"rsg/internal/repository/cleanup"
	"rsg/internal/repository/format"
	"rsg/internal/repository/repo"
	"rsg/internal/storage/asset"
)

// Reindex rewrites a hosted repository's metadata after a cleanup run
// (spec 034): the artifact-level maven-metadata.xml keeps only versions that
// still have a component (deleted with none left), its existing checksums
// are rewritten, and SNAPSHOT versions with no component lose their
// version-level metadata.
func Reindex(ctx context.Context, svc *format.Services, repository string, removed cleanup.Removed) error {
	rp, err := svc.Repos.Get(ctx, repository)
	if err != nil || rp.Type != "hosted" { // proxies refetch
		return err
	}
	for _, n := range removed.Names {
		if err := reindexArtifact(ctx, svc, rp, n[0], n[1], nil); err != nil {
			return err
		}
	}
	return nil
}

// reindexArtifact does Reindex for one artifact; versions in gone count as
// not stored (their content is missing, spec 052).
func reindexArtifact(ctx context.Context, svc *format.Services, rp *repo.Repository, ns, name string, gone map[string]bool) error {
	base := "/" + strings.ReplaceAll(ns, ".", "/") + "/" + name + "/"
	stored, err := svc.StoredVersions(ctx, rp.ID, ns, name)
	if err != nil {
		return err
	}
	for v := range gone {
		delete(stored, v)
	}
	// Version-level metadata of SNAPSHOTs that are gone.
	for after := ""; ; {
		page, err := svc.Assets.List(ctx, rp.ID, base, after, 1000)
		if err != nil {
			return err
		}
		for _, a := range page {
			v, file, ok := strings.Cut(strings.TrimPrefix(a.Path, base), "/")
			if ok && strings.HasSuffix(v, "-SNAPSHOT") && !stored[v] && strings.HasPrefix(file, "maven-metadata.xml") {
				if err := svc.DeleteIfStored(ctx, rp.ID, a.Path); err != nil {
					return err
				}
			}
		}
		if len(page) < 1000 {
			break
		}
		after = page[len(page)-1].Path
	}
	path := base + "maven-metadata.xml"
	a, err := svc.Assets.Get(ctx, rp.ID, path)
	if errors.Is(err, asset.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(stored) == 0 {
		for _, ext := range []string{"", ".md5", ".sha1", ".sha256", ".sha512"} {
			if err := svc.DeleteIfStored(ctx, rp.ID, path+ext); err != nil {
				return err
			}
		}
		return nil
	}
	b, err := svc.ReadAll(ctx, a)
	if err != nil {
		return err
	}
	md, err := ParseMetadata(b)
	if err != nil || !md.Filter(func(v string) bool { return stored[v] }) {
		return nil // not ours to repair, or nothing to change
	}
	return storeMetadata(ctx, svc, rp, path, md.Bytes())
}
