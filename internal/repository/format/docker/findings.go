package docker

import (
	"context"
	"errors"
	"io"
	"strings"

	"github.com/jackc/pgx/v5"

	"rsg/internal/repository/repo"
	"rsg/internal/storage/asset"
	"rsg/internal/supplychain/findings"
	"rsg/internal/supplychain/policy"
	"rsg/internal/supplychain/scanner"
)

// TagFindings returns the advisories of every tag of a repository: those of
// its image, or of the children of its index that the repository holds.
// Stored images without a scan get one queued (images stored before spec
// 030 or never pulled since).
func (m *Module) TagFindings(ctx context.Context, repoID int64) ([]findings.ImageFinding, error) {
	var name string
	if err := m.svc.Pool.QueryRow(ctx, `SELECT name FROM repository WHERE id = $1`, repoID).Scan(&name); err != nil {
		return nil, err
	}
	holder, err := m.svc.Repos.Get(ctx, name)
	if err != nil {
		return nil, err
	}
	rows, _ := m.svc.Pool.Query(ctx, `SELECT c.id, c.name, c.version, a.path FROM component c
		JOIN asset a ON a.component_id = c.id AND a.kind = 'metadata' AND a.path LIKE '/%/manifests/%'
		WHERE c.repo_id = $1 ORDER BY c.id`, repoID)
	type tag struct {
		id    int64
		coord asset.Coord
		path  string
	}
	tags, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (tag, error) {
		var t tag
		return t, r.Scan(&t.id, &t.coord.Name, &t.coord.Version, &t.path)
	})
	if err != nil {
		return nil, err
	}
	matches := map[string][]policy.ImageMatch{} // by manifest hex
	var out []findings.ImageFinding
	for _, t := range tags {
		hexes, err := m.tagImages(ctx, holder, t.coord.Name, t.path)
		if err != nil {
			return nil, err
		}
		seen := map[string]bool{}
		for _, hex := range hexes {
			ms, ok := matches[hex]
			if !ok {
				if ms, err = m.imageMatches(ctx, holder, hex); err != nil {
					return nil, err
				}
				matches[hex] = ms
			}
			for _, x := range ms {
				if !seen[x.ID] {
					seen[x.ID] = true
					out = append(out, findings.ImageFinding{ComponentID: t.id, Coord: t.coord, Package: x.Package, Match: x.Match})
				}
			}
		}
	}
	return out, nil
}

// tagImages returns the image manifests (sha256 hex) a tag stands for that
// holder stores: the tag's own, or the stored children of its index.
func (m *Module) tagImages(ctx context.Context, holder *repo.Repository, image, path string) ([]string, error) {
	a, err := m.svc.Assets.Get(ctx, holder.ID, path)
	if errors.Is(err, asset.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if isImage(a.ContentType) {
		return []string{a.SHA256}, nil
	}
	rc, err := m.svc.Assets.Open(ctx, a)
	if err != nil {
		return nil, err
	}
	body, err := io.ReadAll(io.LimitReader(rc, maxManifest+1))
	rc.Close()
	if err != nil {
		return nil, err
	}
	mf, err := ParseManifest(a.ContentType, body)
	if err != nil {
		return nil, nil // not a manifest the registry understands: no findings
	}
	if len(mf.Manifests) == 0 {
		return []string{a.SHA256}, nil
	}
	var out []string
	for _, d := range mf.Manifests {
		if _, err := m.svc.Assets.Get(ctx, holder.ID, "/"+image+"/manifests/"+d); err == nil {
			out = append(out, strings.TrimPrefix(d, "sha256:"))
		} else if !errors.Is(err, asset.ErrNotFound) {
			return nil, err
		}
	}
	return out, nil
}

// imageMatches returns the advisories of a scanned image, queueing a scan
// when there is none yet.
func (m *Module) imageMatches(ctx context.Context, holder *repo.Repository, hex string) ([]policy.ImageMatch, error) {
	scan, err := scanner.Get(ctx, m.svc.Pool, holder.ID, hex)
	if err != nil {
		return nil, err
	}
	if scan == nil {
		return nil, m.QueueScan(ctx, holder, hex)
	}
	if scan.Status != scanner.Scanned || scan.Result == nil {
		return nil, nil
	}
	return scanner.Matches(scan.Result), nil
}
