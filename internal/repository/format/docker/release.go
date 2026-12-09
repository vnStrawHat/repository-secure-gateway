package docker

import (
	"context"
	"strings"

	"rsg/internal/repository/cleanup"
	"rsg/internal/repository/format"
	"rsg/internal/storage/asset"
)

// Release deletes the images a cleanup run's removed tags pointed to
// (spec 036): per image, the digest manifests of the removed tags and, for
// an index, its children, unless a remaining tag still reaches them. Layers
// left unreferenced go with the next docker-gc. Hosted and proxy alike.
func Release(ctx context.Context, svc *format.Services, repository string, removed cleanup.Removed) error {
	rp, err := svc.Repos.Get(ctx, repository)
	if err != nil {
		return err
	}
	gone := map[string]bool{}
	for _, d := range removed.SHA256s {
		gone[d] = true
	}
	images := map[string]bool{}
	for _, n := range removed.Names {
		images[n[1]] = true
	}
	for image := range images {
		prefix := "/" + image + "/manifests/"
		var tags, digests []*asset.Asset
		for after := ""; ; {
			page, err := svc.Assets.List(ctx, rp.ID, prefix, after, 1000)
			if err != nil {
				return err
			}
			for _, a := range page {
				if ref := strings.TrimPrefix(a.Path, prefix); strings.Contains(ref, "/") {
					continue // a nested image's manifest
				} else if strings.HasPrefix(ref, "sha256:") {
					digests = append(digests, a)
				} else {
					tags = append(tags, a)
				}
			}
			if len(page) < 1000 {
				break
			}
			after = page[len(page)-1].Path
		}
		byDigest := map[string]*asset.Asset{}
		for _, a := range digests {
			byDigest[a.SHA256] = a
		}
		children := func(sha string) []string {
			a := byDigest[sha]
			if a == nil {
				return nil
			}
			b, err := svc.ReadAll(ctx, a)
			if err != nil {
				return nil
			}
			mf, err := ParseManifest(a.ContentType, b)
			if err != nil {
				return nil
			}
			var out []string
			for _, c := range mf.Manifests {
				out = append(out, strings.TrimPrefix(c, "sha256:"))
			}
			return out
		}
		kept := map[string]bool{}
		for _, t := range tags {
			kept[t.SHA256] = true
			for _, c := range children(t.SHA256) {
				kept[c] = true
			}
		}
		var doomed []string
		for sha := range gone {
			if byDigest[sha] == nil || kept[sha] {
				continue
			}
			doomed = append(doomed, sha)
			for _, c := range children(sha) {
				if !kept[c] {
					doomed = append(doomed, c)
				}
			}
		}
		for _, sha := range doomed {
			if err := svc.DeleteIfStored(ctx, rp.ID, prefix+"sha256:"+sha); err != nil {
				return err
			}
		}
	}
	return nil
}
