package audit

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Record is a stored audit entry.
type Record struct {
	ID         int64           `json:"id"`
	TS         time.Time       `json:"ts"`
	Actor      string          `json:"actor"`
	ClientIP   string          `json:"client_ip"`
	Action     string          `json:"action"`
	TargetType string          `json:"target_type"`
	TargetID   string          `json:"target_id"`
	Details    json.RawMessage `json:"details"`
}

// Filter selects audit entries. Action is a prefix; Before is an id cursor (0 = newest).
type Filter struct {
	Actor, Action, Target string
	From, To              *time.Time
	Before                int64
	Limit                 int
}

// Actions lists the distinct actions of the log, sorted. It steps through the
// (action, ts) index one action at a time, so its cost follows the number of
// actions, not the size of the log.
func Actions(ctx context.Context, pool *pgxpool.Pool) ([]string, error) {
	rows, _ := pool.Query(ctx, `
		WITH RECURSIVE a AS (
			(SELECT action FROM audit_log ORDER BY action LIMIT 1)
			UNION ALL
			SELECT (SELECT action FROM audit_log WHERE action > a.action ORDER BY action LIMIT 1) FROM a WHERE a.action IS NOT NULL
		)
		SELECT action FROM a WHERE action IS NOT NULL`)
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if out == nil {
		out = []string{}
	}
	return out, err
}

// Query lists audit entries, newest first.
func Query(ctx context.Context, pool *pgxpool.Pool, f Filter) ([]Record, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	rows, _ := pool.Query(ctx, `
		SELECT id, ts, actor, client_ip, action, target_type, target_id, details FROM audit_log
		WHERE ($1 = '' OR actor = $1) AND ($2 = '' OR starts_with(action, $2)) AND ($3 = '' OR target_id = $3)
		  AND ($4::timestamptz IS NULL OR ts >= $4) AND ($5::timestamptz IS NULL OR ts < $5)
		  AND ($6 = 0 OR id < $6)
		ORDER BY id DESC LIMIT $7`, f.Actor, f.Action, f.Target, f.From, f.To, f.Before, f.Limit)
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Record, error) {
		var r Record
		return r, row.Scan(&r.ID, &r.TS, &r.Actor, &r.ClientIP, &r.Action, &r.TargetType, &r.TargetID, &r.Details)
	})
}
