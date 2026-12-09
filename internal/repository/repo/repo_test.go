package repo_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/platform/dbtest"
	"rsg/internal/repository/repo"
	"rsg/internal/security/audit"
	"rsg/internal/security/secret"
)

var (
	ctx = context.Background()
	ev  = audit.Entry{Actor: "admin"}
)

func newStore(t *testing.T) (*repo.Store, *pgxpool.Pool) {
	t.Helper()
	pool := dbtest.Pool(t)
	if _, err := pool.Exec(ctx, `INSERT INTO blob_store (name, type, config) VALUES ('file-default', 'file', '{"path":"x"}')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO signing_key (name, kind, private, public, fingerprint) VALUES ('test-key', 'rsa', '', '', ''), ('test-pgp', 'openpgp', '', '', '')`); err != nil {
		t.Fatal(err)
	}
	box, err := secret.New("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	if err != nil {
		t.Fatal(err)
	}
	return repo.NewStore(pool, box), pool
}

func hosted(name, format string) *repo.Repository {
	return &repo.Repository{Name: name, Format: format, Type: "hosted", BlobStore: "file-default"}
}

func proxy(name, format string) *repo.Repository {
	return &repo.Repository{Name: name, Format: format, Type: "proxy", BlobStore: "file-default",
		Proxy: &repo.Proxy{URL: "https://upstream.example/" + format}}
}

func group(name, format string, members ...string) *repo.Repository {
	return &repo.Repository{Name: name, Format: format, Type: "group", Members: members}
}

// testUpstreamKey is any RSA public key, for proxies of signed formats.
var testUpstreamKey = func() string {
	k, _ := rsa.GenerateKey(rand.Reader, 1024)
	der, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
}()

// testPGPKey is an armored OpenPGP public key, for apt proxies.
var testPGPKey = func() string {
	e, _ := openpgp.NewEntity("t", "", "", &packet.Config{RSABits: 2048})
	var b bytes.Buffer
	w, _ := armor.Encode(&b, openpgp.PublicKeyType, nil)
	e.Serialize(w)
	w.Close()
	return b.String()
}()

func mustCreate(t *testing.T, s *repo.Store, r *repo.Repository) {
	t.Helper()
	if slices.Contains(repo.SignedFormats, r.Format) && r.Signing == nil {
		r.Signing = &repo.Signing{Key: "test-key"}
		up := testUpstreamKey
		if repo.KeyKind(r.Format) == "openpgp" {
			r.Signing.Key, up = "test-pgp", testPGPKey
		}
		if r.Type == "proxy" {
			r.Signing.UpstreamKeys = []string{up}
		}
	}
	if err := s.Create(ctx, r, ev); err != nil {
		t.Fatalf("create %s: %v", r.Name, err)
	}
}

func get(t *testing.T, s *repo.Store, name string) *repo.Repository {
	t.Helper()
	r, err := s.Get(ctx, name)
	if err != nil {
		t.Fatalf("get %s: %v", name, err)
	}
	return r
}

func TestCreateEveryFormat(t *testing.T) {
	s, _ := newStore(t)
	for _, f := range repo.Formats {
		var members []string
		if f != "go" {
			mustCreate(t, s, hosted(f+"-hosted", f))
			members = append(members, f+"-hosted")
		}
		mustCreate(t, s, proxy(f+"-proxy", f))
		members = append(members, f+"-proxy")
		mustCreate(t, s, group(f+"-group", f, members...))

		if f != "go" {
			h := get(t, s, f+"-hosted")
			wantVP := ""
			if f == "maven" {
				wantVP = "release"
			}
			if h.BlobStore != "file-default" || h.Status != "active" || h.Hosted == nil ||
				h.Hosted.WritePolicy != "allow_once" || h.Hosted.VersionPolicy != wantVP || h.Proxy != nil {
				t.Errorf("%s hosted: %+v %+v", f, h, h.Hosted)
			}
		}
		p := get(t, s, f+"-proxy").Proxy
		if p == nil || p.ContentTTLMinutes != 1440 || p.MetadataTTLMinutes != 30 || p.NegativeTTLMinutes != 60 || p.PasswordSet {
			t.Errorf("%s proxy: %+v", f, p)
		}
		g := get(t, s, f+"-group")
		if g.BlobStore != "" || g.BlobStoreID != 0 || !slices.Equal(g.Members, members) {
			t.Errorf("%s group: %+v", f, g)
		}
	}
	list, err := s.List(ctx)
	if err != nil || len(list) != 3*len(repo.Formats)-1 { // go has no hosted
		t.Fatalf("list: %d %v", len(list), err)
	}
	if !slices.IsSortedFunc(list, func(a, b *repo.Repository) int { return strings.Compare(a.Name, b.Name) }) {
		t.Error("list not sorted")
	}
}

