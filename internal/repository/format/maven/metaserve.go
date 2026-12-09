package maven

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"rsg/internal/repository/format"
	"rsg/internal/supplychain/policy"
)

// served is a metadata document as the client receives it.
type served struct {
	body     []byte
	etag     string
	modified time.Time
}

// metadata builds the maven-metadata.xml at path for rc.Repo: each holding
// repository's copy is filtered by that repository's policy (a group has no
// policy of its own, 002 §3.1), then copies are merged. A single unfiltered
// copy is served byte for byte.
func (m *Module) metadata(reqCtx context.Context, rc *format.RequestContext, path string) (served, error) {
	svc := rc.Svc
	leaves, err := svc.Leaves(reqCtx, rc.Repo)
	if err != nil {
		return served{}, err
	}
	p, _ := ParsePath(path)
	var docs []*Metadata
	var raw []byte
	changed := false
	var newest time.Time
	var unavailable error
	for _, l := range leaves {
		a, _, err := svc.Locate(reqCtx, l, path, "metadata", nil)
		if errors.Is(err, format.ErrNotFound) {
			continue
		}
		if errors.Is(err, format.ErrUnavailable) {
			unavailable = errors.Join(unavailable, err)
			continue
		}
		if err != nil {
			return served{}, err
		}
		b, err := svc.ReadAll(reqCtx, a)
		if err != nil {
			return served{}, err
		}
		md, err := ParseMetadata(b)
		if err != nil {
			continue // a broken copy must not hide the others
		}
		if p.Coord != nil && len(md.Versions()) > 0 {
			ds, err := svc.Policy.Filter(reqCtx, format.Target(l), p.Coord.Namespace, p.Coord.Name, md.Versions())
			if err != nil {
				return served{}, err
			}
			if md.Filter(func(v string) bool { d, ok := ds[v]; return !ok || d.Action != policy.Block }) {
				changed = true
			}
		}
		docs, raw = append(docs, md), b
		if a.LastVerified.After(newest) {
			newest = a.LastVerified
		}
	}
	switch {
	case len(docs) == 0 && unavailable != nil:
		return served{}, unavailable
	case len(docs) == 0:
		return served{}, format.ErrNotFound
	case len(docs) == 1 && !changed:
		// raw is the only copy
	case len(docs) == 1:
		raw = docs[0].Bytes()
	default:
		raw = Merge(docs).Bytes()
	}
	sum := sha256.Sum256(raw)
	return served{body: raw, etag: hex.EncodeToString(sum[:]), modified: newest}, nil
}
