package external

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	saml2 "github.com/russellhaering/gosaml2"
	samltypes "github.com/russellhaering/gosaml2/types"
	dsig "github.com/russellhaering/goxmldsig"
)

// pending is an AuthnRequest waiting for its response (single use).
type pending struct {
	provider, requestID, ret string
	expires                  time.Time
}

// ponytail: pending requests in memory (one replica, 002); a restart drops sign-ins in progress.
type pendingStore struct {
	mu sync.Mutex
	m  map[string]pending
}

func (p *pendingStore) put(key string, v pending) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.m == nil {
		p.m = map[string]pending{}
	}
	now := time.Now()
	for k, x := range p.m {
		if now.After(x.expires) {
			delete(p.m, k)
		}
	}
	p.m[key] = v
}

func (p *pendingStore) take(key string) (pending, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	v, ok := p.m[key]
	delete(p.m, key)
	return v, ok && time.Now().Before(v.expires)
}

// idpMeta is what the gateway needs from IdP metadata.
type idpMeta struct {
	entityID, ssoURL string
	certs            []*x509.Certificate
}

func parseIdPMetadata(raw string) (*idpMeta, error) {
	var ed samltypes.EntityDescriptor
	if err := xml.Unmarshal([]byte(raw), &ed); err != nil {
		return nil, fmt.Errorf("not SAML metadata: %w", err)
	}
	if ed.EntityID == "" || ed.IDPSSODescriptor == nil {
		return nil, errors.New("no IdP entity ID or IDPSSODescriptor")
	}
	m := &idpMeta{entityID: ed.EntityID}
	for _, s := range ed.IDPSSODescriptor.SingleSignOnServices {
		if s.Binding == saml2.BindingHttpRedirect {
			m.ssoURL = s.Location
		}
	}
	if m.ssoURL == "" {
		return nil, errors.New("no HTTP-Redirect SingleSignOnService")
	}
	for _, kd := range ed.IDPSSODescriptor.KeyDescriptors {
		if kd.Use != "" && kd.Use != "signing" {
			continue
		}
		for _, c := range kd.KeyInfo.X509Data.X509Certificates {
			der, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(c.Data), ""))
			if err != nil {
				return nil, fmt.Errorf("signing certificate: %w", err)
			}
			cert, err := x509.ParseCertificate(der)
			if err != nil {
				return nil, fmt.Errorf("signing certificate: %w", err)
			}
			m.certs = append(m.certs, cert)
		}
	}
	if len(m.certs) == 0 {
		return nil, errors.New("no signing certificate")
	}
	return m, nil
}

// samlSP builds the service provider of an enabled SAML provider; base is the gateway URL.
func (s *Service) samlSP(ctx context.Context, name, base string) (row, *saml2.SAMLServiceProvider, error) {
	rows, err := s.load(ctx, nil, "WHERE p.enabled AND p.type = 'saml' AND p.name = $1", name)
	if err != nil {
		return row{}, nil, err
	}
	if len(rows) == 0 {
		return row{}, nil, rejected(ErrNotFound)
	}
	r := rows[0]
	m, err := parseIdPMetadata(str(r.sealed, "idp_metadata"))
	if err != nil {
		return r, nil, err
	}
	prefix := base + "/api/v1/auth/saml/" + r.Name
	entity := str(r.sealed, "sp_entity_id")
	if entity == "" {
		entity = prefix + "/metadata"
	}
	return r, &saml2.SAMLServiceProvider{
		IdentityProviderSSOURL:      m.ssoURL,
		IdentityProviderIssuer:      m.entityID,
		ServiceProviderIssuer:       entity,
		AssertionConsumerServiceURL: prefix + "/acs",
		AudienceURI:                 entity,
		IDPCertificateStore:         &dsig.MemoryX509CertificateStore{Roots: m.certs},
		AllowMissingAttributes:      true,
	}, nil
}

