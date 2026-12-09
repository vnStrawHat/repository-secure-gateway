package findings

import (
	"context"
	"net/url"
	"rsg/internal/supplychain/intel"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"
)

type IntelState struct {
	Ecosystem string     `json:"ecosystem"`
	Status    string     `json:"status"`
	LoadedAt  *time.Time `json:"loaded_at"`
}

type Overview struct {
	Alerts       []Alert      `json:"alerts"`
	Intel        []IntelState `json:"intel"`
	Risk         Risk         `json:"risk"`
	RecentBlocks []Block      `json:"recent_blocks"`
}

// Overview gathers the S2 dashboard: stored malicious alerts plus alerts
// computed now (intel not fresh, open circuits).
func (s *Service) Overview(ctx context.Context) (Overview, error) {
	var o Overview
	var err error
	if o.Alerts, err = s.Alerts(ctx); err != nil {
		return o, err
	}
	srcs, err := s.intel.Sources(ctx)
	if err != nil {
		return o, err
	}
	o.Intel = []IntelState{}
	for _, src := range srcs {
		for _, e := range src.Ecosystems {
			o.Intel = append(o.Intel, IntelState{Ecosystem: e.Ecosystem, Status: e.Status, LoadedAt: e.LoadedAt})
			title := map[string]string{
				"failed": "Intel load failed for " + e.Ecosystem,
				"stale":  "Intel data for " + e.Ecosystem + " is stale",
				"never":  "No intel data for " + e.Ecosystem + ": its packages are served unchecked",
			}[e.Status]
			if e.Status == "never" && intel.IsDistro(e.Ecosystem) { // optional: only repositories that name it wait
				var n int
				if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM repository WHERE type = 'proxy' AND config->'intel'->>'ecosystem' = $1`, e.Ecosystem).Scan(&n); err != nil {
					return o, err
				}
				if n == 0 {
					title = ""
				}
			}
			if title != "" {
				o.Alerts = append(o.Alerts, Alert{Kind: "intel", Severity: "warning", Title: title,
					Details: map[string]any{"source": src.Name, "ecosystem": e.Ecosystem, "error": e.Error}, CreatedAt: e.LoadedAt, Link: "/intel"})
			}
		}
	}
	if s.scannerDB != nil {
		ready, at := s.scannerDB()
		title := ""
		switch {
		case !ready:
			title = "Image scanner database missing: images are not scanned"
		case at == nil || time.Since(*at) > 48*time.Hour:
			title = "Image scanner database is older than 48 h"
		}
		if title != "" {
			o.Alerts = append(o.Alerts, Alert{Kind: "scanner", Severity: "warning", Title: title, CreatedAt: at, Link: "/settings?tab=scanner"})
		}
	}
	rows, _ := s.pool.Query(ctx, `SELECT name FROM repository WHERE status = 'circuit_open' ORDER BY name`)
	open, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return o, err
	}
	for _, name := range open {
		o.Alerts = append(o.Alerts, Alert{Kind: "circuit", Severity: "warning", Title: "Upstream of " + name + " is failing: circuit open",
			Details: map[string]any{"repository": name}, Link: "/repositories?repo=" + url.QueryEscape(name)})
	}
	if o.Risk, err = s.RiskSummary(ctx); err != nil {
		return o, err
	}
	o.RecentBlocks, err = s.RecentBlocks(ctx, 10)
	return o, err
}

// Collector exports intel freshness, findings and open alerts as metrics,
// read from the database at scrape time.
func (s *Service) Collector() prometheus.Collector { return collector{s} }

type collector struct{ s *Service }

var (
	descAge      = prometheus.NewDesc("rsg_intel_data_age_seconds", "Age of the last good intel load.", []string{"ecosystem"}, nil)
	descFailed   = prometheus.NewDesc("rsg_intel_load_failed", "1 when the latest intel load of the ecosystem failed.", []string{"ecosystem"}, nil)
	descFindings = prometheus.NewDesc("rsg_findings", "Findings on stored components.", []string{"severity"}, nil)
	descAlerts   = prometheus.NewDesc("rsg_alerts_open", "Unacknowledged security alerts.", nil, nil)
)

func (collector) Describe(ch chan<- *prometheus.Desc) {
	ch <- descAge
	ch <- descFailed
	ch <- descFindings
	ch <- descAlerts
}

func (c collector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	rows, _ := c.s.pool.Query(ctx, `SELECT ecosystem,
		extract(epoch FROM now() - max(loaded_at) FILTER (WHERE status = 'ok')),
		(array_agg(status ORDER BY id DESC))[1] = 'failed'
		FROM intel_snapshot GROUP BY ecosystem`)
	var eco string
	var age *float64
	var failed bool
	pgx.ForEachRow(rows, []any{&eco, &age, &failed}, func() error {
		if age != nil {
			ch <- prometheus.MustNewConstMetric(descAge, prometheus.GaugeValue, *age, eco)
		}
		f := 0.0
		if failed {
			f = 1
		}
		ch <- prometheus.MustNewConstMetric(descFailed, prometheus.GaugeValue, f, eco)
		return nil
	})
	if r, err := c.s.RiskSummary(ctx); err == nil {
		for sev, n := range map[string]int{"critical": r.Critical, "high": r.High, "medium": r.Medium, "low": r.Low, "unknown": r.Unknown, "malicious": r.Malicious} {
			ch <- prometheus.MustNewConstMetric(descFindings, prometheus.GaugeValue, float64(n), sev)
		}
	}
	var n int
	if c.s.pool.QueryRow(ctx, `SELECT count(*) FROM alert WHERE acknowledged_at IS NULL`).Scan(&n) == nil {
		ch <- prometheus.MustNewConstMetric(descAlerts, prometheus.GaugeValue, float64(n))
	}
}
