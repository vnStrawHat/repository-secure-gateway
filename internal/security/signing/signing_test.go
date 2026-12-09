package signing_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"strings"
	"testing"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/platform/dbtest"
	"rsg/internal/security/audit"
	"rsg/internal/security/secret"
	"rsg/internal/security/signing"
)

func TestKeys(t *testing.T) {
	pool := dbtest.Pool(t)
	box, _ := secret.New("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	s := signing.New(pool, box)
	ctx, ev := context.Background(), audit.Entry{Actor: "t"}

	rk, _ := rsa.GenerateKey(rand.Reader, 2048)
	der, _ := x509.MarshalPKCS8PrivateKey(rk)
	imported := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	if err := s.Create(ctx, signing.NewKey{Name: "imported", PrivatePEM: imported}, ev); err != nil {
		t.Fatal(err)
	}
	small, _ := rsa.GenerateKey(rand.Reader, 1024)
	for _, bad := range []signing.NewKey{
		{Name: "Bad Name"},
		{Name: "x", Kind: "dsa"},
		{Name: "x", PrivatePEM: "garbage"},
		{Name: "x", PrivatePEM: string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(small)}))},
	} {
		var ve *signing.ValidationError
		if err := s.Create(ctx, bad, ev); !errors.As(err, &ve) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	if err := s.Create(ctx, signing.NewKey{Name: "imported", PrivatePEM: imported}, ev); err != signing.ErrExists {
		t.Fatalf("duplicate: %v", err)
	}
	k, err := s.Get(ctx, "imported")
	if err != nil || k.Kind != "rsa" || !strings.Contains(k.PublicPEM, "BEGIN PUBLIC KEY") || len(k.Fingerprint) != 64 {
		t.Fatalf("get: %+v %v", k, err)
	}
	if b, _ := json.Marshal(k); strings.Contains(string(b), "PRIVATE") {
		t.Fatal("private part returned")
	}
	if n := countWhere(t, pool, `SELECT count(*) FROM signing_key WHERE private LIKE '%PRIVATE KEY%'`); n != 0 {
		t.Fatal("private key stored in clear")
	}
	priv, err := s.Private(ctx, "imported")
	if err != nil || priv.RSA.N.Cmp(rk.N) != 0 {
		t.Fatalf("private: %v", err)
	}

	pool.Exec(ctx, `INSERT INTO blob_store (name, type, config) VALUES ('x', 'file', '{}') ON CONFLICT DO NOTHING`)
	pool.Exec(ctx, `INSERT INTO repository (name, format, type, status, config) VALUES ('apk-a', 'apk', 'group', 'active', '{"signing":{"key":"imported"}}')`)
	var inUse *signing.InUseError
	if err := s.Delete(ctx, "imported", ev); !errors.As(err, &inUse) || inUse.Repositories[0] != "apk-a" {
		t.Fatalf("delete in use: %v", err)
	}
	pool.Exec(ctx, `DELETE FROM repository WHERE name = 'apk-a'`)
	if err := s.Delete(ctx, "imported", ev); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Private(ctx, "imported"); err != signing.ErrNotFound {
		t.Fatalf("after delete: %v", err)
	}
}

func countWhere(t *testing.T, pool *pgxpool.Pool, q string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), q).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestOpenPGPKeys(t *testing.T) {
	pool := dbtest.Pool(t)
	box, _ := secret.New("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	s := signing.New(pool, box)
	ctx, ev := context.Background(), audit.Entry{Actor: "t"}

	if err := s.Create(ctx, signing.NewKey{Name: "apt-gen", Kind: "openpgp"}, ev); err != nil {
		t.Fatal(err)
	}
	k, err := s.Get(ctx, "apt-gen")
	if err != nil || k.Kind != "openpgp" || !strings.Contains(k.PublicPEM, "BEGIN PGP PUBLIC KEY BLOCK") || len(k.Fingerprint) != 40 {
		t.Fatalf("generated: %+v %v", k, err)
	}
	p, err := s.Private(ctx, "apt-gen")
	if err != nil || p.PGP == nil || p.RSA != nil || p.Public != k.PublicPEM {
		t.Fatalf("private: %+v %v", p, err)
	}

	e, _ := openpgp.NewEntity("imported", "", "", &packet.Config{RSABits: 2048})
	armored := func(encrypt bool) string {
		if encrypt {
			e.PrivateKey.Encrypt([]byte("pw"))
		}
		var b bytes.Buffer
		w, _ := armor.Encode(&b, openpgp.PrivateKeyType, nil)
		e.SerializePrivateWithoutSigning(w, nil)
		w.Close()
		return b.String()
	}
	plain := armored(false)
	if err := s.Create(ctx, signing.NewKey{Name: "apt-imp", Kind: "openpgp", PrivatePEM: plain}, ev); err != nil {
		t.Fatal(err)
	}
	if k, _ := s.Get(ctx, "apt-imp"); k.Fingerprint != signing.PGPFingerprint(e) {
		t.Fatalf("fingerprint %s", k.Fingerprint)
	}
	var pub bytes.Buffer
	w, _ := armor.Encode(&pub, openpgp.PublicKeyType, nil)
	e.Serialize(w)
	w.Close()
	for _, bad := range []string{pub.String(), "nope", armored(true)} {
		var ve *signing.ValidationError
		if err := s.Create(ctx, signing.NewKey{Name: "x", Kind: "openpgp", PrivatePEM: bad}, ev); !errors.As(err, &ve) {
			t.Errorf("bad import %.40q accepted: %v", bad, err)
		}
	}
}
