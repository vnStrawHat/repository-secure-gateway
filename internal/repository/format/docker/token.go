package docker

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
)

// Access is one granted scope entry of a registry token.
type Access struct {
	Type    string   `json:"type"`
	Name    string   `json:"name"`
	Actions []string `json:"actions"`
}

// Claims are the registry token claims.
type Claims struct {
	Issuer   string   `json:"iss"`
	Audience string   `json:"aud"`
	Subject  string   `json:"sub"`
	UID      int64    `json:"uid"`
	Gen      uint64   `json:"gen"`
	IssuedAt int64    `json:"iat"`
	Expires  int64    `json:"exp"`
	Access   []Access `json:"access"`
	// Scan marks the gateway's own image scanner (spec 031): its pulls skip
	// policy checks and download recording. The token endpoint never sets it.
	Scan bool `json:"scn,omitempty"`
}

// Signer issues and verifies registry tokens (compact JWS, HS256). Its key
// mixes a per-process random nonce, so tokens die with the process.
type Signer struct {
	key []byte
}

var (
	errTokenInvalid = errors.New("invalid registry token")
	tokenB64        = base64.RawURLEncoding.Strict()
	tokenHeaderB64  = tokenB64.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
)

// NewSigner derives the signing key: HMAC-SHA256(secret, "registry-token" || nonce).
func NewSigner(secret []byte) (*Signer, error) {
	if len(secret) == 0 {
		return nil, errors.New("registry token: empty secret")
	}
	nonce := make([]byte, 32)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte("registry-token"))
	mac.Write(nonce)
	return &Signer{key: mac.Sum(nil)}, nil
}

func (s *Signer) mac(signingInput string) []byte {
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(signingInput))
	return mac.Sum(nil)
}

// Sign returns c as a compact JWS. Claims are signed as given: the caller
// sets iss and aud ("rsg").
func (s *Signer) Sign(c Claims) (string, error) {
	payload, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	input := tokenHeaderB64 + "." + tokenB64.EncodeToString(payload)
	return input + "." + tokenB64.EncodeToString(s.mac(input)), nil
}

// Verify checks the token's algorithm (HS256 only), signature, expiry and
// issuer/audience, and returns its claims. The security generation is the
// caller's check.
func (s *Signer) Verify(token string, now time.Time) (*Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errTokenInvalid
	}
	hb, err := tokenB64.DecodeString(parts[0])
	if err != nil {
		return nil, errTokenInvalid
	}
	var h struct {
		Alg string `json:"alg"`
	}
	if json.Unmarshal(hb, &h) != nil || h.Alg != "HS256" {
		return nil, errTokenInvalid
	}
	sig, err := tokenB64.DecodeString(parts[2])
	if err != nil || !hmac.Equal(sig, s.mac(parts[0]+"."+parts[1])) {
		return nil, errTokenInvalid
	}
	pb, err := tokenB64.DecodeString(parts[1])
	if err != nil {
		return nil, errTokenInvalid
	}
	var c Claims
	if json.Unmarshal(pb, &c) != nil {
		return nil, errTokenInvalid
	}
	if c.Expires <= now.Unix() || c.Issuer != "rsg" || c.Audience != "rsg" {
		return nil, errTokenInvalid
	}
	return &c, nil
}

// Allows reports whether the claims grant action on repository name
// ("<repo>/<image>").
func (c *Claims) Allows(name, action string) bool {
	if c == nil {
		return false
	}
	for _, a := range c.Access {
		if a.Type == "repository" && a.Name == name && slices.Contains(a.Actions, action) {
			return true
		}
	}
	return false
}

// ParseScope parses "repository:<name>:<a,b>". The type ends at the first
// colon and the actions start after the last one. Other types and malformed
// scopes return false.
func ParseScope(scope string) (Access, bool) {
	typ, rest, ok := strings.Cut(scope, ":")
	i := strings.LastIndex(rest, ":")
	if !ok || typ != "repository" || i < 1 {
		return Access{}, false
	}
	actions := strings.Split(rest[i+1:], ",")
	if slices.Contains(actions, "") {
		return Access{}, false
	}
	return Access{Type: typ, Name: rest[:i], Actions: actions}, true
}
