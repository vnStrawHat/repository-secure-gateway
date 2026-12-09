package maven

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"rsg/internal/repository/format"
	"rsg/internal/repository/repo"
	"rsg/internal/storage/asset"
	"rsg/internal/storage/blob"
	"rsg/internal/supplychain/version"
)

// Rebuild makes a hosted repository's artifact-level maven-metadata.xml
// match its stored versions (spec 050): stored versions missing from the
// list are added, versions without an artifact dropped, a missing document
// created. A changed list gets latest, release and
// lastUpdated (from the newest stored artifact time) recomputed; every
// other field the client wrote is kept, and the checksum files next to the
// document are rewritten. The version-level metadata of each stored SNAPSHOT
// is reconciled with its timestamped files the same way (spec 051). A
// document whose blob is missing or that does not parse is recreated; any
// other storage error fails the run. Then Reindex removes documents with no
// version left and the version-level metadata of SNAPSHOTs that are gone.
// With a content check (spec 052) an artifact file whose content is missing
// counts as not stored. Proxies derive nothing from their copies.
func Rebuild(ctx context.Context, svc *format.Services, rp *repo.Repository, opt format.RebuildOptions, logf func(string, ...any)) error {
	switch rp.Type {
	case "proxy":
		logf("nothing is derived from the stored copies")
		return nil
	case "hosted":
	default:
		return fmt.Errorf("maven: a %s repository has no index to rebuild", rp.Type)
	}
	// ponytail: the seen set holds every groupId:artifactId of the
	// repository; page over distinct components in SQL if repositories
	// outgrow memory.
	seen := map[[2]string]bool{}
	var added, dropped, created int
	for after := ""; ; {
		page, err := svc.Assets.List(ctx, rp.ID, "/", after, 1000)
		if err != nil {
			return err
		}
		for _, a := range page {
			p, err := ParsePath(a.Path)
			if err != nil || p.Coord == nil {
				continue
			}
			key := [2]string{p.Coord.Namespace, p.Coord.Name}
			if seen[key] {
				continue
			}
			seen[key] = true
			add, drop, made, err := rebuildArtifact(ctx, svc, rp, key[0], key[1], opt, logf)
			if err != nil {
				return fmt.Errorf("%s:%s: %w", key[0], key[1], err)
			}
			added, dropped = added+add, dropped+drop
			if made {
				created++
			}
		}
		if len(page) < 1000 {
			break
		}
		after = page[len(page)-1].Path
	}
	logf("%d artifacts checked, %d entries added, %d entries dropped, %d indexes created", len(seen), added, dropped, created)
	return nil
}

// rebuildArtifact reconciles one artifact's metadata under the deploy lock.
func rebuildArtifact(ctx context.Context, svc *format.Services, rp *repo.Repository, ns, name string, opt format.RebuildOptions, logf func(string, ...any)) (added, dropped int, created bool, err error) {
	defer locks.Lock(strconv.FormatInt(rp.ID, 10) + "/" + ns + ":" + name)()
	path := "/" + strings.ReplaceAll(ns, ".", "/") + "/" + name + "/" + metadataFile
	stored, gone, newest, err := storedVersions(ctx, svc, rp.ID, ns, name, opt)
	if err != nil {
		return 0, 0, false, err
	}
	for v := range gone {
		logf("%s:%s:%s: content missing for every file; not listed", ns, name, v)
	}
	for _, s := range stored {
		if strings.HasSuffix(s, "-SNAPSHOT") {
			if err := rebuildSnapshot(ctx, svc, rp, ns, name, s, opt, logf); err != nil {
				return 0, 0, false, err
			}
		}
	}
	md, bad, err := readMetadata(ctx, svc, rp.ID, path)
	switch {
	case err != nil:
		return 0, 0, false, err
	case bad != nil && len(stored) == 0:
		// Possibly group-level metadata at an artifact-like path.
		logf("%s: unreadable metadata left as is, no stored version to recreate it from: %v", path, bad)
		return 0, 0, false, nil
	case bad != nil:
		logf("%s: unreadable metadata recreated from the stored files: %v", path, bad)
	case md != nil && (len(md.Plugins) > 0 || md.ArtifactID != "" && md.ArtifactID != name):
		return 0, 0, false, nil // group-level metadata at an artifact-like path: not ours
	}
	reindex := func() error {
		return reindexArtifact(ctx, svc, rp, ns, name, gone)
	}
	if len(stored) == 0 {
		if md != nil {
			dropped = len(md.Versions())
		}
		return 0, dropped, false, reindex()
	}

	created = md == nil
	if created {
		md = &Metadata{GroupID: ns, ArtifactID: name}
	}
	if md.Versioning == nil {
		md.Versioning = &Versioning{}
	}
	v := md.Versioning
	versions := slices.DeleteFunc(slices.Clone(v.Versions), func(s string) bool { return !slices.Contains(stored, s) })
	dropped = len(v.Versions) - len(versions)
	for _, s := range stored {
		if !slices.Contains(versions, s) {
			versions = append(versions, s)
			added++
		}
	}
	if !created && added == 0 && dropped == 0 {
		return 0, 0, false, reindex()
	}
	if added > 0 {
		slices.SortFunc(versions, compareVersions)
	}
	v.Versions = versions
	v.Latest, v.Release = latestRelease(versions)
	v.LastUpdated = max(v.LastUpdated, newest.UTC().Format("20060102150405"))
	if err := storeMetadata(ctx, svc, rp, path, md.Bytes()); err != nil {
		return 0, 0, false, err
	}
	return added, dropped, created, reindex()
}

