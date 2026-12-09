package notify

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"rsg/internal/security/audit"
)

// SMTP is the mail server notifications go through. It does not use the
// outbound HTTP proxy; TLS trusts the system roots.
type SMTP struct {
	Host        string `json:"host"` // empty: e-mail off
	Port        int    `json:"port"`
	TLS         string `json:"tls"` // starttls, tls, none
	Username    string `json:"username"`
	Password    string `json:"password,omitempty"` // write-only; sealed in the DB
	PasswordSet bool   `json:"password_set"`
	From        string `json:"from"`

	plain string
}

const smtpKey = "smtp"

func (s *Service) SMTP(ctx context.Context) (SMTP, error) {
	m := SMTP{Port: 587, TLS: "starttls"}
	var raw []byte
	err := s.pool.QueryRow(ctx, `SELECT value FROM setting WHERE key = $1`, smtpKey).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return m, nil
	}
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return m, err
	}
	if m.plain, err = s.box.Open(m.Password); err != nil {
		return m, err
	}
	m.PasswordSet, m.Password = m.Password != "", ""
	return m, nil
}

func local(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// SaveSMTP validates and stores m. An empty password keeps the stored one;
// an empty username clears both.
func (s *Service) SaveSMTP(ctx context.Context, m SMTP, ev audit.Entry) (SMTP, error) {
	m.Host, m.Username, m.From = strings.TrimSpace(m.Host), strings.TrimSpace(m.Username), strings.TrimSpace(m.From)
	f := map[string]string{}
	if m.Host != "" {
		if strings.ContainsAny(m.Host, " /:") {
			f["host"] = "a host name or address"
		}
		if m.Port < 1 || m.Port > 65535 {
			f["port"] = "1 to 65535"
		}
		if a, err := mail.ParseAddress(m.From); err != nil || a.Name != "" {
			f["from"] = "an address such as rsg@example.com"
		}
	}
	switch m.TLS {
	case "starttls", "tls":
	case "none":
		// The password would cross the network in clear text.
		if m.Username != "" && !local(m.Host) {
			f["tls"] = "authentication needs starttls or tls"
		}
	default:
		f["tls"] = "starttls, tls or none"
	}
	if len(f) > 0 {
		return m, &ValidationError{Fields: f}
	}
	cur, err := s.SMTP(ctx)
	if err != nil {
		return m, err
	}
	switch {
	case m.Username == "":
		m.plain = ""
	case m.Password != "":
		m.plain = m.Password
	default:
		m.plain = cur.plain
	}
	stored := m
	stored.Password, stored.PasswordSet = s.box.Seal(m.plain), false
	raw, _ := json.Marshal(stored)
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO setting (key, value) VALUES ($1, $2)
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, smtpKey, raw); err != nil {
			return err
		}
		ev.Action, ev.TargetType, ev.TargetID = "settings.smtp.update", "setting", smtpKey
		ev.Details = map[string]any{"host": m.Host, "port": m.Port, "tls": m.TLS, "from": m.From, "username": m.Username}
		return audit.Write(ctx, tx, ev)
	})
	m.PasswordSet, m.Password = m.plain != "", ""
	return m, err
}

// TestSMTP sends one message to `to` with the stored settings.
func (s *Service) TestSMTP(ctx context.Context, to string) error {
	if a, err := mail.ParseAddress(to); err != nil || a.Name != "" {
		return &ValidationError{Fields: map[string]string{"to": "an address such as you@example.com"}}
	}
	m, err := s.SMTP(ctx)
	if err != nil {
		return err
	}
	return m.send(ctx, []string{to}, "[rsg] test message", "This is a test message from the Repository Secure Gateway.\n")
}

// sendEvent mails one event to the recipients.
func (m *SMTP) sendEvent(ctx context.Context, to []string, typ string, created time.Time, payload json.RawMessage) error {
	var p struct {
		Actor      string `json:"actor"`
		TargetType string `json:"target_type"`
		TargetID   string `json:"target_id"`
		Title      string `json:"title"`
	}
	json.Unmarshal(payload, &p)
	target := strings.TrimSpace(p.TargetType + " " + p.TargetID)
	if target == "" {
		target = p.Title
	}
	target = oneLine(target)
	var pretty bytes.Buffer
	if json.Indent(&pretty, payload, "", "  ") != nil {
		pretty.Write(payload)
	}
	body := fmt.Sprintf("Event: %s\nTime: %s\nActor: %s\nTarget: %s\n\n%s\n", typ, created.UTC().Format(time.RFC3339), p.Actor, target, pretty.String())
	subject := "[rsg] " + typ
	if target != "" {
		subject += ": " + target
	}
	return m.send(ctx, to, subject, body)
}

func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
}

// header makes s safe for a header line: no control characters (no CRLF
// injection), at most 200 runes, RFC 2047 encoded when not ASCII.
func header(s string) string {
	s = oneLine(s)
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200])
	}
	return mime.QEncoding.Encode("utf-8", s)
}

func (m *SMTP) send(ctx context.Context, to []string, subject, body string) error {
	if m == nil || m.Host == "" {
		return errors.New("e-mail is not set up (Settings, E-mail)")
	}
	addr := net.JoinHostPort(m.Host, strconv.Itoa(m.Port))
	d := net.Dialer{Timeout: 10 * time.Second}
	var conn net.Conn
	var err error
	if m.TLS == "tls" {
		conn, err = (&tls.Dialer{NetDialer: &d, Config: &tls.Config{ServerName: m.Host}}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	conn.SetDeadline(time.Now().Add(30 * time.Second))
	c, err := smtp.NewClient(conn, m.Host)
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()
	if m.TLS == "starttls" {
		if err := c.StartTLS(&tls.Config{ServerName: m.Host}); err != nil {
			return fmt.Errorf("starttls: %w", err)
		}
	}
	if m.Username != "" {
		if err := c.Auth(smtp.PlainAuth("", m.Username, m.plain, m.Host)); err != nil {
			return fmt.Errorf("auth: %w", err)
		}
	}
	if err := c.Mail(m.From); err != nil {
		return err
	}
	for _, r := range to {
		if err := c.Rcpt(r); err != nil {
			return fmt.Errorf("%s: %w", r, err)
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n%s",
		m.From, strings.Join(to, ", "), header(subject), time.Now().Format(time.RFC1123Z), body)
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}
