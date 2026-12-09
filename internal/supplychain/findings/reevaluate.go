// Package findings re-evaluates stored components against intel data,
// raises alerts and serves the security dashboards (spec 019).
package findings

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/storage/asset"
	"rsg/internal/supplychain/intel"
	"rsg/internal/supplychain/policy"
)

type Service struct {
	pool   *pgxpool.Pool
	log    *slog.Logger
	intel  *intel.Service
	policy policy.Evaluator
	images func(ctx context.Context, repoID int64) ([]ImageFinding, error)
	// scannerDB reports whether the image scanner databases are present and
	// when they were last downloaded (spec 031); nil: no alert.
	scannerDB func() (bool, *time.Time)
}

// SetScannerDB sets how the overview learns the image scanner's database state.
func (s *Service) SetScannerDB(fn func() (bool, *time.Time)) { s.scannerDB = fn }

// ImageFinding is an advisory of an OS package in an image tag (spec 030).
type ImageFinding struct {
	ComponentID int64
	Coord       asset.Coord
	Package     string
	intel.Match
}

// SetImages sets how the findings of a Docker repository's tags are found
// (the registry reads manifests and image scans).
func (s *Service) SetImages(fn func(ctx context.Context, repoID int64) ([]ImageFinding, error)) {
	s.images = fn
}

func New(pool *pgxpool.Pool, log *slog.Logger, in *intel.Service, p policy.Evaluator) *Service {
	return &Service{pool: pool, log: log, intel: in, policy: p}
}

type component struct {
	id int64
	asset.Coord
}

type current struct {
	componentID int64
	coord       asset.Coord
	pkg         *string // image findings: the OS package
	intel.Match
}

// Reevaluate recomputes the findings of every stored component of hosted
// and proxy repositories, and raises an alert for each new malicious one.
func (s *Service) Reevaluate(ctx context.Context, logf func(string, ...any)) error {
	rows, _ := s.pool.Query(ctx, `SELECT id, name, format FROM repository
		WHERE type IN ('hosted', 'proxy') AND format IN ('maven', 'npm', 'pypi', 'go', 'docker', 'apk', 'apt', 'yum') ORDER BY id`)
	type repoRow struct {
		id           int64
		name, format string
	}
	repos, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (repoRow, error) {
		var x repoRow
		return x, r.Scan(&x.id, &x.name, &x.format)
	})
	if err != nil {
		return err
	}
	for _, r := range repos {
		n, alerts, err := s.repo(ctx, r.id, r.name, r.format)
		if err != nil {
			return fmt.Errorf("%s: %w", r.name, err)
		}
		logf("%s: %d findings, %d new malicious", r.name, n, alerts)
	}
	return nil
}

// Refresh recomputes the findings of one repository (after an image scan).
func (s *Service) Refresh(ctx context.Context, repoID int64) error {
	var name, format string
	if err := s.pool.QueryRow(ctx, `SELECT name, format FROM repository WHERE id = $1`, repoID).Scan(&name, &format); err != nil {
		return err
	}
	_, _, err := s.repo(ctx, repoID, name, format)
	return err
}

func (s *Service) repo(ctx context.Context, repoID int64, repoName, format string) (int, int, error) {
	var found []current
	if format == "docker" {
		if s.images == nil {
			return 0, 0, nil
		}
		fs, err := s.images(ctx, repoID)
		if err != nil {
			return 0, 0, err
		}
		for _, f := range fs {
			found = append(found, current{f.ComponentID, f.Coord, &f.Package, f.Match})
		}
		return s.save(ctx, repoID, repoName, format, found)
	}
	rows, _ := s.pool.Query(ctx, `SELECT id, namespace, name, version FROM component WHERE repo_id = $1`, repoID)
	comps, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (component, error) {
		var c component
		return c, r.Scan(&c.id, &c.Namespace, &c.Name, &c.Version)
	})
	if err != nil {
		return 0, 0, err
	}
	var osEco, release string // OS package repositories name their distribution (spec 044)
	if err := s.pool.QueryRow(ctx, `SELECT COALESCE(config->'intel'->>'ecosystem', ''), COALESCE(config->'intel'->>'release', '')
		FROM repository WHERE id = $1`, repoID).Scan(&osEco, &release); err != nil {
		return 0, 0, err
	}
	if eco, _ := intel.Locate(format, osEco, release, asset.Coord{}); eco != "" && !s.intel.Enabled(eco) {
		return 0, 0, nil // switched off: not evaluated, its findings kept until deleted (spec 047)
	}
	for _, c := range comps {
		eco, key := intel.Locate(format, osEco, release, c.Coord)
		if eco == "" {
			continue
		}
		ms, err := s.intel.Lookup(ctx, eco, key, c.Version)
		if err != nil {
			return 0, 0, err
		}
		for _, m := range ms {
			found = append(found, current{c.id, c.Coord, nil, m})
		}
	}
	return s.save(ctx, repoID, repoName, format, found)
}

