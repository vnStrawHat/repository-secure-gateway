package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"rsg/internal/security/authz"
	"rsg/internal/security/external"
)

func sha(s string) []byte { h := sha256.Sum256([]byte(s)); return h[:] }

// principal loads the privileges of a cached or fresh user entry.
func (s *Service) principal(ctx context.Context, e entry) (*Principal, error) {
	privs, err := s.authz.ForUser(ctx, e.userID, e.gen)
	if err != nil {
		return nil, err
	}
	return &Principal{UserID: e.userID, Username: e.username, Privs: privs}, nil
}

// byToken authenticates a user token.
func (s *Service) byToken(ctx context.Context, tok string) (*Principal, error) {
	gen := s.gen.Load() // before the DB read, see spec 008 "Generation"
	h := sha(tok)
	key := "t:" + hex.EncodeToString(h)
	if e, ok := s.cacheGet(key, gen); ok {
		return s.principal(ctx, e)
	}
	var e entry
	var tokenID int64
	var expires *time.Time
	err := s.pool.QueryRow(ctx, `SELECT t.id, u.id, u.username, t.expires_at FROM user_token t
		JOIN users u ON u.id = t.user_id
		WHERE t.token_hash = $1 AND u.status = 'active' AND (t.expires_at IS NULL OR t.expires_at > now())`, h).
		Scan(&tokenID, &e.userID, &e.username, &expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errBadCredentials
	}
	if err != nil {
		return nil, err
	}
	if _, err := s.pool.Exec(ctx, `UPDATE user_token SET last_used_at = now() WHERE id = $1`, tokenID); err != nil {
		return nil, err
	}
	e.gen, e.until = gen, until(tokenTTL, expires)
	s.cachePut(key, e)
	return s.principal(ctx, e)
}

// byPassword authenticates a local user's password.
func (s *Service) byPassword(ctx context.Context, username, pw string) (*Principal, error) {
	gen := s.gen.Load()
	username = strings.ToLower(username)
	m := hmac.New(sha256.New, s.hmacKey)
	m.Write([]byte(username + "\x00" + pw))
	key := "p:" + hex.EncodeToString(m.Sum(nil))
	if e, ok := s.cacheGet(key, gen); ok {
		return s.principal(ctx, e)
	}
	e := entry{username: username}
	var hash *string
	source := ""
	err := s.pool.QueryRow(ctx, `SELECT id, password_hash, source FROM users
		WHERE username = $1 AND status = 'active'`, username).Scan(&e.userID, &hash, &source)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if source != "local" { // unknown here, or an LDAP user: ask the providers
		return s.byExternal(ctx, key, gen, e, pw, source)
	}
	if hash == nil {
		VerifyPassword(dummyHash, pw) // same cost as a wrong password
		return nil, errBadCredentials
	}
	ok, err := VerifyPassword(*hash, pw)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errBadCredentials
	}
	e.gen, e.until = gen, until(passwordTTL, nil)
	s.cachePut(key, e)
	return s.principal(ctx, e)
}

// bySession authenticates a session cookie value.
func (s *Service) bySession(ctx context.Context, id string) (*Principal, error) {
	gen := s.gen.Load()
	h := sha(id)
	key := "s:" + hex.EncodeToString(h)
	if e, ok := s.cacheGet(key, gen); ok {
		return s.principal(ctx, e)
	}
	var e entry
	var expires time.Time
	// The UPDATE refreshes last_seen_at; a cache miss happens at most once
	// per sessionTTL, which bounds the writes.
	err := s.pool.QueryRow(ctx, `UPDATE session s SET last_seen_at = now() FROM users u
		WHERE s.id_hash = $1 AND u.id = s.user_id AND u.status = 'active'
		  AND s.expires_at > now() AND s.last_seen_at > now() - $2 * interval '1 second'
		RETURNING u.id, u.username, s.expires_at`, h, sessionIdle.Seconds()).Scan(&e.userID, &e.username, &expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errBadCredentials
	}
	if err != nil {
		return nil, err
	}
	e.gen, e.until = gen, until(sessionTTL, &expires)
	s.cachePut(key, e)
	return s.principal(ctx, e)
}

// anonymous returns the anonymous principal: browse and read on each
// repository that allows anonymous access (spec 049), or nil when none does.
func (s *Service) anonymous(ctx context.Context) (*Principal, error) {
	if s.AnonymousRepos == nil {
		return nil, nil
	}
	repos, err := s.AnonymousRepos(ctx)
	if err != nil || len(repos) == 0 {
		return nil, err
	}
	privs := make([]authz.Privilege, len(repos))
	for i, r := range repos {
		attrs, _ := json.Marshal(map[string]any{"repo": r.Name, "format": r.Format, "actions": []string{"browse", "read"}})
		privs[i] = authz.Privilege{Name: "anonymous:" + r.Name, Type: "repo", Attrs: attrs}
	}
	return &Principal{Username: "anonymous", Anonymous: true, Privs: privs}, nil
}

func randomString() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// NewToken returns a fresh user token and the hash stored for it.
func NewToken() (token string, hash []byte) {
	token = tokenPrefix + randomString()
	return token, sha(token)
}

// byExternal signs in through the password providers (spec 025). OIDC and
// SAML users have no password here; they use tokens.
func (s *Service) byExternal(ctx context.Context, key string, gen uint64, e entry, pw, source string) (*Principal, error) {
	if s.external == nil || (source != "" && source != "ldap") || strings.HasPrefix(pw, tokenPrefix) {
		VerifyPassword(dummyHash, pw)
		return nil, errBadCredentials
	}
	// A refused username and password is not sent to the directory again for a
	// while: a build tool retrying a stale password must not lock the account.
	s.mu.Lock()
	untilT, refused := s.refused[key]
	s.mu.Unlock()
	if refused && time.Now().Before(untilT) {
		return nil, errBadCredentials
	}
	uid, provider, err := s.external.Login(ctx, e.username, pw)
	if err != nil {
		if errors.Is(err, external.ErrRejected) {
			s.mu.Lock()
			if len(s.refused) > 10000 { // ponytail: crude bound, entries are short-lived
				clear(s.refused)
			}
			s.refused[key] = time.Now().Add(refuseTTL)
			s.mu.Unlock()
		} else {
			s.log.WarnContext(ctx, "external sign-in failed", "provider", provider, "err", err)
		}
		return nil, errBadCredentials
	}
	e.userID, e.gen, e.until = uid, gen, until(passwordTTL, nil)
	s.cachePut(key, e)
	return s.principal(ctx, e)
}
