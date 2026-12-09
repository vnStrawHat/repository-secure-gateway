package intel

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"rsg/internal/platform/task"
	"rsg/internal/security/audit"
)

// Load replaces the data of one ecosystem of a source with the OSV records in
// the zip at path, in one transaction, and records the snapshot. A failed
// load is recorded too and keeps the old data. Loads of the same source and
// ecosystem are serialized across nodes by an advisory lock.
func (s *Service) Load(ctx context.Context, sourceID int64, ecosystem, path, sha string) (Snapshot, error) {
	snap, keys, err := s.load(ctx, sourceID, ecosystem, path, sha)
	if err != nil {
		snap = Snapshot{Error: err.Error()}
		if _, werr := s.pool.Exec(context.WithoutCancel(ctx), `INSERT INTO intel_snapshot (source_id, ecosystem, file_sha256, status, error)
			VALUES ($1, $2, $3, 'failed', $4)`, sourceID, ecosystem, sha, snap.Error); werr != nil {
			s.log.Error("intel: recording failed load", "err", werr)
		}
		return snap, err
	}
	if err := task.Enqueue(context.WithoutCancel(ctx), s.pool, "intel-reevaluate", struct{}{}); err != nil {
		s.log.Error("intel: queueing re-evaluation", "err", err)
	}
	s.mu.Lock()
	s.gen++
	s.cache = map[cacheKey][]entry{}
	s.keys[ecosystem] = keys // collected by the load: no query on the request path (spec 046)
	s.loaded[ecosystem] = true
	s.mu.Unlock()
	s.log.Info("intel loaded", "ecosystem", ecosystem, "records", snap.Records, "added", snap.Added, "updated", snap.Updated, "removed", snap.Removed)
	return snap, nil
}

func (s *Service) load(ctx context.Context, sourceID int64, ecosystem, path, sha string) (Snapshot, map[string]bool, error) {
	var snap Snapshot
	if !known(ecosystem) {
		return snap, nil, ErrNotEcosystem
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		return snap, nil, fmt.Errorf("open zip: %w", err)
	}
	recs := &osvRecords{sourceID: sourceID, ecosystem: ecosystem, files: zr.File, mods: map[string]time.Time{}, keys: map[string]bool{}}
	defer zr.Close()
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, fmt.Sprintf("intel:%d:%s", sourceID, ecosystem)); err != nil {
			return err
		}
		old := map[string]time.Time{}
		rows, _ := tx.Query(ctx, `SELECT id, coalesce(modified, 'epoch') FROM advisory WHERE source_id = $1 AND ecosystem = $2`, sourceID, ecosystem)
		var id string
		var mod time.Time
		if _, err := pgx.ForEachRow(rows, []any{&id, &mod}, func() error { old[id] = mod; return nil }); err != nil {
			return err
		}
		for _, q := range []string{`DELETE FROM advisory_affected WHERE source_id = $1 AND ecosystem = $2`,
			`DELETE FROM advisory WHERE source_id = $1 AND ecosystem = $2`} {
			if _, err := tx.Exec(ctx, q, sourceID, ecosystem); err != nil {
				return err
			}
		}
		// Affected entries stream into the COPY as records are parsed; only
		// advisories are held (Ubuntu unpacks to 9 GB, spec 046).
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"advisory_affected"}, []string{"source_id", "ecosystem", "advisory_id", "package", "versions", "ranges", "has_fix"},
			pgx.CopyFromFunc(recs.next)); err != nil {
			return fmt.Errorf("copy affected: %w", err)
		}
		if recs.skipped > 0 {
			s.log.Warn("intel: unparseable records skipped", "ecosystem", ecosystem, "count", recs.skipped)
		}
		if len(recs.advisories) == 0 {
			return errors.New("no records for this ecosystem in the file")
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"advisory"}, []string{"source_id", "ecosystem", "id", "kind", "aliases", "summary", "severity", "cvss_score", "published", "modified"},
			pgx.CopyFromRows(recs.advisories)); err != nil {
			return fmt.Errorf("copy advisories: %w", err)
		}
		snap.Records = len(recs.mods)
		for id, cur := range recs.mods {
			prev, ok := old[id]
			switch {
			case !ok:
				snap.Added++
			case !prev.Equal(cur):
				snap.Updated++
			}
			delete(old, id)
		}
		snap.Removed = len(old)
		_, err := tx.Exec(ctx, `INSERT INTO intel_snapshot (source_id, ecosystem, file_sha256, record_count, added_count, updated_count, removed_count, status)
			VALUES ($1, $2, $3, $4, $5, $6, $7, 'ok')`, sourceID, ecosystem, sha, snap.Records, snap.Added, snap.Updated, snap.Removed)
		return err
	})
	return snap, recs.keys, err
}

