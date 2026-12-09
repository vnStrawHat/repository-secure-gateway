package scanner

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"rsg/internal/security/audit"
	"rsg/internal/supplychain/intel"
	"rsg/internal/supplychain/policy"
)

// Scan states stored in image_scan.
const (
	Pending     = "pending"
	Scanned     = "scanned"
	NoData      = "no-data"
	Unsupported = "unsupported"
	Failed      = "failed"
)

// Scan is the stored scan of one image manifest of a repository.
type Scan struct {
	Digest    string     `json:"digest"` // "sha256:<hex>"
	Status    string     `json:"status"`
	Result    *Result    `json:"result"`
	Error     string     `json:"error,omitempty"`
	ScannedAt *time.Time `json:"scanned_at"`
}

// Querier is a pool or a transaction.
type Querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Get returns the scan of the manifest with sha256 hex digest in repo, or
// nil when there is none.
func Get(ctx context.Context, q Querier, repoID int64, hex string) (*Scan, error) {
	s := Scan{Digest: "sha256:" + hex}
	err := q.QueryRow(ctx, `SELECT status, result, error, scanned_at FROM image_scan WHERE repo_id = $1 AND digest = $2`,
		repoID, hex).Scan(&s.Status, &s.Result, &s.Error, &s.ScannedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &s, err
}

// Claim records a pending scan; true when this call created it, so the
// caller queues the job (several pulls of a new image queue one scan).
func Claim(ctx context.Context, q audit.Execer, repoID int64, hex string) (bool, error) {
	tag, err := q.Exec(ctx, `INSERT INTO image_scan (repo_id, digest, status) VALUES ($1, $2, 'pending') ON CONFLICT DO NOTHING`, repoID, hex)
	return tag.RowsAffected() == 1, err
}

// Save stores the outcome of a scan: the result, or the error (ErrNoDB →
// no-data, ErrUnsupported → unsupported, anything else → failed).
func Save(ctx context.Context, q audit.Execer, repoID int64, hex string, res *Result, scanErr error) error {
	status, msg := Scanned, ""
	switch {
	case errors.Is(scanErr, ErrNoDB):
		status, msg, res = NoData, scanErr.Error(), nil
	case errors.Is(scanErr, ErrUnsupported):
		status, msg, res = Unsupported, scanErr.Error(), nil
	case scanErr != nil:
		status, msg, res = Failed, scanErr.Error(), nil
	}
	_, err := q.Exec(ctx, `INSERT INTO image_scan (repo_id, digest, status, result, error, scanned_at) VALUES ($1, $2, $3, $4, $5, now())
		ON CONFLICT (repo_id, digest) DO UPDATE SET status = $3, result = $4, error = $5, scanned_at = now()`,
		repoID, hex, status, res, msg)
	return err
}

// Matches turns a result into advisory matches for the rules, one per
// advisory. The package named is the first one with a fix, else the first.
func Matches(res *Result) []policy.ImageMatch {
	out := []policy.ImageMatch{}
	if res == nil {
		return out
	}
	at := map[string]int{}
	for _, f := range res.Findings {
		i, seen := at[f.ID]
		if seen && (out[i].Fixed != "" || f.Fixed == "") {
			continue
		}
		m := policy.ImageMatch{Package: f.Package + " " + f.Version, Fixed: f.Fixed, Status: f.Status, Target: f.Target,
			Match: intel.Match{ID: f.ID, Kind: "vulnerability", Severity: f.Severity, CVSS: f.CVSS, HasFix: f.Fixed != "", Summary: f.Title}}
		if seen {
			out[i] = m
		} else {
			at[f.ID] = len(out)
			out = append(out, m)
		}
	}
	return out
}