// save replaces the findings of a repository with found and raises an
// alert for each new malicious one.
func (s *Service) save(ctx context.Context, repoID int64, repoName, format string, found []current) (int, int, error) {
	alerts := 0
	// ponytail: one statement per finding; COPY into a temp table if
	// repositories grow to hundreds of thousands of findings.
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		cids, aids := make([]int64, len(found)), make([]string, len(found))
		for i, f := range found {
			cids[i], aids[i] = f.componentID, f.ID
		}
		if _, err := tx.Exec(ctx, `DELETE FROM finding f WHERE repo_id = $1 AND NOT EXISTS (
			SELECT 1 FROM unnest($2::bigint[], $3::text[]) AS c(cid, aid) WHERE c.cid = f.component_id AND c.aid = f.advisory_id)`,
			repoID, cids, aids); err != nil {
			return err
		}
		for _, f := range found {
			var inserted bool
			if err := tx.QueryRow(ctx, `INSERT INTO finding (repo_id, component_id, advisory_id, kind, severity, cvss, has_fix, package)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
				ON CONFLICT (repo_id, component_id, advisory_id) DO UPDATE SET kind = $4, severity = $5, cvss = $6, has_fix = $7, package = $8
				RETURNING xmax = 0`, repoID, f.componentID, f.ID, f.Kind, f.Severity, f.CVSS, f.HasFix, f.pkg).Scan(&inserted); err != nil {
				return err
			}
			if !inserted || f.Kind != "malicious" {
				continue
			}
			title := fmt.Sprintf("Malicious package %s %s@%s in %s (%s)", format, name(f.coord), f.coord.Version, repoName, f.ID)
			tag, err := tx.Exec(ctx, `INSERT INTO alert (kind, key, title, details) VALUES ('malicious', $1, $2, $3) ON CONFLICT (key) DO NOTHING`,
				fmt.Sprintf("%d:%d:%s", repoID, f.componentID, f.ID), title, map[string]any{
					"repository": repoName, "format": format, "namespace": f.coord.Namespace, "name": f.coord.Name,
					"version": f.coord.Version, "advisory_id": f.ID, "summary": f.Summary,
				})
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 1 {
				alerts++
				s.log.Warn("new malicious component", "repository", repoName, "component", name(f.coord)+"@"+f.coord.Version, "advisory", f.ID)
			}
		}
		return nil
	})
	return len(found), alerts, err
}

func name(c asset.Coord) string {
	if c.Namespace == "" {
		return c.Name
	}
	sep := "/"
	if c.Namespace[0] != '@' {
		sep = ":"
	}
	return c.Namespace + sep + c.Name
}

// Forget deletes the findings and alerts of the repositories an ecosystem
// covers (spec 047): what was evaluated before the ecosystem was switched
// off. It returns the number of findings deleted.
func (s *Service) Forget(ctx context.Context, ecosystem string) (int64, error) {
	var formats []string
	for _, f := range []string{"maven", "npm", "pypi", "go"} {
		if intel.Ecosystem(f) == ecosystem {
			formats = append(formats, f)
		}
	}
	var n int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, `SELECT id FROM repository WHERE format = ANY($1) OR config->'intel'->>'ecosystem' = $2`, formats, ecosystem)
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM finding WHERE repo_id = ANY($1)`, ids)
		if err != nil {
			return err
		}
		n = tag.RowsAffected()
		_, err = tx.Exec(ctx, `DELETE FROM alert WHERE split_part(key, ':', 1)::bigint = ANY($1)`, ids) // key: <repo id>:<component id>:<advisory>
		return err
	})
	return n, err
}
