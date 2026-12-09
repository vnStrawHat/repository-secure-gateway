// Package upstream fetches content for proxy repositories: outbound HTTP
// settings, per-repo clients, TTLs, singleflight, negative cache, circuit
// breaker and stale-on-error (spec 010).
package upstream

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/net/http/httpproxy"

	"rsg/internal/security/audit"
	"rsg/internal/security/secret"
)

// Outbound holds the global outbound HTTP settings (setting key "outbound").
type Outbound struct {
	ProxyURL    string   `json:"proxy_url"`
	NoProxy     []string `json:"no_proxy"`
	Username    string   `json:"username,omitempty"`
	Password    string   `json:"password,omitempty"` // write-only; sealed in the DB
	PasswordSet bool     `json:"password_set"`       // output only
	CAPEM       string   `json:"ca_pem,omitempty"`   // extra trusted CAs

	plain string // decrypted password, never serialized
}

// ValidationError maps field names to messages.
type ValidationError struct{ Fields map[string]string }

func (e *ValidationError) Error() string { return "invalid outbound settings" }

const settingKey = "outbound"

// LoadOutbound reads the settings; a missing row is the zero value (direct).
func LoadOutbound(ctx context.Context, pool *pgxpool.Pool, box *secret.Box) (Outbound, error) {
	var o Outbound
	var raw []byte
	err := pool.QueryRow(ctx, `SELECT value FROM setting WHERE key = $1`, settingKey).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return o, nil
	}
	if err != nil {
		return o, err
	}
	if err := json.Unmarshal(raw, &o); err != nil {
		return o, err
	}
	if o.plain, err = box.Open(o.Password); err != nil {
		return o, err
	}
	o.PasswordSet, o.Password = o.Password != "", ""
	return o, nil
}

// SaveOutbound validates and stores o with its audit row and returns the
// stored settings (password decrypted inside, hidden in JSON). An empty
// password keeps the stored one; an empty username clears both.
func SaveOutbound(ctx context.Context, pool *pgxpool.Pool, box *secret.Box, o Outbound, ev audit.Entry) (Outbound, error) {
	o.ProxyURL = strings.TrimSpace(o.ProxyURL)
	fields := map[string]string{}
	if o.ProxyURL != "" {
		if u, err := url.Parse(o.ProxyURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
			fields["proxy_url"] = "must be http(s)://host:port without credentials (use username/password)"
		}
	}
	if o.CAPEM != "" && !x509.NewCertPool().AppendCertsFromPEM([]byte(o.CAPEM)) {
		fields["ca_pem"] = "no PEM certificate found"
	}
	if len(fields) > 0 {
		return o, &ValidationError{Fields: fields}
	}
	cur, err := LoadOutbound(ctx, pool, box)
	if err != nil {
		return o, err
	}
	switch {
	case o.Username == "":
		o.plain = ""
	case o.Password != "":
		o.plain = o.Password
	default:
		o.plain = cur.plain
	}
	stored := o
	stored.Password, stored.PasswordSet = box.Seal(o.plain), false
	raw, _ := json.Marshal(stored)
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO setting (key, value) VALUES ($1, $2)
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`, settingKey, raw); err != nil {
			return err
		}
		view := o
		view.Password, view.PasswordSet, view.CAPEM = "", o.plain != "", ""
		ev.TargetType, ev.TargetID, ev.Details = "setting", settingKey, view
		return audit.Write(ctx, tx, ev)
	})
	o.Password, o.PasswordSet = "", o.plain != ""
	return o, err
}

// Transport builds the HTTP transport for these settings. Process proxy
// environment variables are ignored on purpose: outbound behaviour is
// configured in the product.
func (o Outbound) Transport() (*http.Transport, error) {
	roots, err := x509.SystemCertPool()
	if err != nil || roots == nil {
		roots = x509.NewCertPool()
	}
	if o.CAPEM != "" && !roots.AppendCertsFromPEM([]byte(o.CAPEM)) {
		return nil, errors.New("outbound: ca_pem holds no certificate")
	}
	t := &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		IdleConnTimeout:       90 * time.Second,
		MaxIdleConnsPerHost:   16,
		ForceAttemptHTTP2:     true,
		TLSClientConfig:       &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
	}
	if o.ProxyURL != "" {
		u, err := url.Parse(o.ProxyURL)
		if err != nil {
			return nil, err
		}
		if o.Username != "" {
			u.User = url.UserPassword(o.Username, o.plain)
		}
		cfg := httpproxy.Config{HTTPProxy: u.String(), HTTPSProxy: u.String(), NoProxy: strings.Join(o.NoProxy, ",")}
		pf := cfg.ProxyFunc()
		t.Proxy = func(r *http.Request) (*url.URL, error) { return pf(r.URL) }
	}
	return t, nil
}
