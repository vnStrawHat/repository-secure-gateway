// Package notify sends gateway events to webhooks and e-mail (spec 038).
// Triggers fill the notification_event outbox; Run expands it into
// per-channel deliveries and sends them with retries.
package notify

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/mail"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/security/audit"
	"rsg/internal/security/secret"
)

var (
	ErrNotFound = errors.New("notification channel not found")
	ErrExists   = errors.New("a notification channel with this name exists")
)

// ValidationError maps JSON fields to messages.
type ValidationError struct{ Fields map[string]string }

func (e *ValidationError) Error() string { return "invalid notification settings" }

// Channel is a webhook or an e-mail recipient list subscribed to event patterns.
type Channel struct {
	Name         string    `json:"name"`
	Kind         string    `json:"kind"` // webhook, email
	Enabled      bool      `json:"enabled"`
	URL          string    `json:"url"`
	Secret       string    `json:"secret,omitempty"` // write-only; sealed in the DB
	SecretSet    bool      `json:"secret_set"`
	Recipients   []string  `json:"recipients"`
	Events       []string  `json:"events"` // path.Match patterns on the event type
	LastDelivery *Delivery `json:"last_delivery,omitempty"`

	id    int64
	plain string // decrypted secret
}

// Delivery is one event sent (or being sent) to one channel.
type Delivery struct {
	ID            int64      `json:"id"`
	Event         string     `json:"event"`
	Status        string     `json:"status"` // pending, delivered, failed
	Attempts      int        `json:"attempts"`
	LastStatus    *int       `json:"last_status,omitempty"`
	LastError     string     `json:"last_error,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	DeliveredAt   *time.Time `json:"delivered_at,omitempty"`
	NextAttemptAt time.Time  `json:"next_attempt_at"`
}

// Service administers channels and SMTP settings and runs delivery.
type Service struct {
	pool *pgxpool.Pool
	box  *secret.Box
	http func() (*http.Client, error) // follows the outbound settings
	log  *slog.Logger

	Interval  time.Duration
	lastPrune time.Time
}

func New(pool *pgxpool.Pool, box *secret.Box, httpClient func() (*http.Client, error), log *slog.Logger) *Service {
	return &Service{pool: pool, box: box, http: httpClient, log: log, Interval: 5 * time.Second}
}

const chanQuery = `SELECT c.id, c.name, c.kind, c.enabled, c.url, c.secret, c.recipients, c.events,
	d.id, d.event_type, d.status, d.attempts, d.last_status, d.last_error, d.created_at, d.delivered_at, d.next_attempt_at
FROM notification_channel c LEFT JOIN LATERAL (
	SELECT * FROM notification_delivery WHERE channel_id = c.id ORDER BY id DESC LIMIT 1) d ON true `

func (s *Service) scanChannel(row pgx.CollectableRow) (Channel, error) {
	var c Channel
	var sealed string
	var did *int64
	var ev, st, lastErr *string
	var att *int
	var created, next *time.Time
	var d Delivery
	if err := row.Scan(&c.id, &c.Name, &c.Kind, &c.Enabled, &c.URL, &sealed, &c.Recipients, &c.Events,
		&did, &ev, &st, &att, &d.LastStatus, &lastErr, &created, &d.DeliveredAt, &next); err != nil {
		return c, err
	}
	var err error
	if c.plain, err = s.box.Open(sealed); err != nil {
		return c, err
	}
	c.SecretSet = sealed != ""
	if did != nil {
		d.ID, d.Event, d.Status, d.Attempts, d.CreatedAt, d.NextAttemptAt = *did, *ev, *st, *att, *created, *next
		if lastErr != nil {
			d.LastError = *lastErr
		}
		c.LastDelivery = &d
	}
	return c, nil
}

func (s *Service) Channels(ctx context.Context) ([]Channel, error) {
	rows, _ := s.pool.Query(ctx, chanQuery+`ORDER BY c.name`)
	return pgx.CollectRows(rows, s.scanChannel)
}

func (s *Service) Channel(ctx context.Context, name string) (Channel, error) {
	rows, _ := s.pool.Query(ctx, chanQuery+`WHERE c.name = $1`, name)
	c, err := pgx.CollectExactlyOneRow(rows, s.scanChannel)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

var nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// check normalizes c and validates it; cur is the stored channel on update.
func check(c *Channel, cur *Channel) error {
	f := map[string]string{}
	if cur == nil && !nameRE.MatchString(c.Name) {
		f["name"] = "lowercase letters, digits, . _ -; at most 64"
	}
	if c.Kind != "webhook" && c.Kind != "email" {
		f["kind"] = "webhook or email"
	}
	var events []string
	for _, e := range c.Events {
		if e = strings.TrimSpace(e); e == "" {
			continue
		}
		if _, err := path.Match(e, ""); err != nil || len(e) > 100 {
			f["events"] = "invalid pattern " + e
		}
		events = append(events, e)
	}
	if c.Events = events; len(events) == 0 || len(events) > 50 {
		f["events"] = "1 to 50 event patterns"
	}
	switch c.Kind {
	case "webhook":
		c.URL, c.Recipients = strings.TrimSpace(c.URL), []string{}
		if u, err := url.Parse(c.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || len(c.URL) > 2000 {
			f["url"] = "http(s)://host/path without credentials"
		}
		switch {
		case c.Secret != "":
			c.plain = c.Secret
		case cur != nil:
			c.plain = cur.plain
		}
		if n := len(c.plain); n < 16 || n > 200 {
			f["secret"] = "16 to 200 characters"
		}
	case "email":
		c.URL, c.plain = "", ""
		var rcpt []string
		for _, r := range c.Recipients {
			if r = strings.TrimSpace(r); r == "" {
				continue
			}
			if a, err := mail.ParseAddress(r); err != nil || a.Name != "" {
				f["recipients"] = "not an address: " + r
			}
			rcpt = append(rcpt, r)
		}
		if c.Recipients = rcpt; len(rcpt) == 0 || len(rcpt) > 20 {
			f["recipients"] = "1 to 20 addresses"
		}
	}
	if len(f) > 0 {
		return &ValidationError{Fields: f}
	}
	return nil
}

func auditDetails(c Channel) map[string]any {
	// The URL may carry a token in its query: never audited, nor the secret.
	return map[string]any{"kind": c.Kind, "enabled": c.Enabled, "events": c.Events, "recipients": len(c.Recipients)}
}

func (s *Service) Create(ctx context.Context, c Channel, ev audit.Entry) error {
	if err := check(&c, nil); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO notification_channel (name, kind, enabled, url, secret, recipients, events)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, c.Name, c.Kind, c.Enabled, c.URL, s.box.Seal(c.plain), c.Recipients, c.Events)
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23505" {
			return ErrExists
		}
		if err != nil {
			return err
		}
		ev.Action, ev.TargetType, ev.TargetID, ev.Details = "notification_channel.create", "notification_channel", c.Name, auditDetails(c)
		return audit.Write(ctx, tx, ev)
	})
}

// Update changes everything but the name and the kind. Disabling a channel
// fails its pending deliveries.
func (s *Service) Update(ctx context.Context, name string, c Channel, ev audit.Entry) error {
	cur, err := s.Channel(ctx, name)
	if err != nil {
		return err
	}
	c.Name, c.Kind = name, cur.Kind
	if err := check(&c, &cur); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE notification_channel SET enabled = $2, url = $3, secret = $4, recipients = $5, events = $6,
			updated_at = now() WHERE id = $1`, cur.id, c.Enabled, c.URL, s.box.Seal(c.plain), c.Recipients, c.Events); err != nil {
			return err
		}
		if !c.Enabled {
			if _, err := tx.Exec(ctx, `UPDATE notification_delivery SET status = 'failed', last_error = 'channel disabled'
				WHERE channel_id = $1 AND status = 'pending'`, cur.id); err != nil {
				return err
			}
		}
		ev.Action, ev.TargetType, ev.TargetID, ev.Details = "notification_channel.update", "notification_channel", name, auditDetails(c)
		return audit.Write(ctx, tx, ev)
	})
}

func (s *Service) Delete(ctx context.Context, name string, ev audit.Entry) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM notification_channel WHERE name = $1`, name)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		ev.Action, ev.TargetType, ev.TargetID = "notification_channel.delete", "notification_channel", name
		return audit.Write(ctx, tx, ev)
	})
}

// Deliveries lists a channel's last 100 deliveries, newest first.
func (s *Service) Deliveries(ctx context.Context, name string) ([]Delivery, error) {
	c, err := s.Channel(ctx, name)
	if err != nil {
		return nil, err
	}
	rows, _ := s.pool.Query(ctx, `SELECT id, event_type, status, attempts, last_status, coalesce(last_error, ''), created_at, delivered_at, next_attempt_at
		FROM notification_delivery WHERE channel_id = $1 ORDER BY id DESC LIMIT 100`, c.id)
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Delivery, error) {
		var d Delivery
		err := r.Scan(&d.ID, &d.Event, &d.Status, &d.Attempts, &d.LastStatus, &d.LastError, &d.CreatedAt, &d.DeliveredAt, &d.NextAttemptAt)
		return d, err
	})
}