func TestProxySecret(t *testing.T) {
	s, pool := newStore(t)
	const plain = "s3cr3t-upstream"
	r := proxy("up", "npm")
	r.Proxy.Username, r.Proxy.Password = "bot", plain
	mustCreate(t, s, r)

	var raw, pw string
	pool.QueryRow(ctx, `SELECT config::text, config->'proxy'->>'password' FROM repository WHERE name = 'up'`).Scan(&raw, &pw)
	if strings.Contains(raw, plain) || !strings.HasPrefix(pw, "sealed:") {
		t.Fatalf("config not sealed: %s", raw)
	}
	var details string
	pool.QueryRow(ctx, `SELECT string_agg(details::text, ' ') FROM audit_log`).Scan(&details)
	if strings.Contains(details, plain) || strings.Contains(details, pw) {
		t.Fatalf("secret in audit details: %s", details)
	}

	got := get(t, s, "up")
	if got.Proxy.Password != "" || !got.Proxy.PasswordSet || got.Proxy.Username != "bot" {
		t.Fatalf("returned proxy: %+v", got.Proxy)
	}
	if p, err := s.UpstreamPassword(got); err != nil || p != plain {
		t.Fatalf("upstream password: %q %v", p, err)
	}

	// Empty password keeps the stored one; the TTL change is visible at once.
	u := proxy("up", "npm")
	u.Proxy.Username, u.Proxy.MetadataTTLMinutes = "bot", 5
	if err := s.Update(ctx, "up", u, ev); err != nil {
		t.Fatal(err)
	}
	got = get(t, s, "up")
	if p, _ := s.UpstreamPassword(got); p != plain || !got.Proxy.PasswordSet || got.Proxy.MetadataTTLMinutes != 5 {
		t.Fatalf("after keep: %+v %q", got.Proxy, p)
	}

	// Empty username clears both.
	if err := s.Update(ctx, "up", proxy("up", "npm"), ev); err != nil {
		t.Fatal(err)
	}
	got = get(t, s, "up")
	if p, _ := s.UpstreamPassword(got); p != "" || got.Proxy.PasswordSet || got.Proxy.Username != "" {
		t.Fatalf("after clear: %+v %q", got.Proxy, p)
	}
}

func TestValidation(t *testing.T) {
	s, _ := newStore(t)
	mustCreate(t, s, hosted("mvn", "maven"))
	mustCreate(t, s, hosted("npm1", "npm"))
	mustCreate(t, s, group("g1", "maven", "mvn"))
	mustCreate(t, s, group("g2", "maven", "g1"))

	withStore := group("gs", "maven")
	withStore.BlobStore = "file-default"
	noStore := hosted("h", "maven")
	noStore.BlobStore = ""
	unknownStore := hosted("h", "maven")
	unknownStore.BlobStore = "nope"
	badURL := proxy("p", "maven")
	badURL.Proxy.URL = "ftp://x"
	npmVP := hosted("h", "npm")
	npmVP.Hosted = &repo.Hosted{VersionPolicy: "release"}
	ttl := proxy("p", "maven")
	ttl.Proxy.ContentTTLMinutes = -2

	cases := []struct {
		what   string
		update string // name to update; "" = create
		r      *repo.Repository
		field  string
	}{
		{"bad name", "", hosted("Bad Name", "maven"), "name"},
		{"unknown format", "", hosted("h", "cobol"), "format"},
		{"go hosted", "", hosted("h", "go"), "type"},
		{"group with blob store", "", withStore, "blob_store"},
		{"hosted without store", "", noStore, "blob_store"},
		{"unknown store", "", unknownStore, "blob_store"},
		{"member wrong format", "", group("g", "maven", "mvn", "npm1"), "members[1]"},
		{"member missing", "", group("g", "maven", "ghost"), "members[0]"},
		{"self member", "", group("g", "maven", "g"), "members[0]"},
		{"self member on update", "g1", group("g1", "maven", "g1"), "members[0]"},
		{"two-step cycle", "g1", group("g1", "maven", "mvn", "g2"), "members[1]"},
		{"bad proxy url", "", badURL, "proxy.url"},
		{"version_policy on npm", "", npmVP, "hosted.version_policy"},
		{"ttl -2", "", ttl, "proxy.content_ttl_minutes"},
		{"format change", "mvn", hosted("mvn", "npm"), "format"},
	}
	for _, c := range cases {
		var err error
		if c.update == "" {
			err = s.Create(ctx, c.r, ev)
		} else {
			err = s.Update(ctx, c.update, c.r, ev)
		}
		var ve *repo.ValidationError
		if !errors.As(err, &ve) || ve.Fields[c.field] == "" {
			t.Errorf("%s: want error on %s, got %v", c.what, c.field, err)
		}
	}

	// All problems at once.
	r := &repo.Repository{Name: "X", Format: "cobol", Type: "proxy", Proxy: &repo.Proxy{}}
	var ve *repo.ValidationError
	if err := s.Create(ctx, r, ev); !errors.As(err, &ve) || len(ve.Fields) != 4 {
		t.Errorf("want name, format, blob_store, proxy.url: %v", err)
	}
}