// osvRecords reads the records of a zip one file at a time and hands out
// their affected rows for COPY, keeping the advisory rows.
type osvRecords struct {
	sourceID   int64
	ecosystem  string
	files      []*zip.File
	mods       map[string]time.Time // id -> modified (epoch when absent)
	advisories [][]any
	keys       map[string]bool // package keys with advisories
	pending    [][]any
	skipped    int
}

// next returns the next affected row, or nil at the end.
func (o *osvRecords) next() ([]any, error) {
	for len(o.pending) == 0 {
		if len(o.files) == 0 {
			return nil, nil
		}
		f := o.files[0]
		o.files = o.files[1:]
		if !strings.HasSuffix(f.Name, ".json") {
			continue
		}
		b, err := readZipFile(f)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Name, err)
		}
		a, err := ParseOSV(o.ecosystem, b)
		if err != nil {
			o.skipped++
			continue
		}
		if a == nil || len(a.Affected) == 0 { // withdrawn, or not in this ecosystem
			continue
		}
		if _, dup := o.mods[a.ID]; dup {
			continue
		}
		var cvss any
		if a.CVSS != nil {
			cvss = *a.CVSS
		}
		aliases := a.Aliases
		if aliases == nil {
			aliases = []string{}
		}
		mod := a.Modified.Truncate(time.Microsecond) // the database keeps microseconds
		if mod.IsZero() {
			mod = time.Unix(0, 0)
		}
		o.mods[a.ID] = mod
		o.advisories = append(o.advisories, []any{o.sourceID, o.ecosystem, a.ID, a.Kind, aliases, a.Summary, a.Severity, cvss, timeOrNil(a.Published), timeOrNil(a.Modified)})
		for _, af := range a.Affected {
			ranges, _ := json.Marshal(af.Ranges)
			versions := af.Versions
			if versions == nil {
				versions = []string{}
			}
			o.pending = append(o.pending, []any{o.sourceID, o.ecosystem, a.ID, af.Package, versions, string(ranges), af.HasFix})
			o.keys[af.Package] = true
		}
	}
	row := o.pending[0]
	o.pending = o.pending[1:]
	return row, nil
}

func readZipFile(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, 16<<20))
}

func timeOrNil(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}

// maxImport bounds an uploaded zip.
const maxImport = 2 << 30

// Import loads an uploaded zip (air-gapped mode): it is streamed to a temp
// file, then loaded like a downloaded one. Audited.
func (s *Service) Import(ctx context.Context, name, ecosystem string, body io.Reader, ev audit.Entry) (Snapshot, error) {
	src, err := s.source(ctx, name)
	if err != nil {
		return Snapshot{}, err
	}
	if !known(ecosystem) {
		return Snapshot{}, ErrNotEcosystem
	}
	if !s.Enabled(ecosystem) {
		return Snapshot{}, ErrDisabled
	}
	path, sha, err := s.spool(body, ecosystem)
	if err != nil {
		return Snapshot{}, err
	}
	defer s.removeTemp(path)
	snap, err := s.Load(ctx, src.ID, ecosystem, path, sha)
	ev.Action, ev.TargetType, ev.TargetID = "intel.import", "intel_source", name
	ev.Details = map[string]any{"ecosystem": ecosystem, "sha256": sha, "snapshot": snap}
	if aerr := audit.Write(context.WithoutCancel(ctx), s.pool, ev); aerr != nil {
		s.log.Error("intel: audit", "err", aerr)
	}
	return snap, err
}

// removeTemp deletes a spooled file. On Windows a scanner can hold a
// freshly written zip open for a moment, so the delete is retried.
func (s *Service) removeTemp(path string) {
	var err error
	for i := 0; i < 10; i++ {
		if err = os.Remove(path); err == nil || errors.Is(err, os.ErrNotExist) {
			return
		}
		time.Sleep(time.Duration(i+1) * 50 * time.Millisecond)
	}
	s.log.Warn("intel: temp file left behind", "path", path, "err", err)
}

// ErrTooLarge is returned for uploads over maxImport.
var ErrTooLarge = errors.New("file too large")

// spool writes r to a temp file and returns its path and sha256.
func (s *Service) spool(r io.Reader, ecosystem string) (string, string, error) {
	f, err := os.CreateTemp(s.tmpDir, "intel-"+ecosystem+"-*.zip")
	if err != nil {
		return "", "", err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(r, maxImport+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > maxImport {
		err = ErrTooLarge
	}
	if err != nil {
		os.Remove(f.Name())
		return "", "", err
	}
	return f.Name(), hex.EncodeToString(h.Sum(nil)), nil
}
