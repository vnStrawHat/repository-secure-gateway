package findings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"rsg/internal/security/audit"
	"rsg/internal/storage/asset"
	"rsg/internal/supplychain/policy"
)

var ErrNotFound = errors.New("alert not found")

type Alert struct {
	ID        int64          `json:"id,omitempty"` // 0 for computed alerts
	Kind      string         `json:"kind"`         // malicious | intel | circuit
	Severity  string         `json:"severity"`     // critical | warning
	Title     string         `json:"title"`
	Details   map[string]any `json:"details"`
	CreatedAt *time.Time     `json:"created_at"`
	Link      string         `json:"link"`
}

type Block struct {
	TS         time.Time `json:"ts"`
	Actor      string    `json:"actor"`
	Repository string    `json:"repository"`
	Component  string    `json:"component"`
	Reasons    []string  `json:"reasons"`
}

type Risk struct {
	Critical   int `json:"critical"`
	High       int `json:"high"`
	Medium     int `json:"medium"`
	Low        int `json:"low"`
	Unknown    int `json:"unknown"`
	Malicious  int `json:"malicious"`
	Components int `json:"components"` // components with at least one finding
}

// Alerts returns open malicious alerts, newest first.
func (s *Service) Alerts(ctx context.Context) ([]Alert, error) {
	rows, _ := s.pool.Query(ctx, `SELECT id, title, details, created_at FROM alert WHERE acknowledged_at IS NULL ORDER BY created_at DESC LIMIT 100`)
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Alert, error) {
		a := Alert{Kind: "malicious", Severity: "critical", Link: "/malware"}
		var at time.Time
		err := r.Scan(&a.ID, &a.Title, &a.Details, &at)
		a.CreatedAt = &at
		return a, err
	})
}

// Ack acknowledges an alert.
func (s *Service) Ack(ctx context.Context, id int64, ev audit.Entry) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var title string
		err := tx.QueryRow(ctx, `UPDATE alert SET acknowledged_at = now(), acknowledged_by = $2
			WHERE id = $1 AND acknowledged_at IS NULL RETURNING title`, id, ev.Actor).Scan(&title)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		ev.Action, ev.TargetType, ev.TargetID, ev.Details = "alert.ack", "alert", fmt.Sprint(id), map[string]string{"title": title}
		return audit.Write(ctx, tx, ev)
	})
}

// RiskSummary counts findings by severity over every repository.
func (s *Service) RiskSummary(ctx context.Context) (Risk, error) {
	var r Risk
	err := s.pool.QueryRow(ctx, `SELECT
		count(*) FILTER (WHERE kind = 'vulnerability' AND severity = 'CRITICAL'),
		count(*) FILTER (WHERE kind = 'vulnerability' AND severity = 'HIGH'),
		count(*) FILTER (WHERE kind = 'vulnerability' AND severity = 'MEDIUM'),
		count(*) FILTER (WHERE kind = 'vulnerability' AND severity = 'LOW'),
		count(*) FILTER (WHERE kind = 'vulnerability' AND severity = 'UNKNOWN'),
		count(*) FILTER (WHERE kind = 'malicious'),
		count(DISTINCT (repo_id, component_id))
		FROM finding`).Scan(&r.Critical, &r.High, &r.Medium, &r.Low, &r.Unknown, &r.Malicious, &r.Components)
	return r, err
}

// RecentBlocks returns the latest payload blocks from the audit log.
func (s *Service) RecentBlocks(ctx context.Context, limit int) ([]Block, error) {
	rows, _ := s.pool.Query(ctx, `SELECT ts, actor, coalesce(details->>'repository', ''), target_id, coalesce(details->'reasons', '[]')
		FROM audit_log WHERE action = 'policy.block' ORDER BY ts DESC LIMIT $1`, limit)
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Block, error) {
		var b Block
		var reasons []byte
		err := r.Scan(&b.TS, &b.Actor, &b.Repository, &b.Component, &reasons)
		if err == nil {
			err = json.Unmarshal(reasons, &b.Reasons)
		}
		return b, err
	})
}

type TopComponent struct {
	Namespace  string `json:"namespace"`
	Name       string `json:"name"`
	Version    string `json:"version"`
	Severity   string `json:"severity"` // worst; MALICIOUS when any malicious finding
	Advisories int    `json:"advisories"`
}

type RepoRisk struct {
	Repository string `json:"repository"`
	Format     string `json:"format"`
	Components int    `json:"components"` // stored
	Affected   int    `json:"affected"`
	Risk
	Top []TopComponent `json:"top"`
}

// worst orders severities for "top risky" (malicious first).
const worst = `max(CASE WHEN f.kind = 'malicious' THEN 5 ELSE CASE f.severity WHEN 'CRITICAL' THEN 4 WHEN 'HIGH' THEN 3
	WHEN 'MEDIUM' THEN 2 WHEN 'LOW' THEN 1 ELSE 0 END END)`