func TestConflictsAndAudit(t *testing.T) {
	s, pool := newStore(t)
	mustCreate(t, s, hosted("h", "pypi"))
	if err := s.Create(ctx, hosted("h", "pypi"), ev); !errors.Is(err, repo.ErrExists) {
		t.Fatalf("duplicate: %v", err)
	}
	mustCreate(t, s, group("g", "pypi", "h"))
	if err := s.Delete(ctx, "h", ev); !errors.Is(err, repo.ErrInUse) {
		t.Fatalf("delete member: %v", err)
	}
	mustCreate(t, s, hosted("h2", "pypi"))
	if err := s.Update(ctx, "g", group("g", "pypi", "h2", "h"), ev); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, "g", group("g", "pypi", "h"), audit.Entry{Actor: "admin", Action: "repository.members"}); err != nil {
		t.Fatal(err)
	}
	if g := get(t, s, "g"); !slices.Equal(g.Members, []string{"h"}) {
		t.Fatalf("members after update: %v", g.Members)
	}
	// Deleting the group drops its member rows, which frees h.
	if err := s.Delete(ctx, "g", ev); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, "h", ev); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, "h"); !errors.Is(err, repo.ErrNotFound) {
		t.Fatalf("get after delete: %v", err)
	}
	if err := s.Delete(ctx, "h", ev); !errors.Is(err, repo.ErrNotFound) {
		t.Fatalf("delete missing: %v", err)
	}

	rows, _ := pool.Query(ctx, `SELECT action || ':' || target_id FROM audit_log WHERE target_type = 'repository' ORDER BY id`)
	var got []string
	for rows.Next() {
		var a string
		rows.Scan(&a)
		got = append(got, a)
	}
	want := []string{"repository.create:h", "repository.create:g", "repository.create:h2", "repository.update:g",
		"repository.members:g", "repository.delete:g", "repository.delete:h"}
	if !slices.Equal(got, want) {
		t.Fatalf("audit: %v", got)
	}
}

