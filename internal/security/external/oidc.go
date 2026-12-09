package external

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

const flowTTL = 10 * time.Minute

// flow is the sealed browser state between start and callback (cookie).
type flow struct {
	Provider, State, Nonce, Verifier, Return string
	Expires                                  int64
}

// Method is a browser sign-in choice for the sign-in page.
type Method struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	DisplayName string `json:"display_name"`
	Start       string `json:"start"`
}

// Methods lists the enabled browser sign-in providers in order.
func (s *Service) Methods(ctx context.Context) ([]Method, error) {
	rows, err := s.load(ctx, nil, "WHERE p.enabled AND p.type IN ('oidc', 'saml')")
	out := []Method{}
	for _, r := range rows {
		name := str(r.sealed, "display_name")
		if name == "" {
			name = r.Name
		}
		out = append(out, Method{Name: r.Name, Type: r.Type, DisplayName: name, Start: "/api/v1/auth/" + r.Type + "/" + r.Name + "/start"})
	}
	return out, err
}

func (s *Service) oidcSetup(ctx context.Context, name, redirect string) (context.Context, row, *oidc.Provider, *oauth2.Config, error) {
	rows, err := s.load(ctx, nil, "WHERE p.enabled AND p.type = 'oidc' AND p.name = $1", name)
	if err != nil {
		return ctx, row{}, nil, nil, err
	}
	if len(rows) == 0 {
		return ctx, row{}, nil, nil, rejected(ErrNotFound)
	}
	r := rows[0]
	client := http.DefaultClient
	if s.client != nil {
		if client, err = s.client(); err != nil {
			return ctx, r, nil, nil, err
		}
	}
	ctx = oidc.ClientContext(ctx, client)
	p, err := oidc.NewProvider(ctx, str(r.sealed, "issuer"))
	if err != nil {
		return ctx, r, nil, nil, fmt.Errorf("discovery: %w", err)
	}
	secret, err := s.secretOf(r, "client_secret")
	if err != nil {
		return ctx, r, nil, nil, err
	}
	scopes := strings.Fields(str(r.sealed, "scopes"))
	if !slices.Contains(scopes, oidc.ScopeOpenID) {
		scopes = append([]string{oidc.ScopeOpenID}, scopes...)
	}
	return ctx, r, p, &oauth2.Config{ClientID: str(r.sealed, "client_id"), ClientSecret: secret,
		Endpoint: p.Endpoint(), RedirectURL: redirect, Scopes: scopes}, nil
}

// OIDCStart returns the issuer URL to redirect to and the sealed flow cookie value.
func (s *Service) OIDCStart(ctx context.Context, name, redirect, ret string) (string, string, error) {
	_, _, _, conf, err := s.oidcSetup(ctx, name, redirect)
	if err != nil {
		return "", "", err
	}
	f := flow{Provider: name, State: random(), Nonce: random(), Verifier: oauth2.GenerateVerifier(), Return: localPath(ret),
		Expires: time.Now().Add(flowTTL).Unix()}
	raw, _ := json.Marshal(f)
	u := conf.AuthCodeURL(f.State, oidc.Nonce(f.Nonce), oauth2.S256ChallengeOption(f.Verifier))
	return u, s.box.Seal(string(raw)), nil
}

// OIDCCallback checks the flow, verifies the ID token and provisions the
// user. It returns the user id, username and the local path to return to.
func (s *Service) OIDCCallback(ctx context.Context, name, redirect, cookie, state, code string) (int64, string, string, error) {
	var f flow
	plain, err := s.box.Open(cookie)
	if err != nil || json.Unmarshal([]byte(plain), &f) != nil || f.Provider != name || time.Now().Unix() > f.Expires {
		return 0, "", "", rejected(errors.New("sign-in expired; start again"))
	}
	if state == "" || state != f.State {
		return 0, "", "", rejected(errors.New("state mismatch; start again"))
	}
	ctx, r, p, conf, err := s.oidcSetup(ctx, name, redirect)
	if err != nil {
		return 0, "", "", err
	}
	tok, err := conf.Exchange(ctx, code, oauth2.VerifierOption(f.Verifier))
	if err != nil {
		return 0, "", "", rejected(fmt.Errorf("code exchange: %w", err))
	}
	raw, _ := tok.Extra("id_token").(string)
	if raw == "" {
		return 0, "", "", rejected(errors.New("no ID token"))
	}
	idt, err := p.Verifier(&oidc.Config{ClientID: conf.ClientID}).Verify(ctx, raw)
	if err != nil {
		return 0, "", "", rejected(fmt.Errorf("ID token: %w", err))
	}
	if idt.Nonce != f.Nonce {
		return 0, "", "", rejected(errors.New("ID token: nonce mismatch"))
	}
	var claims map[string]any
	if err := idt.Claims(&claims); err != nil {
		return 0, "", "", rejected(err)
	}
	user, _ := claims[str(r.sealed, "username_claim")].(string)
	email, _ := claims[str(r.sealed, "email_claim")].(string)
	id := Identity{Username: user, Email: email, ExternalID: idt.Subject, Groups: stringsOf(claims[str(r.sealed, "groups_claim")])}
	uid, err := s.provision(ctx, r, id, true)
	if errors.Is(err, ErrConflict) || errors.Is(err, ErrBadName) || errors.Is(err, ErrDisabled) {
		return 0, user, "", rejected(err)
	}
	return uid, strings.ToLower(user), f.Return, err
}

func stringsOf(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []any:
		var out []string
		for _, e := range x {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// localPath keeps return targets on this site: "/x" but not "//host" or "/\host".
func localPath(p string) string {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.HasPrefix(p, "/\\") {
		return "/"
	}
	return p
}

func random() string {
	b := make([]byte, 24)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