// build is the timestamp (yyyyMMdd.HHmmss) and build number of a unique
// SNAPSHOT file.
type build struct {
	ts string
	n  int
}

// newer orders by timestamp first: build numbers restart at 1 when a client
// deploys without finding version-level metadata.
func (b build) newer(o build) bool { return b.ts > o.ts || b.ts == o.ts && b.n > o.n }

// uniqueSnapshot matches the rest of a unique SNAPSHOT file name after
// "<artifactId>-<version without -SNAPSHOT>-": timestamp, build number,
// classifier, extension.
var uniqueSnapshot = regexp.MustCompile(`^(\d{8}\.\d{6})-(\d+)(?:-([^./]+))?\.([^/]+)$`)

// rebuildSnapshot makes the version-level maven-metadata.xml of a SNAPSHOT
// match its stored unique (timestamped) files, the way Maven writes it: one
// snapshotVersion per classifier and extension, naming its newest build. A
// missing or unreadable document is created; an entry whose file is gone is
// dropped, one for a stored file it lacks added; snapshot and lastUpdated
// follow the newest build. Everything else the client wrote is kept, and
// nothing is written when nothing changed. SNAPSHOTs deployed with
// non-unique file names are left as they are. A file whose content is
// missing counts as absent (spec 052). The caller holds the lock.
func rebuildSnapshot(ctx context.Context, svc *format.Services, rp *repo.Repository, ns, name, ver string, opt format.RebuildOptions, logf func(string, ...any)) error {
	dir := "/" + strings.ReplaceAll(ns, ".", "/") + "/" + name + "/" + ver + "/"
	path := dir + metadataFile
	md, bad, err := readMetadata(ctx, svc, rp.ID, path)
	if err != nil {
		return err
	}
	// A stored entry names its file: its classifier and extension win over
	// the split the file name suggests (a dotted classifier).
	// ponytail: an unnamed file with a dotted classifier (an older build, a
	// recreated document) splits at the first dot into a wrong key; match
	// against the classifiers of the newest build if that ever shows up.
	named := map[string][2]string{}
	if md != nil && md.Versioning != nil {
		for _, sv := range md.Versioning.SnapshotVersions {
			f := name + "-" + sv.Value
			if sv.Classifier != "" {
				f += "-" + sv.Classifier
			}
			named[f+"."+sv.Extension] = [2]string{sv.Classifier, sv.Extension}
		}
	}

	base := strings.TrimSuffix(ver, "-SNAPSHOT")
	newest := map[[2]string]SnapshotVersion{} // by classifier, extension
	builds := map[[2]string]build{}
	var keys [][2]string // in path order, for a stable output
	var top build
	for after := ""; ; {
		page, err := svc.Assets.List(ctx, rp.ID, dir, after, 1000)
		if err != nil {
			return err
		}
		for _, a := range page {
			file := strings.TrimPrefix(a.Path, dir)
			rest, ok := strings.CutPrefix(file, name+"-"+base+"-")
			m := uniqueSnapshot.FindStringSubmatch(rest)
			if !ok || m == nil {
				continue
			}
			if p, err := ParsePath(a.Path); err != nil || p.Kind == KindChecksum {
				continue // checksums; signatures (jar.asc) are entries too
			}
			if opt.IsMissing(ctx, a.Path) {
				logf("%s: content missing; not listed", a.Path)
				continue
			}
			k, ok := named[file]
			if !ok {
				k = [2]string{m[3], m[4]}
			}
			n, _ := strconv.Atoi(m[2])
			b := build{m[1], n}
			if old, seen := builds[k]; !seen || b.newer(old) {
				if !seen {
					keys = append(keys, k)
				}
				builds[k] = b
				newest[k] = SnapshotVersion{Classifier: k[0], Extension: k[1], Value: base + "-" + m[1] + "-" + m[2], Updated: compact(m[1])}
			}
			if b.newer(top) {
				top = b
			}
		}
		if len(page) < 1000 {
			break
		}
		after = page[len(page)-1].Path
	}
	if len(keys) == 0 { // non-unique SNAPSHOT: left as is
		if bad != nil {
			logf("%s: unreadable metadata left as is, no unique SNAPSHOT file to recreate it from: %v", path, bad)
		}
		return nil
	}

	changed := md == nil
	if bad != nil {
		logf("%s: unreadable metadata recreated from the stored files: %v", path, bad)
	}
	if md == nil {
		md = &Metadata{ModelVersion: "1.1.0", GroupID: ns, ArtifactID: name, Version: ver}
	}
	if md.Versioning == nil {
		md.Versioning = &Versioning{}
	}
	v := md.Versioning
	live := map[[2]string]bool{}
	svs := slices.DeleteFunc(slices.Clone(v.SnapshotVersions), func(sv SnapshotVersion) bool {
		k := [2]string{sv.Classifier, sv.Extension}
		if nv, ok := newest[k]; ok && nv.Value == sv.Value {
			live[k] = true
			return false
		}
		return true
	})
	changed = changed || len(svs) != len(v.SnapshotVersions)
	for _, k := range keys {
		if !live[k] {
			svs = append(svs, newest[k])
			changed = true
		}
	}
	v.SnapshotVersions = svs
	if s := v.Snapshot; s == nil || s.Timestamp != top.ts || s.BuildNumber != top.n {
		if s == nil {
			v.Snapshot = &Snapshot{}
		}
		v.Snapshot.Timestamp, v.Snapshot.BuildNumber = top.ts, top.n
		v.LastUpdated = compact(top.ts)
		changed = true
	}
	if !changed {
		return nil
	}
	if bad == nil {
		logf("%s: matched to the stored SNAPSHOT files", path)
	}
	return storeMetadata(ctx, svc, rp, path, md.Bytes())
}

