package intel

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
)

// Match is an advisory that affects a looked-up version.
type Match struct {
	ID        string     `json:"id"`
	Kind      string     `json:"kind"`     // malicious | vulnerability
	Severity  string     `json:"severity"` // LOW | MEDIUM | HIGH | CRITICAL | UNKNOWN
	CVSS      *float64   `json:"cvss,omitempty"`
	HasFix    bool       `json:"has_fix"`
	Aliases   []string   `json:"aliases"`
	Summary   string     `json:"summary"`
	Published *time.Time `json:"published,omitempty"`
}

type cacheKey struct{ ecosystem, pkg string }

// entry is one affected entry of an advisory, kept for in-memory matching.
type entry struct {
	Match
	affected Affected
}

// maxCached bounds the lookup cache (packages).
const maxCached = 10_000

// Lookup returns the advisories affecting version of a package (key as
// PackageKey builds it). Advisories of a package are read once per intel
// generation; version matching runs in memory.
func (s *Service) Lookup(ctx context.Context, ecosystem, key, version string) ([]Match, error) {
	entries, err := s.entries(ctx, ecosystem, key)
	if err != nil {
		return nil, err
	}
	out := []Match{}
	seen := map[string]bool{}
	for _, e := range entries {
		if !seen[e.ID] && Affects(ecosystem, version, e.affected) {
			seen[e.ID] = true
			out = append(out, e.Match)
		}
	}
	return out, nil
}

func (s *Service) entries(ctx context.Context, ecosystem, key string) ([]entry, error) {
	k := cacheKey{ecosystem, key}
	s.mu.Lock()
	gen := s.gen
	got, ok := s.cache[k]
	s.mu.Unlock()
	if ok {
		return got, nil
	}
	s.mu.Lock()
	keys, ok := s.keys[ecosystem]
	warm := !ok && !s.warming[ecosystem]
	if warm {
		s.warming[ecosystem] = true
	}
	s.mu.Unlock()
	if warm { // the key set takes seconds on a large ecosystem: read it in the background
		go func() {
			if _, err := s.keysOf(context.WithoutCancel(ctx), ecosystem, gen); err != nil {
				s.log.Error("intel: reading package keys", "ecosystem", ecosystem, "err", err)
			}
			s.mu.Lock()
			delete(s.warming, ecosystem)
			s.mu.Unlock()
		}()
	}
	if ok && !keys[key] { // most packages have no advisory: no query for them
		return nil, nil
	}
	list, err := s.query(ctx, ecosystem, key)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	if s.gen == gen { // not replaced by a load in the meantime
		// ponytail: dropping the whole cache when full beats LRU bookkeeping
		// until hit rates say otherwise.
		if len(s.cache) >= maxCached {
			s.cache = map[cacheKey][]entry{}
		}
		s.cache[k] = list
	}
	s.mu.Unlock()
	return list, nil
}

// query reads the affected entries of one package with their advisories.
func (s *Service) query(ctx context.Context, ecosystem, key string) ([]entry, error) {
	rows, err := s.pool.Query(ctx, `SELECT a.id, a.kind, a.severity, a.cvss_score::float8, f.has_fix, a.aliases, a.summary, a.published,
			f.package, f.versions, f.ranges
		FROM advisory_affected f JOIN advisory a ON a.source_id = f.source_id AND a.ecosystem = f.ecosystem AND a.id = f.advisory_id
		WHERE f.ecosystem = $1 AND f.package = $2 ORDER BY a.id`, ecosystem, key)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (entry, error) {
		var e entry
		var ranges []byte
		err := r.Scan(&e.ID, &e.Kind, &e.Severity, &e.CVSS, &e.HasFix, &e.Aliases, &e.Summary, &e.Published,
			&e.affected.Package, &e.affected.Versions, &ranges)
		if err == nil {
			err = json.Unmarshal(ranges, &e.affected.Ranges)
		}
		e.affected.HasFix = e.HasFix
		return e, err
	})
}

// PackageAdvisory is an advisory with the affected entry of one package.
type PackageAdvisory struct {
	Match
	Affected Affected
}

// Advisories returns every advisory entry of a package (key as PackageKey
// builds it), for clients that match versions themselves (npm audit, spec 035).
func (s *Service) Advisories(ctx context.Context, ecosystem, key string) ([]PackageAdvisory, error) {
	entries, err := s.entries(ctx, ecosystem, key)
	out := make([]PackageAdvisory, len(entries))
	for i, e := range entries {
		out[i] = PackageAdvisory{e.Match, e.affected}
	}
	return out, err
}

// keysOf returns the package keys of an ecosystem that have advisories,
// read once per load.
func (s *Service) keysOf(ctx context.Context, ecosystem string, gen int64) (map[string]bool, error) {
	s.mu.Lock()
	keys, ok := s.keys[ecosystem]
	s.mu.Unlock()
	if ok {
		return keys, nil
	}
	rows, _ := s.pool.Query(ctx, `SELECT DISTINCT package FROM advisory_affected WHERE ecosystem = $1`, ecosystem)
	list, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	keys = make(map[string]bool, len(list))
	for _, k := range list {
		keys[k] = true
	}
	s.mu.Lock()
	if s.gen == gen { // not replaced by a load in the meantime
		s.keys[ecosystem] = keys
	}
	s.mu.Unlock()
	return keys, nil
}
