// Package audit records security and configuration events in audit_log.
package audit

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5/pgconn"
)

// Execer is a pool or a transaction.
type Execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

type Entry struct {
	Actor      string // username, "anonymous" or "system"
	ActorID    *int64
	ClientIP   string
	Action     string // e.g. "user.create"
	TargetType string
	TargetID   string
	Details    any // never secrets
}

// Write inserts e. Inside a tx the event commits or rolls back with the change.
func Write(ctx context.Context, q Execer, e Entry) error {
	details := []byte("{}")
	if e.Details != nil {
		b, err := json.Marshal(e.Details)
		if err != nil {
			return err
		}
		details = b
	}
	_, err := q.Exec(ctx, `INSERT INTO audit_log (actor, actor_id, client_ip, action, target_type, target_id, details)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, e.Actor, e.ActorID, e.ClientIP, e.Action, e.TargetType, e.TargetID, details)
	return err
}
