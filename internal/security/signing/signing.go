// Package signing keeps the gateway's index signing keys: RSA for apk (spec
// 041), OpenPGP for apt (042). The private part is sealed with the server
// key; the public part is for clients.
package signing

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ProtonMail/go-crypto/openpgp"

	"rsg/internal/security/audit"
	"rsg/internal/security/secret"
)

var (
	ErrNotFound = errors.New("signing key not found")
	ErrExists   = errors.New("a signing key with this name exists")
)

// ValidationError maps JSON fields to messages.
type ValidationError struct{ Fields map[string]string }

func (e *ValidationError) Error() string { return "invalid signing key" }

// InUseError names the repositories that use a key.
type InUseError struct{ Repositories []string }

func (e *InUseError) Error() string {
	return "the key signs " + strings.Join(e.Repositories, ", ") + "; change those repositories first"
}

// Key is a signing key as shown: never the private part.
type Key struct {
	Name         string    `json:"name"`
	Kind         string    `json:"kind"` // rsa | openpgp
	Fingerprint  string    `json:"fingerprint"`
	PublicPEM    string    `json:"public_pem"`
	CreatedAt    time.Time `json:"created_at"`
	Repositories []string  `json:"repositories"`
}

// NewKey is a create request; PrivatePEM empty generates a key.
type NewKey struct {
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	PrivatePEM string `json:"private_pem,omitempty"`
}

type Store struct {
	pool *pgxpool.Pool
	box  *secret.Box

	mu   sync.Mutex
	keys map[string]*Private // keys are immutable: cached until deleted
}

// Private is a key ready to sign: RSA set for kind rsa, PGP for openpgp.
type Private struct {
	Kind        string
	RSA         *rsa.PrivateKey
	PGP         *openpgp.Entity
	Public      string // PEM (rsa) or armored public key (openpgp)
	Fingerprint string
}

func New(pool *pgxpool.Pool, box *secret.Box) *Store {
	return &Store{pool: pool, box: box, keys: map[string]*Private{}}
}

const keyQuery = `SELECT k.name, k.kind, k.fingerprint, k.public, k.created_at,
	coalesce((SELECT array_agg(r.name ORDER BY r.name) FROM repository r WHERE r.config->'signing'->>'key' = k.name), '{}')
FROM signing_key k `

func scan(row pgx.CollectableRow) (Key, error) {
	var k Key
	return k, row.Scan(&k.Name, &k.Kind, &k.Fingerprint, &k.PublicPEM, &k.CreatedAt, &k.Repositories)
}

func (s *Store) List(ctx context.Context) ([]Key, error) {
	rows, _ := s.pool.Query(ctx, keyQuery+`ORDER BY k.name`)
	return pgx.CollectRows(rows, scan)
}

func (s *Store) Get(ctx context.Context, name string) (Key, error) {
	rows, _ := s.pool.Query(ctx, keyQuery+`WHERE k.name = $1`, name)
	k, err := pgx.CollectExactlyOneRow(rows, scan)
	if errors.Is(err, pgx.ErrNoRows) {
		return k, ErrNotFound
	}
	return k, err
}

var nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// parsePrivate reads a PKCS#1 or PKCS#8 RSA private key PEM.
func parsePrivate(p string) (*rsa.PrivateKey, error) {
	b, _ := pem.Decode([]byte(p))
	if b == nil {
		return nil, errors.New("no PEM block")
	}
	if k, err := x509.ParsePKCS1PrivateKey(b.Bytes); err == nil {
		return k, nil
	}
	k, err := x509.ParsePKCS8PrivateKey(b.Bytes)
	if err != nil {
		return nil, errors.New("not a PKCS#1 or PKCS#8 private key")
	}
	rk, ok := k.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("not an RSA key")
	}
	return rk, nil
}

// PublicPEM is the PKIX PEM of k's public part, as apk expects in /etc/apk/keys.
func PublicPEM(k *rsa.PublicKey) (string, string) {
	der, _ := x509.MarshalPKIXPublicKey(k)
	sum := sha256.Sum256(der)
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})), hex.EncodeToString(sum[:])
}