// SAMLStart returns the IdP URL carrying a fresh AuthnRequest.
func (s *Service) SAMLStart(ctx context.Context, name, base, ret string) (string, error) {
	_, sp, err := s.samlSP(ctx, name, base)
	if err != nil {
		return "", err
	}
	doc, err := sp.BuildAuthRequestDocumentNoSig()
	if err != nil {
		return "", err
	}
	key := random()
	s.pending.put(key, pending{provider: name, requestID: doc.Root().SelectAttrValue("ID", ""), ret: localPath(ret),
		expires: time.Now().Add(flowTTL)})
	return sp.BuildAuthURLRedirect(key, doc)
}

// SAMLMetadata returns the SP metadata XML.
func (s *Service) SAMLMetadata(ctx context.Context, name, base string) ([]byte, error) {
	_, sp, err := s.samlSP(ctx, name, base)
	if err != nil {
		return nil, err
	}
	// No SP key: requests are unsigned and assertions unencrypted, so no KeyDescriptor.
	md := samltypes.EntityDescriptor{EntityID: sp.ServiceProviderIssuer, SPSSODescriptor: &samltypes.SPSSODescriptor{
		WantAssertionsSigned: true, ProtocolSupportEnumeration: "urn:oasis:names:tc:SAML:2.0:protocol",
		AssertionConsumerServices: []samltypes.IndexedEndpoint{{Binding: saml2.BindingHttpPost, Location: sp.AssertionConsumerServiceURL, Index: 1}},
	}}
	out, err := xml.MarshalIndent(md, "", "  ")
	return append([]byte(xml.Header), out...), err
}

// SAMLACS validates a posted response and provisions the user. It returns
// the user id, username and the local path to return to.
func (s *Service) SAMLACS(ctx context.Context, name, base, relayState, encoded string) (int64, string, string, error) {
	p, ok := s.pending.take(relayState)
	if !ok || p.provider != name {
		return 0, "", "", rejected(errors.New("sign-in expired or already used; start again"))
	}
	r, sp, err := s.samlSP(ctx, name, base)
	if err != nil {
		return 0, "", "", err
	}
	resp, err := sp.ValidateEncodedResponse(encoded)
	if err != nil {
		return 0, "", "", rejected(fmt.Errorf("response: %w", err))
	}
	if resp.InResponseTo != p.requestID || len(resp.Assertions) == 0 {
		return 0, "", "", rejected(errors.New("response does not answer this sign-in"))
	}
	a := resp.Assertions[0]
	warn, err := sp.VerifyAssertionConditions(&a)
	if err != nil {
		return 0, "", "", rejected(fmt.Errorf("assertion: %w", err))
	}
	if warn.InvalidTime {
		return 0, "", "", rejected(errors.New("assertion expired or not yet valid"))
	}
	if warn.NotInAudience {
		return 0, "", "", rejected(errors.New("assertion is for another audience"))
	}
	if a.Subject == nil || a.Subject.NameID == nil || a.Subject.NameID.Value == "" {
		return 0, "", "", rejected(errors.New("assertion has no NameID"))
	}
	if a.Subject.SubjectConfirmation != nil && a.Subject.SubjectConfirmation.SubjectConfirmationData != nil &&
		a.Subject.SubjectConfirmation.SubjectConfirmationData.InResponseTo != p.requestID {
		return 0, "", "", rejected(errors.New("assertion does not answer this sign-in"))
	}
	values := map[string][]string{}
	if a.AttributeStatement != nil {
		for _, at := range a.AttributeStatement.Attributes {
			for _, v := range at.Values {
				values[at.Name] = append(values[at.Name], v.Value)
			}
		}
	}
	first := func(k string) string {
		if v := values[k]; len(v) > 0 {
			return v[0]
		}
		return ""
	}
	user := a.Subject.NameID.Value
	if k := str(r.sealed, "username_attr"); k != "" {
		user = first(k)
	}
	id := Identity{Username: user, Email: first(str(r.sealed, "email_attr")), ExternalID: a.Subject.NameID.Value,
		Groups: values[str(r.sealed, "groups_attr")]}
	uid, err := s.provision(ctx, r, id, true)
	if errors.Is(err, ErrConflict) || errors.Is(err, ErrBadName) || errors.Is(err, ErrDisabled) {
		return 0, user, "", rejected(err)
	}
	return uid, strings.ToLower(user), p.ret, err
}
