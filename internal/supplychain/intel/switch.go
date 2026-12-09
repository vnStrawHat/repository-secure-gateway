package intel

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"rsg/internal/platform/task"
	"rsg/internal/security/audit"
)

// ErrDisabled is returned for a sync or import of a switched-off ecosystem.
var ErrDisabled = errors.New("intel: ecosystem is disabled")

// ErrEnabled is returned when deleting the data of an ecosystem still on.
var ErrEnabled = errors.New("intel: disable the ecosystem before deleting its data")

// Enabled reports whether an ecosystem's advisories are synced and matched (spec 047).
func (s *Service) Enabled(ecosystem string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.off[ecosystem]
}

// SetEnabled switches an ecosystem on or off. Off: no sync or import,
// lookups return nothing and re-evaluation skips it, keeping its findings
// until they are deleted. On: re-evaluation is queued, and its first load
// when it has no data (a distribution only when a repository names it).
func (s *Service) SetEnabled(ctx context.Context, ecosystem string, enabled bool, ev audit.Entry) error {
	if !known(ecosystem) {
		return ErrNotEcosystem
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q, action := `DELETE FROM intel_ecosystem_disabled WHERE ecosystem = $1`, "intel.ecosystem.enable"
		args := []any{ecosystem}
		if !enabled {
			q, action = `INSERT INTO intel_ecosystem_disabled (ecosystem, disabled_by) VALUES ($1, $2) ON CONFLICT DO NOTHING`, "intel.ecosystem.disable"
			args = append(args, ev.Actor)
		}
		if _, err := tx.Exec(ctx, q, args...); err != nil {
			return err
		}
		ev.Action, ev.TargetType, ev.TargetID = action, "intel_ecosystem", ecosystem
		return audit.Write(ctx, tx, ev)
	})
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.off[ecosystem] = !enabled
	s.gen++
	s.cache = map[cacheKey][]entry{}
	loaded := s.loaded[ecosystem]
	s.mu.Unlock()
	if !enabled {
		return nil
	}
	if !loaded && (!IsDistro(ecosystem) || s.named(ctx, ecosystem)) {
		if err := s.queueSync(ctx, ecosystem); err != nil {
			return err
		}
	}
	return task.Enqueue(ctx, s.pool, "intel-reevaluate", struct{}{})
}

// Purge deletes the advisories and load history of a switched-off
// ecosystem. The caller deletes the findings (findings.Forget).
func (s *Service) Purge(ctx context.Context, ecosystem string, ev audit.Entry) error {
	if !known(ecosystem) {
		return ErrNotEcosystem
	}
	if s.Enabled(ecosystem) {
		return ErrEnabled
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		for _, q := range []string{`DELETE FROM advisory_affected WHERE ecosystem = $1`, `DELETE FROM advisory WHERE ecosystem = $1`,
			`DELETE FROM intel_snapshot WHERE ecosystem = $1`} {
			if _, err := tx.Exec(ctx, q, ecosystem); err != nil {
				return err
			}
		}
		ev.Action, ev.TargetType, ev.TargetID = "intel.ecosystem.purge", "intel_ecosystem", ecosystem
		return audit.Write(ctx, tx, ev)
	})
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.loaded[ecosystem] = false
	delete(s.keys, ecosystem)
	s.gen++
	s.cache = map[cacheKey][]entry{}
	s.mu.Unlock()
	return nil
}

// queueSync queues a sync of one ecosystem from every online source.
func (s *Service) queueSync(ctx context.Context, ecosystem string) error {
	srcs, err := s.Sources(ctx)
	if err != nil {
		return err
	}
	for _, src := range srcs {
		if src.Mode == "online" {
			if err := task.Enqueue(ctx, s.pool, "intel-sync", SyncPayload{Source: src.Name, Ecosystem: ecosystem}); err != nil {
				return err
			}
		}
	}
	return nil
}
