package docker

import (
	"context"
	"strings"
	"time"
)

// GC is the docker-gc task (spec 016): it drops upload sessions idle for an
// hour and, in hosted and proxy repositories (spec 036), blob assets older
// than a day that no manifest of their image references. blob-gc reclaims
// the bytes later.
func (m *Module) GC(ctx context.Context) (removedUploads, removedBlobs int, err error) {
	removedUploads = m.uploads.expire(time.Hour)
	repos, err := m.svc.Repos.List(ctx)
	if err != nil {
		return removedUploads, 0, err
	}
	cutoff := m.now().Add(-24 * time.Hour)
	// Scans of manifests no longer stored (deleted tags, cleanup, proxy expiry).
	if _, err := m.svc.Pool.Exec(ctx, `DELETE FROM image_scan s WHERE NOT EXISTS (SELECT 1 FROM asset a
		WHERE a.repo_id = s.repo_id AND a.sha256 = s.digest AND a.path LIKE '/%/manifests/%')`); err != nil {
		return removedUploads, 0, err
	}
	for _, rp := range repos {
		if rp.Format != "docker" || rp.Type == "group" {
			continue
		}
		referenced := map[string]bool{}
		var blobs []string
		after := ""
		for {
			page, err := m.svc.Assets.List(ctx, rp.ID, "/", after, 1000)
			if err != nil {
				return removedUploads, removedBlobs, err
			}
			for _, a := range page {
				// Tags count too: a proxy may hold a manifest only under its tag.
				i := strings.LastIndex(a.Path, "/manifests/")
				switch {
				case i > 0:
					b, err := m.svc.ReadAll(ctx, a)
					if err != nil {
						return removedUploads, removedBlobs, err
					}
					mf, err := ParseManifest(a.ContentType, b)
					if err != nil {
						continue
					}
					for _, d := range mf.Blobs {
						referenced[a.Path[:i]+"/blobs/"+d] = true
					}
				case strings.Contains(a.Path, "/blobs/sha256:") && a.CreatedAt.Before(cutoff):
					blobs = append(blobs, a.Path)
				}
			}
			if len(page) < 1000 {
				break
			}
			after = page[len(page)-1].Path
		}
		for _, p := range blobs {
			if referenced[p] {
				continue
			}
			if err := m.svc.Assets.Delete(ctx, rp.ID, p); err != nil {
				return removedUploads, removedBlobs, err
			}
			removedBlobs++
		}
	}
	return removedUploads, removedBlobs, nil
}