// compact turns a SNAPSHOT timestamp (yyyyMMdd.HHmmss) into the
// yyyyMMddHHmmss of updated and lastUpdated.
func compact(ts string) string { return strings.Replace(ts, ".", "", 1) }

// readMetadata reads the document at path; nil when there is none. bad is
// set, with md nil, when its blob is missing or it does not parse: the
// caller recreates it. Any other storage error is returned, so that a
// transient one never leads to an overwrite.
func readMetadata(ctx context.Context, svc *format.Services, repoID int64, path string) (md *Metadata, bad, err error) {
	a, err := svc.Assets.Get(ctx, repoID, path)
	if errors.Is(err, asset.ErrNotFound) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	b, err := svc.ReadAll(ctx, a)
	if errors.Is(err, blob.ErrNotFound) {
		return nil, err, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if md, err = ParseMetadata(b); err != nil {
		return nil, err, nil
	}
	return md, nil, nil
}

// storeMetadata writes out at path and rewrites the checksum files the
// client wrote next to it.
func storeMetadata(ctx context.Context, svc *format.Services, rp *repo.Repository, path string, out []byte) error {
	if _, err := svc.Store(ctx, rp, path, "metadata", contentType(path), nil, bytes.NewReader(out)); err != nil {
		return err
	}
	for ext, algo := range checksumAlgos {
		p := path + ext
		if _, err := svc.Assets.Get(ctx, rp.ID, p); err != nil {
			continue // only the checksums the client wrote
		}
		sum, _ := Checksum(algo, out)
		if _, err := svc.Store(ctx, rp, p, "metadata", contentType(p), nil, strings.NewReader(sum)); err != nil {
			return err
		}
	}
	return nil
}

// storedVersions lists the versions of an artifact that still have a stored
// asset whose content is not missing, in Maven order, and the newest of
// those assets' creation times. gone holds the versions with assets whose
// content is all missing (spec 052).
func storedVersions(ctx context.Context, svc *format.Services, repoID int64, ns, name string, opt format.RebuildOptions) (vs []string, gone map[string]bool, newest time.Time, err error) {
	rows, _ := svc.Pool.Query(ctx, `SELECT c.version, a.path, a.created_at FROM component c JOIN asset a ON a.component_id = c.id
		WHERE c.repo_id = $1 AND c.namespace = $2 AND c.name = $3`, repoID, ns, name)
	type row struct {
		Version, Path string
		CreatedAt     time.Time
	}
	all, err := pgx.CollectRows(rows, pgx.RowToStructByPos[row])
	if err != nil {
		return nil, nil, time.Time{}, err
	}
	present := map[string]bool{} // version: an asset with content
	for _, r := range all {
		if opt.IsMissing(ctx, r.Path) {
			if _, ok := present[r.Version]; !ok {
				present[r.Version] = false // gone unless another asset has content
			}
			continue
		}
		present[r.Version] = true
		if r.CreatedAt.After(newest) {
			newest = r.CreatedAt
		}
	}
	gone = map[string]bool{}
	for v, ok := range present {
		if ok {
			vs = append(vs, v)
		} else {
			gone[v] = true
		}
	}
	slices.SortFunc(vs, compareVersions)
	return vs, gone, newest, nil
}

// compareVersions is the Maven ordering, ties ("1" and "1.0") broken
// lexically for a stable output.
func compareVersions(a, b string) int {
	if c := version.CompareMaven(a, b); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}
