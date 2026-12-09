package notify

import (
	"context"
	"encoding/json"
	"path"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// backoff is the wait after the n-th failed attempt; the sixth fails for good.
var backoff = []time.Duration{30 * time.Second, 2 * time.Minute, 10 * time.Minute, time.Hour, 6 * time.Hour}

// Run delivers until ctx ends. Safe with several replicas.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(s.Interval)
	defer t.Stop()
	for {
		if err := s.Pass(ctx); err != nil && ctx.Err() == nil {
			s.log.Warn("notifications", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Pass expands queued events into deliveries, sends the due ones and, once
// an hour, forgets old deliveries.
func (s *Service) Pass(ctx context.Context) error {
	if err := s.expand(ctx); err != nil {
		return err
	}
	if err := s.sendDue(ctx); err != nil {
		return err
	}
	if time.Since(s.lastPrune) > time.Hour {
		s.lastPrune = time.Now()
		if _, err := s.pool.Exec(ctx, `DELETE FROM notification_delivery WHERE created_at < now() - interval '30 days'`); err != nil {
			return err
		}
		if _, err := s.pool.Exec(ctx, `DELETE FROM notification_throttle WHERE until < now()`); err != nil {
			return err
		}
	}
	return nil
}

func matches(patterns []string, typ string) bool {
	for _, p := range patterns {
		if ok, _ := path.Match(p, typ); ok {
			return true
		}
	}
	return false
}

func (s *Service) expand(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		type event struct {
			id      int64
			typ     string
			payload string
			created time.Time
		}
		rows, _ := tx.Query(ctx, `SELECT id, type, payload::text, created_at FROM notification_event ORDER BY id LIMIT 500 FOR UPDATE SKIP LOCKED`)
		evs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (event, error) {
			var e event
			return e, r.Scan(&e.id, &e.typ, &e.payload, &e.created)
		})
		if err != nil || len(evs) == 0 {
			return err
		}
		type channel struct {
			id     int64
			events []string
		}
		rows, _ = tx.Query(ctx, `SELECT id, events FROM notification_channel WHERE enabled`)
		chans, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (channel, error) {
			var c channel
			return c, r.Scan(&c.id, &c.events)
		})
		if err != nil {
			return err
		}
		var ids, cids []int64
		var types, payloads []string
		var created []time.Time
		for _, e := range evs {
			ids = append(ids, e.id)
			for _, c := range chans {
				if matches(c.events, e.typ) {
					cids, types, payloads, created = append(cids, c.id), append(types, e.typ), append(payloads, e.payload), append(created, e.created)
				}
			}
		}
		if len(cids) > 0 {
			if _, err := tx.Exec(ctx, `INSERT INTO notification_delivery (channel_id, event_type, payload, created_at)
				SELECT * FROM unnest($1::bigint[], $2::text[], $3::jsonb[], $4::timestamptz[])`, cids, types, payloads, created); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `DELETE FROM notification_event WHERE id = ANY($1)`, ids)
		return err
	})
}

// due is a claimed delivery with what sending it needs.
type due struct {
	id       int64
	typ      string
	payload  json.RawMessage
	created  time.Time
	attempts int
	ch       Channel
}

func (s *Service) sendDue(ctx context.Context) error {
	// Claim with a lease (next_attempt_at moves past the send timeout) in one
	// statement, so no transaction stays open while sending.
	rows, _ := s.pool.Query(ctx, `UPDATE notification_delivery d SET next_attempt_at = now() + interval '2 minutes'
		FROM notification_channel c
		WHERE c.id = d.channel_id AND d.id IN (
			SELECT d2.id FROM notification_delivery d2 JOIN notification_channel c2 ON c2.id = d2.channel_id
			WHERE d2.status = 'pending' AND d2.next_attempt_at <= now() AND c2.enabled
			ORDER BY d2.next_attempt_at LIMIT 50 FOR UPDATE OF d2 SKIP LOCKED)
		RETURNING d.id, d.event_type, d.payload::text, d.created_at, d.attempts, c.name, c.kind, c.url, c.secret, c.recipients`)
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (due, error) {
		var d due
		var payload, sealed string
		if err := r.Scan(&d.id, &d.typ, &payload, &d.created, &d.attempts, &d.ch.Name, &d.ch.Kind, &d.ch.URL, &sealed, &d.ch.Recipients); err != nil {
			return d, err
		}
		d.payload = json.RawMessage(payload)
		var err error
		d.ch.plain, err = s.box.Open(sealed)
		return d, err
	})
	if err != nil || len(list) == 0 {
		return err
	}
	var smtpCfg *SMTP
	for _, d := range list {
		if d.ch.Kind == "email" {
			m, err := s.SMTP(ctx)
			if err != nil {
				return err
			}
			smtpCfg = &m
			break
		}
	}
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for _, d := range list {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			status, err := s.send(ctx, d.ch, smtpCfg, d.id, d.typ, d.created, d.payload)
			s.record(context.WithoutCancel(ctx), d, status, err)
		}()
	}
	wg.Wait()
	return nil
}

func (s *Service) record(ctx context.Context, d due, status int, sendErr error) {
	var last *int
	if status != 0 {
		last = &status
	}
	var err error
	if sendErr == nil {
		_, err = s.pool.Exec(ctx, `UPDATE notification_delivery SET status = 'delivered', attempts = attempts + 1, last_status = $2,
			last_error = NULL, delivered_at = now() WHERE id = $1`, d.id, last)
	} else {
		state, wait := "failed", time.Duration(0)
		if d.attempts < len(backoff) {
			state, wait = "pending", backoff[d.attempts]
		}
		_, err = s.pool.Exec(ctx, `UPDATE notification_delivery SET status = $2, attempts = attempts + 1, last_status = $3, last_error = $4,
			next_attempt_at = now() + $5::interval WHERE id = $1`, d.id, state, last, clip(sendErr.Error()), wait)
	}
	if err != nil {
		s.log.Warn("notification delivery state", "id", d.id, "err", err)
	}
}

func clip(s string) string {
	if len(s) > 300 {
		return s[:300] + "…"
	}
	return s
}

// TestResult is what a channel test reports.
type TestResult struct {
	OK         bool   `json:"ok"`
	Status     int    `json:"status,omitempty"`
	Error      string `json:"error,omitempty"`
	DurationMS int64  `json:"duration_ms"`
}

// Test sends a "ping" event to the channel now.
func (s *Service) Test(ctx context.Context, name string) (TestResult, error) {
	c, err := s.Channel(ctx, name)
	if err != nil {
		return TestResult{}, err
	}
	var m *SMTP
	if c.Kind == "email" {
		v, err := s.SMTP(ctx)
		if err != nil {
			return TestResult{}, err
		}
		m = &v
	}
	start := time.Now()
	status, err := s.send(ctx, c, m, 0, "ping", start, json.RawMessage(`{}`))
	r := TestResult{OK: err == nil, Status: status, DurationMS: time.Since(start).Milliseconds()}
	if err != nil {
		r.Error = clip(err.Error())
	}
	return r, nil
}

func (s *Service) send(ctx context.Context, c Channel, m *SMTP, id int64, typ string, created time.Time, payload json.RawMessage) (int, error) {
	if c.Kind == "email" {
		return 0, m.sendEvent(ctx, c.Recipients, typ, created, payload)
	}
	return s.post(ctx, c, id, typ, created, payload)
}
