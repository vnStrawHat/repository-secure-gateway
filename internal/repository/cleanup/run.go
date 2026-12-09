package cleanup

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"rsg/internal/security/audit"
)

// lastDownload is the newest download of component c's assets; for Docker
// also of any asset of its repository with the same content, an image pulled
// by digest (spec 036).
const lastDownload = `GREATEST((SELECT max(a.last_downloaded) FROM asset a WHERE a.component_id = c.id),
	CASE WHEN p.format = 'docker' THEN (SELECT max(a2.last_downloaded) FROM asset a
		JOIN asset a2 ON a2.sha256 = a.sha256 AND a2.repo_id = a.repo_id WHERE a.component_id = c.id) END)`

// prerelease tells a pre-release version of component c by format (spec 036).
const prerelease = `(CASE p.format
		WHEN 'maven' THEN c.version ~ '-SNAPSHOT$'
		WHEN 'pypi' THEN c.version ~* '[0-9][-_.]?(a|b|c|rc|alpha|beta|pre|preview|dev)[-_.]?[0-9]*$'
		ELSE c.version ~ '^v?[0-9]+\.[0-9]+\.[0-9]+-' END)`

// matches is the condition on component c for the policy row p.
const matches = `(p.last_downloaded_days IS NULL OR coalesce(` + lastDownload + `, c.created_at)
		< now() - make_interval(days => p.last_downloaded_days))
	AND (p.release_type IS NULL OR ` + prerelease + ` = (p.release_type = 'prerelease'))
	AND (p.retain IS NULL OR (SELECT count(*) FROM component c2 WHERE c2.repo_id = c.repo_id AND c2.namespace = c.namespace
		AND c2.name = c.name AND (c2.created_at, c2.id) > (c.created_at, c.id)) >= p.retain)
	AND (p.keep_regex IS NULL OR NOT EXISTS (SELECT 1 FROM asset a WHERE a.component_id = c.id AND a.path ~ p.keep_regex))
	AND (p.published_days IS NULL OR c.created_at < now() - make_interval(days => p.published_days))
	AND (p.path_regex IS NULL OR EXISTS (SELECT 1 FROM asset a WHERE a.component_id = c.id AND a.path ~ p.path_regex))
	AND NOT EXISTS (SELECT 1 FROM finding f WHERE f.component_id = c.id AND f.kind = 'malicious')`

type Sample struct {
	Namespace      string     `json:"namespace"`
	Name           string     `json:"name"`
	Version        string     `json:"version"`
	CreatedAt      time.Time  `json:"created_at"`
	LastDownloaded *time.Time `json:"last_downloaded"`
}

type Preview struct {
	Components int64    `json:"components"`
	Bytes      int64    `json:"bytes"`
	Sample     []Sample `json:"sample"`
}

// Preview counts what the named policy would remove from the repository now.
func (s *Store) Preview(ctx context.Context, policy, repository string) (*Preview, error) {
	var pid, rid int64
	err := s.pool.QueryRow(ctx, `SELECT p.id, r.id FROM cleanup_policy p, repository r
		WHERE p.name = $1 AND r.name = $2 AND r.format = p.format AND r.type IN ('hosted', 'proxy')`, policy, repository).Scan(&pid, &rid)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	from := ` FROM component c, cleanup_policy p WHERE p.id = $1 AND c.repo_id = $2 AND ` + matches
	out := &Preview{}
	if err := s.pool.QueryRow(ctx, `SELECT count(*), coalesce(sum((SELECT coalesce(sum(size), 0) FROM asset a WHERE a.component_id = c.id)), 0)`+from,
		pid, rid).Scan(&out.Components, &out.Bytes); err != nil {
		return nil, err
	}
	rows, _ := s.pool.Query(ctx, `SELECT c.namespace, c.name, c.version, c.created_at, `+lastDownload+from+` ORDER BY c.name, c.version LIMIT 20`, pid, rid)
	out.Sample, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Sample, error) {
		var x Sample
		return x, row.Scan(&x.Namespace, &x.Name, &x.Version, &x.CreatedAt, &x.LastDownloaded)
	})
	return out, err
}

// Run removes, per repository with attached policies, the components matched
// by any of them, in batches, then has indexes rewritten (specs 034, 036).
// Blobs are left to blob-gc.
func (s *Store) Run(ctx context.Context, logf func(string, ...any)) error {
	rows, _ := s.pool.Query(ctx, `SELECT r.id, r.name, r.format, r.type, array_agg(p.name ORDER BY p.name) FROM cleanup_policy_repo pr
		JOIN repository r ON r.id = pr.repo_id JOIN cleanup_policy p ON p.id = pr.policy_id
		WHERE r.format = p.format GROUP BY r.id, r.name ORDER BY r.name`)
	type target struct {
		id                 int64
		name, format, kind string
		policies           []string
	}
	targets, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (target, error) {
		var t target
		return t, row.Scan(&t.id, &t.name, &t.format, &t.kind, &t.policies)
	})
	if err != nil {
		return err
	}
	for _, t := range targets {
		var comps, bytes int64
		touched, digests := map[[2]string]bool{}, map[string]bool{}
		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			var n, b int64
			var names [][2]string
			var sums []string
			err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
				return tx.QueryRow(ctx, `WITH doomed AS (
					SELECT c.id FROM component c WHERE c.repo_id = $1 AND EXISTS (
						SELECT 1 FROM cleanup_policy_repo pr JOIN cleanup_policy p ON p.id = pr.policy_id
						WHERE pr.repo_id = c.repo_id AND `+matches+`) LIMIT 500),
					sizes AS (SELECT coalesce(sum(a.size), 0) AS b, coalesce(array_agg(DISTINCT a.sha256), '{}') AS sums
						FROM asset a WHERE a.component_id IN (SELECT id FROM doomed)),
					gone AS (DELETE FROM component WHERE id IN (SELECT id FROM doomed) RETURNING namespace, name)
					SELECT (SELECT count(*) FROM gone), (SELECT b FROM sizes), (SELECT sums FROM sizes),
						(SELECT coalesce(jsonb_agg(DISTINCT jsonb_build_array(namespace, name)), '[]') FROM gone)`, t.id).Scan(&n, &b, &sums, &names)
			})
			if err != nil {
				return err
			}
			comps, bytes = comps+n, bytes+b
			for _, nm := range names {
				touched[nm] = true
			}
			for _, d := range sums {
				digests[d] = true
			}
			if n < 500 {
				break
			}
		}
		if re := s.Reindex[t.format]; re != nil && len(touched) > 0 {
			removed := Removed{Names: slices.Collect(maps.Keys(touched)), SHA256s: slices.Collect(maps.Keys(digests))}
			// A failed rewrite keeps the removal; the next run repairs it.
			if err := re(ctx, t.name, removed); err != nil {
				logf("%s: rewriting indexes failed: %v", t.name, err)
			}
		}
		logf("%s: removed %d components, %d bytes (policies %v)", t.name, comps, bytes, t.policies)
		if err := audit.Write(ctx, s.pool, audit.Entry{Actor: "system", Action: "cleanup.run", TargetType: "repository", TargetID: t.name,
			Details: map[string]any{"components": comps, "bytes": bytes, "policies": t.policies}}); err != nil {
			return err
		}
	}
	return nil
}