// RepoRisks is the risk overview: one row per hosted or proxy repository.
func (s *Service) RepoRisks(ctx context.Context) ([]RepoRisk, error) {
	rows, _ := s.pool.Query(ctx, `SELECT r.id, r.name, r.format,
		(SELECT count(*) FROM component c WHERE c.repo_id = r.id),
		count(DISTINCT f.component_id),
		count(f.*) FILTER (WHERE f.kind = 'vulnerability' AND f.severity = 'CRITICAL'),
		count(f.*) FILTER (WHERE f.kind = 'vulnerability' AND f.severity = 'HIGH'),
		count(f.*) FILTER (WHERE f.kind = 'vulnerability' AND f.severity = 'MEDIUM'),
		count(f.*) FILTER (WHERE f.kind = 'vulnerability' AND f.severity = 'LOW'),
		count(f.*) FILTER (WHERE f.kind = 'vulnerability' AND f.severity = 'UNKNOWN'),
		count(f.*) FILTER (WHERE f.kind = 'malicious')
		FROM repository r LEFT JOIN finding f ON f.repo_id = r.id
		WHERE r.type IN ('hosted', 'proxy') GROUP BY r.id ORDER BY r.name`)
	ids := map[string]int64{}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (RepoRisk, error) {
		var x RepoRisk
		var id int64
		err := row.Scan(&id, &x.Repository, &x.Format, &x.Components, &x.Affected,
			&x.Critical, &x.High, &x.Medium, &x.Low, &x.Unknown, &x.Malicious)
		ids[x.Repository] = id
		x.Top = []TopComponent{}
		return x, err
	})
	if err != nil {
		return nil, err
	}
	names := []string{"UNKNOWN", "LOW", "MEDIUM", "HIGH", "CRITICAL", "MALICIOUS"}
	for i := range out {
		if out[i].Affected == 0 {
			continue
		}
		rows, _ := s.pool.Query(ctx, `SELECT c.namespace, c.name, c.version, `+worst+`, count(*)
			FROM finding f JOIN component c ON c.id = f.component_id WHERE f.repo_id = $1
			GROUP BY c.id ORDER BY 4 DESC, 5 DESC, c.name LIMIT 5`, ids[out[i].Repository])
		top, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (TopComponent, error) {
			var t TopComponent
			var rank int
			err := r.Scan(&t.Namespace, &t.Name, &t.Version, &rank, &t.Advisories)
			t.Severity = names[rank]
			return t, err
		})
		if err != nil {
			return nil, err
		}
		out[i].Top = top
	}
	return out, nil
}

type Downloader struct {
	User     string    `json:"user"`
	ClientIP string    `json:"client_ip"`
	TS       time.Time `json:"ts"`
}

type Exposure struct {
	AdvisoryID   string       `json:"advisory_id"`
	Summary      string       `json:"summary"`
	Repository   string       `json:"repository"`
	Format       string       `json:"format"`
	Namespace    string       `json:"namespace"`
	Name         string       `json:"name"`
	Version      string       `json:"version"`
	FirstSeen    time.Time    `json:"first_seen"`
	Quarantined  bool         `json:"quarantined"`
	Downloads    int          `json:"downloads"`
	LastDownload *time.Time   `json:"last_download"`
	Downloaders  []Downloader `json:"downloaders"`
}

// MalwareExposure lists malicious findings with who downloaded them.
func (s *Service) MalwareExposure(ctx context.Context) ([]Exposure, error) {
	rows, _ := s.pool.Query(ctx, `SELECT f.advisory_id, coalesce(a.summary, ''), r.id, r.name, r.format, c.id, c.namespace, c.name, c.version, f.first_seen,
			(SELECT count(*) FROM download_log d WHERE d.component_id = c.id),
			(SELECT max(ts) FROM download_log d WHERE d.component_id = c.id)
		FROM finding f JOIN repository r ON r.id = f.repo_id JOIN component c ON c.id = f.component_id
		LEFT JOIN advisory a ON a.id = f.advisory_id AND a.ecosystem = CASE r.format WHEN 'maven' THEN 'Maven' WHEN 'npm' THEN 'npm' WHEN 'pypi' THEN 'PyPI' ELSE 'Go' END
		WHERE f.kind = 'malicious' ORDER BY 12 DESC NULLS LAST, f.first_seen DESC`)
	type row struct {
		Exposure
		repoID, compID int64
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		err := r.Scan(&x.AdvisoryID, &x.Summary, &x.repoID, &x.Repository, &x.Format, &x.compID, &x.Namespace, &x.Name, &x.Version,
			&x.FirstSeen, &x.Downloads, &x.LastDownload)
		return x, err
	})
	if err != nil {
		return nil, err
	}
	out := make([]Exposure, 0, len(list))
	for _, x := range list {
		d, err := s.policy.Check(ctx, policy.Target{RepoID: x.repoID, RepoName: x.Repository, Format: x.Format},
			asset.Coord{Namespace: x.Namespace, Name: x.Name, Version: x.Version})
		if err != nil {
			return nil, err
		}
		x.Quarantined = d.Action == policy.Block
		rows, _ := s.pool.Query(ctx, `SELECT coalesce(u.username, 'anonymous'), d.client_ip, d.ts FROM download_log d
			LEFT JOIN users u ON u.id = d.user_id WHERE d.component_id = $1 ORDER BY d.ts DESC LIMIT 20`, x.compID)
		x.Downloaders, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Downloader])
		if err != nil {
			return nil, err
		}
		out = append(out, x.Exposure)
	}
	return out, nil
}
