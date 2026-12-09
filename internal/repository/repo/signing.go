package repo

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/jackc/pgx/v5"

	"rsg/internal/supplychain/intel"
)

// checkSigning validates the signing section (spec 041): required for signed
// formats, with an existing key; upstream keys on proxies only.
func checkSigning(ctx context.Context, tx pgx.Tx, r *Repository, fields map[string]string) error {
	if !slices.Contains(SignedFormats, r.Format) {
		if r.Signing != nil {
			fields["signing"] = "only for " + strings.Join(SignedFormats, ", ") + " repositories"
		}
		return nil
	}
	s := r.Signing
	if s == nil || s.Key == "" {
		fields["signing.key"] = "required: the key that signs this repository's indexes"
		return nil
	}
	var kind string
	err := tx.QueryRow(ctx, `SELECT kind FROM signing_key WHERE name = $1`, s.Key).Scan(&kind)
	if errors.Is(err, pgx.ErrNoRows) {
		fields["signing.key"] = "no such signing key"
	} else if err != nil {
		return err
	} else if kind != keyKinds[r.Format] {
		fields["signing.key"] = r.Format + " repositories need a " + keyKinds[r.Format] + " key"
	}
	var keys []string
	for _, k := range s.UpstreamKeys {
		if k = strings.TrimSpace(k); k != "" {
			keys = append(keys, k)
		}
	}
	s.UpstreamKeys = keys
	switch {
	case r.Type != "proxy" && len(keys) > 0:
		fields["signing.upstream_keys"] = "only for proxy repositories"
	case r.Type == "proxy" && (len(keys) == 0 || len(keys) > 10):
		fields["signing.upstream_keys"] = "1 to 10 public keys the upstream index is signed with"
	}
	switch {
	case r.Format != "yum" || r.Type != "proxy":
		if s.UpstreamCheck != "" {
			fields["signing.upstream_check"] = "only for yum proxy repositories"
		}
	case s.UpstreamCheck == "":
		s.UpstreamCheck = "repodata"
	case s.UpstreamCheck != "repodata" && s.UpstreamCheck != "packages":
		fields["signing.upstream_check"] = "repodata (the signed repomd.xml) or packages (each package's signature)"
	}
	for i, k := range keys {
		parse := func(k string) error { _, err := ParsePublicKey(k); return err }
		if keyKinds[r.Format] == "openpgp" {
			parse = func(k string) error { _, err := ParsePGPKeys(k); return err }
		}
		if err := parse(k); err != nil {
			fields[fmt.Sprintf("signing.upstream_keys[%d]", i)] = err.Error()
		}
	}
	return nil
}

// ParsePublicKey reads an RSA public key PEM (PKIX or PKCS#1).
func ParsePublicKey(p string) (*rsa.PublicKey, error) {
	b, _ := pem.Decode([]byte(p))
	if b == nil {
		return nil, errors.New("no PEM block")
	}
	if k, err := x509.ParsePKCS1PublicKey(b.Bytes); err == nil {
		return k, nil
	}
	k, err := x509.ParsePKIXPublicKey(b.Bytes)
	if err != nil {
		return nil, errors.New("not a public key")
	}
	rk, ok := k.(*rsa.PublicKey)
	if !ok {
		return nil, errors.New("not an RSA key")
	}
	return rk, nil
}

// ParsePGPKeys reads an armored OpenPGP public key or keyring.
func ParsePGPKeys(text string) (openpgp.EntityList, error) {
	es, err := openpgp.ReadArmoredKeyRing(strings.NewReader(text))
	if err != nil || len(es) == 0 {
		return nil, errors.New("not an armored OpenPGP public key (gpg --export --armor)")
	}
	return es, nil
}

// intelEcosystems are the ecosystems each format's repositories may name; the first is the default.
var intelEcosystems = map[string][]string{"apk": {"Alpine"}, "apt": {"Debian", "Ubuntu"}, "yum": {"AlmaLinux", "Rocky Linux", "Red Hat"}}

// checkIntel validates the intel section (spec 044): OS formats, hosted and proxy.
func checkIntel(r *Repository, fields map[string]string) {
	ecos := intelEcosystems[r.Format]
	if r.Intel == nil {
		return
	}
	if len(ecos) == 0 || r.Type == "group" {
		fields["intel"] = "only for apk, apt and yum hosted and proxy repositories"
		return
	}
	in := r.Intel
	in.Ecosystem, in.Release = strings.TrimSpace(in.Ecosystem), strings.TrimSpace(in.Release)
	if in.Ecosystem == "" && r.Format != "yum" { // apk and apt default to their first ecosystem
		in.Ecosystem = ecos[0]
	}
	if !slices.Contains(ecos, in.Ecosystem) {
		fields["intel.ecosystem"] = "one of " + strings.Join(ecos, ", ")
		return
	}
	if !intel.ValidRelease(in.Ecosystem, in.Release) {
		fields["intel.release"] = map[string]string{"Alpine": "the Alpine release as v3.20 (or edge)", "Debian": "the Debian version number, such as 12",
			"AlmaLinux": "the major version, such as 9", "Rocky Linux": "the major version, such as 9",
			"Ubuntu": "the release as OSV names it: 24.04:LTS, Pro:20.04:LTS or 25.10", "Red Hat": "the product and version, such as enterprise_linux:9 or rhel_eus:9.4"}[in.Ecosystem]
	}
}

var suiteRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
var debArchRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// checkApt validates the apt section (spec 042): hosted and group only.
func checkApt(r *Repository, fields map[string]string) {
	if r.Format != "apt" || r.Type == "proxy" {
		if r.Apt != nil {
			fields["apt"] = "only for apt hosted and group repositories"
		}
		return
	}
	if r.Apt == nil {
		r.Apt = &Apt{}
	}
	a := r.Apt
	switch {
	case r.Type == "hosted" && a.Distribution == "":
		a.Distribution = "stable"
	case r.Type == "group" && a.Distribution != "":
		fields["apt.distribution"] = "groups serve their members' distributions"
	}
	if a.Distribution != "" && !suiteRE.MatchString(a.Distribution) {
		fields["apt.distribution"] = "letters, digits, . _ -; at most 64"
	}
	if len(a.Architectures) == 0 {
		a.Architectures = []string{"amd64"}
	}
	if len(a.Architectures) > 8 {
		fields["apt.architectures"] = "at most 8"
	}
	for i, x := range a.Architectures {
		if !debArchRE.MatchString(x) || x == "all" {
			fields[fmt.Sprintf("apt.architectures[%d]", i)] = "an architecture name such as amd64 (all is implied)"
		}
	}
}