func TestSigningSection(t *testing.T) {
	s, _ := newStore(t)
	for _, c := range []struct {
		r     *repo.Repository
		field string
	}{
		{&repo.Repository{Name: "a1", Format: "apk", Type: "hosted", BlobStore: "file-default"}, "signing.key"},
		{&repo.Repository{Name: "a2", Format: "apk", Type: "hosted", BlobStore: "file-default", Signing: &repo.Signing{Key: "missing"}}, "signing.key"},
		{&repo.Repository{Name: "a3", Format: "apk", Type: "proxy", BlobStore: "file-default", Proxy: &repo.Proxy{URL: "https://u.example/"},
			Signing: &repo.Signing{Key: "test-key"}}, "signing.upstream_keys"},
		{&repo.Repository{Name: "a4", Format: "apk", Type: "proxy", BlobStore: "file-default", Proxy: &repo.Proxy{URL: "https://u.example/"},
			Signing: &repo.Signing{Key: "test-key", UpstreamKeys: []string{"not pem"}}}, "signing.upstream_keys[0]"},
		{&repo.Repository{Name: "a5", Format: "apk", Type: "hosted", BlobStore: "file-default",
			Signing: &repo.Signing{Key: "test-key", UpstreamKeys: []string{testUpstreamKey}}}, "signing.upstream_keys"},
		{&repo.Repository{Name: "m1", Format: "maven", Type: "hosted", BlobStore: "file-default", Signing: &repo.Signing{Key: "test-key"}}, "signing"},
		{&repo.Repository{Name: "d1", Format: "apt", Type: "hosted", BlobStore: "file-default", Signing: &repo.Signing{Key: "test-key"}}, "signing.key"}, // rsa for apt
		{&repo.Repository{Name: "d2", Format: "apt", Type: "proxy", BlobStore: "file-default", Proxy: &repo.Proxy{URL: "https://u.example/"},
			Signing: &repo.Signing{Key: "test-pgp", UpstreamKeys: []string{testUpstreamKey}}}, "signing.upstream_keys[0]"}, // PEM for apt
		{&repo.Repository{Name: "d3", Format: "apt", Type: "proxy", BlobStore: "file-default", Proxy: &repo.Proxy{URL: "https://u.example/"},
			Signing: &repo.Signing{Key: "test-pgp", UpstreamKeys: []string{testPGPKey}}, Apt: &repo.Apt{}}, "apt"},
		{&repo.Repository{Name: "d4", Format: "apt", Type: "hosted", BlobStore: "file-default", Signing: &repo.Signing{Key: "test-pgp"},
			Apt: &repo.Apt{Distribution: "bad/suite", Architectures: []string{"all"}}}, "apt.architectures[0]"},
		{&repo.Repository{Name: "d5", Format: "apt", Type: "group", Signing: &repo.Signing{Key: "test-pgp"}, Apt: &repo.Apt{Distribution: "x"}}, "apt.distribution"},
		{&repo.Repository{Name: "y1", Format: "yum", Type: "proxy", BlobStore: "file-default", Proxy: &repo.Proxy{URL: "https://u.example/"},
			Signing: &repo.Signing{Key: "test-pgp", UpstreamKeys: []string{testPGPKey}, UpstreamCheck: "all"}}, "signing.upstream_check"},
		{&repo.Repository{Name: "y2", Format: "yum", Type: "hosted", BlobStore: "file-default",
			Signing: &repo.Signing{Key: "test-pgp", UpstreamCheck: "packages"}}, "signing.upstream_check"},
		{&repo.Repository{Name: "y3", Format: "yum", Type: "hosted", BlobStore: "file-default", Signing: &repo.Signing{Key: "test-key"}}, "signing.key"},
		{&repo.Repository{Name: "i1", Format: "apt", Type: "hosted", BlobStore: "file-default", Signing: &repo.Signing{Key: "test-pgp"},
			Intel: &repo.Intel{Release: "bookworm"}}, "intel.release"},
		{&repo.Repository{Name: "i2", Format: "yum", Type: "hosted", BlobStore: "file-default", Signing: &repo.Signing{Key: "test-pgp"},
			Intel: &repo.Intel{Release: "9"}}, "intel.ecosystem"},
		{&repo.Repository{Name: "i3", Format: "apk", Type: "hosted", BlobStore: "file-default", Signing: &repo.Signing{Key: "test-key"},
			Intel: &repo.Intel{Release: "3.20"}}, "intel.release"},
		{&repo.Repository{Name: "i4", Format: "npm", Type: "hosted", BlobStore: "file-default", Intel: &repo.Intel{Ecosystem: "Debian", Release: "12"}}, "intel"},
		{&repo.Repository{Name: "i5", Format: "apt", Type: "hosted", BlobStore: "file-default", Signing: &repo.Signing{Key: "test-pgp"},
			Intel: &repo.Intel{Ecosystem: "Ubuntu", Release: "24.04"}}, "intel.release"}, // OSV writes 24.04:LTS
		{&repo.Repository{Name: "i6", Format: "yum", Type: "hosted", BlobStore: "file-default", Signing: &repo.Signing{Key: "test-pgp"},
			Intel: &repo.Intel{Ecosystem: "Red Hat", Release: "9"}}, "intel.release"},
		{&repo.Repository{Name: "i7", Format: "apt", Type: "hosted", BlobStore: "file-default", Signing: &repo.Signing{Key: "test-pgp"},
			Intel: &repo.Intel{Ecosystem: "Red Hat", Release: "enterprise_linux:9"}}, "intel.ecosystem"},
	} {
		err := s.Create(ctx, c.r, ev)
		var ve *repo.ValidationError
		if !errors.As(err, &ve) || ve.Fields[c.field] == "" {
			t.Errorf("%s: want %s error, got %v", c.r.Name, c.field, err)
		}
	} // Accepted: apt defaults to Debian; Ubuntu Pro and Red Hat EUS releases as OSV names them.
	for _, c := range []struct {
		r   *repo.Repository
		eco string
	}{
		{&repo.Repository{Name: "ok1", Format: "apt", Type: "hosted", BlobStore: "file-default", Signing: &repo.Signing{Key: "test-pgp"}, Intel: &repo.Intel{Release: "12"}}, "Debian"},
		{&repo.Repository{Name: "ok2", Format: "apt", Type: "hosted", BlobStore: "file-default", Signing: &repo.Signing{Key: "test-pgp"}, Intel: &repo.Intel{Ecosystem: "Ubuntu", Release: "Pro:20.04:LTS"}}, "Ubuntu"},
		{&repo.Repository{Name: "ok3", Format: "yum", Type: "hosted", BlobStore: "file-default", Signing: &repo.Signing{Key: "test-pgp"}, Intel: &repo.Intel{Ecosystem: "Red Hat", Release: "rhel_eus:9.4"}}, "Red Hat"},
	} {
		if err := s.Create(ctx, c.r, ev); err != nil || c.r.IntelEcosystem() != c.eco {
			t.Errorf("%s: %v %q", c.r.Name, err, c.r.IntelEcosystem())
		}
	}
}
