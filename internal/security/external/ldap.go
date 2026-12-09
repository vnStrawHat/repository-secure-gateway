package external

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/go-ldap/ldap/v3"
)

// errNoUser: this provider does not know the username (try the next one).
var errNoUser = errors.New("user not found in directory")

type ldapConn struct {
	*ldap.Conn
	cfg map[string]any
}

// dial connects and binds the service account of r.
func (s *Service) dial(ctx context.Context, r row) (*ldapConn, error) {
	cfg := r.sealed
	timeout := time.Duration(num(cfg, "timeout_seconds")) * time.Second
	u, err := url.Parse(str(cfg, "url"))
	if err != nil {
		return nil, err
	}
	tc, err := s.tlsConfig(ctx, u.Hostname())
	if err != nil {
		return nil, err
	}
	conn, err := ldap.DialURL(u.String(), ldap.DialWithDialer(&net.Dialer{Timeout: timeout}), ldap.DialWithTLSConfig(tc))
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	conn.SetTimeout(timeout)
	if u.Scheme == "ldap" && boolean(cfg, "start_tls") {
		if err := conn.StartTLS(tc); err != nil {
			conn.Close()
			return nil, fmt.Errorf("start TLS: %w", err)
		}
	}
	if dn := str(cfg, "bind_dn"); dn != "" {
		pw, err := s.secretOf(r, "bind_password")
		if err == nil {
			err = conn.Bind(dn, pw)
		}
		if err != nil {
			conn.Close()
			return nil, fmt.Errorf("service bind: %w", err)
		}
	}
	return &ldapConn{conn, cfg}, nil
}

func (s *Service) tlsConfig(ctx context.Context, host string) (*tls.Config, error) {
	pool, err := x509.SystemCertPool()
	if err != nil {
		pool = x509.NewCertPool()
	}
	if s.ca != nil {
		pem, err := s.ca(ctx)
		if err != nil {
			return nil, err
		}
		pool.AppendCertsFromPEM([]byte(pem))
	}
	return &tls.Config{ServerName: host, RootCAs: pool, MinVersion: tls.VersionTLS12}, nil
}

// findUser returns the DN and email of username, or errNoUser.
func (c *ldapConn) findUser(username string) (dn, email string, err error) {
	filter := strings.ReplaceAll(str(c.cfg, "user_filter"), "{username}", ldap.EscapeFilter(username))
	attr := str(c.cfg, "email_attr")
	res, err := c.Search(ldap.NewSearchRequest(str(c.cfg, "user_base_dn"), ldap.ScopeWholeSubtree, ldap.NeverDerefAliases,
		2, 0, false, filter, []string{attr}, nil))
	if err != nil {
		return "", "", fmt.Errorf("user search: %w", err)
	}
	switch len(res.Entries) {
	case 0:
		return "", "", errNoUser
	case 1:
		return res.Entries[0].DN, res.Entries[0].GetAttributeValue(attr), nil
	}
	return "", "", fmt.Errorf("user search: %q matches more than one entry", username)
}

// groups lists the names of the groups dn belongs to.
func (c *ldapConn) groups(dn string) ([]string, error) {
	base := str(c.cfg, "group_base_dn")
	if base == "" {
		return nil, nil
	}
	filter := strings.ReplaceAll(str(c.cfg, "group_filter"), "{dn}", ldap.EscapeFilter(dn))
	attr := str(c.cfg, "group_name_attr")
	res, err := c.Search(ldap.NewSearchRequest(base, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases,
		1000, 0, false, filter, []string{attr}, nil))
	if err != nil {
		return nil, fmt.Errorf("group search: %w", err)
	}
	var out []string
	for _, e := range res.Entries {
		if v := e.GetAttributeValue(attr); v != "" {
			out = append(out, v)
		}
	}
	return out, nil
}

// identify looks a user up with the service account; with a password it
// also binds as the user (on a separate connection, so the service bind of c stays).
func (s *Service) identify(ctx context.Context, r row, username, password string, check bool) (*Identity, error) {
	c, err := s.dial(ctx, r)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	dn, email, err := c.findUser(username)
	if err != nil {
		return nil, err
	}
	if check {
		if password == "" {
			return nil, errBadPassword
		}
		u, err := s.dial(ctx, row{id: r.id, Provider: r.Provider, sealed: withoutBind(r.sealed)})
		if err != nil {
			return nil, err
		}
		err = u.Bind(dn, password)
		u.Close()
		if ldap.IsErrorWithCode(err, ldap.LDAPResultInvalidCredentials) {
			return nil, errBadPassword
		}
		if err != nil {
			return nil, fmt.Errorf("user bind: %w", err)
		}
	}
	groups, err := c.groups(dn)
	if err != nil {
		return nil, err
	}
	return &Identity{Username: username, Email: email, ExternalID: dn, Groups: groups}, nil
}

var errBadPassword = errors.New("wrong password")

func withoutBind(cfg map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range cfg {
		out[k] = v
	}
	out["bind_dn"] = ""
	return out
}