func (s *Store) Create(ctx context.Context, in NewKey, ev audit.Entry) error {
	f := map[string]string{}
	if !nameRE.MatchString(in.Name) {
		f["name"] = "lowercase letters, digits, . _ -; at most 64"
	}
	if in.Kind == "" {
		in.Kind = "rsa"
	}
	var priv []byte
	var pub, fp string
	switch in.Kind {
	case "rsa":
		var key *rsa.PrivateKey
		var err error
		if strings.TrimSpace(in.PrivatePEM) == "" {
			if len(f) == 0 {
				if key, err = rsa.GenerateKey(rand.Reader, 4096); err != nil {
					return err
				}
			}
		} else if key, err = parsePrivate(in.PrivatePEM); err != nil {
			f["private_pem"] = err.Error()
		} else if key.N.BitLen() < 2048 {
			f["private_pem"] = "at least 2048 bits"
		}
		if key != nil && len(f) == 0 {
			priv = pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
			pub, fp = PublicPEM(&key.PublicKey)
		}
	case "openpgp":
		var e *openpgp.Entity
		var err error
		if strings.TrimSpace(in.PrivatePEM) == "" {
			if len(f) == 0 {
				if e, err = generatePGP(in.Name); err != nil {
					return err
				}
			}
		} else if e, err = parsePGP(in.PrivatePEM); err != nil {
			f["private_pem"] = err.Error()
		}
		if e != nil && len(f) == 0 {
			if priv, pub, err = armorPGP(e); err != nil {
				return err
			}
			fp = PGPFingerprint(e)
		}
	default:
		f["kind"] = "rsa or openpgp"
	}
	if len(f) > 0 {
		return &ValidationError{Fields: f}
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO signing_key (name, kind, private, public, fingerprint) VALUES ($1, $2, $3, $4, $5)`,
			in.Name, in.Kind, s.box.Seal(string(priv)), pub, fp)
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23505" {
			return ErrExists
		}
		if err != nil {
			return err
		}
		ev.Action, ev.TargetType, ev.TargetID = "signing_key.create", "signing_key", in.Name
		ev.Details = map[string]any{"kind": in.Kind, "fingerprint": fp, "imported": in.PrivatePEM != ""}
		return audit.Write(ctx, tx, ev)
	})
}

func (s *Store) Delete(ctx context.Context, name string, ev audit.Entry) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var used []string
		if err := tx.QueryRow(ctx, `SELECT coalesce(array_agg(name ORDER BY name), '{}') FROM repository WHERE config->'signing'->>'key' = $1`,
			name).Scan(&used); err != nil {
			return err
		}
		if len(used) > 0 {
			return &InUseError{Repositories: used}
		}
		tag, err := tx.Exec(ctx, `DELETE FROM signing_key WHERE name = $1`, name)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		ev.Action, ev.TargetType, ev.TargetID = "signing_key.delete", "signing_key", name
		return audit.Write(ctx, tx, ev)
	})
	if err == nil {
		s.mu.Lock()
		delete(s.keys, name)
		s.mu.Unlock()
	}
	return err
}

// Private returns a key's private part for signing.
func (s *Store) Private(ctx context.Context, name string) (*Private, error) {
	s.mu.Lock()
	k := s.keys[name]
	s.mu.Unlock()
	if k != nil {
		return k, nil
	}
	var sealed string
	k = &Private{}
	err := s.pool.QueryRow(ctx, `SELECT kind, private, public, fingerprint FROM signing_key WHERE name = $1`, name).
		Scan(&k.Kind, &sealed, &k.Public, &k.Fingerprint)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p, err := s.box.Open(sealed)
	if err != nil {
		return nil, err
	}
	if k.Kind == "openpgp" {
		k.PGP, err = parsePGP(p)
	} else {
		k.RSA, err = parsePrivate(p)
	}
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.keys[name] = k
	s.mu.Unlock()
	return k, nil
}
