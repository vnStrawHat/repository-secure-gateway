package docker

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

var tokenTestNow = time.Unix(1_800_000_000, 0)

func tokenTestClaims() Claims {
	return Claims{
		Issuer: "rsg", Audience: "rsg", Subject: "alice", UID: 7, Gen: 3,
		IssuedAt: tokenTestNow.Unix(), Expires: tokenTestNow.Add(5 * time.Minute).Unix(),
		Access: []Access{{Type: "repository", Name: "docker-hosted/demo/alpine", Actions: []string{"pull", "push"}}},
	}
}

func tokenTestSigner(t *testing.T) *Signer {
	t.Helper()
	s, err := NewSigner([]byte("test-secret"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// tokenTestFlip changes the first byte of a decoded token part and re-encodes it.
func tokenTestFlip(part string) string {
	b, _ := tokenB64.DecodeString(part)
	b[0] ^= 0x01
	return tokenB64.EncodeToString(b)
}

// tokenTestPadFlip flips the lowest bit of the last character, which in a
// 32-byte MAC encoding is an unused padding bit: strict decoding rejects it.
func tokenTestPadFlip(part string) string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	i := strings.IndexByte(alphabet, part[len(part)-1])
	return part[:len(part)-1] + string(alphabet[i^1])
}

func TestTokenRoundTrip(t *testing.T) {
	s := tokenTestSigner(t)
	tok, err := s.Sign(tokenTestClaims())
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Verify(tok, tokenTestNow)
	if err != nil || !reflect.DeepEqual(*c, tokenTestClaims()) {
		t.Fatalf("%+v %v", c, err)
	}
	if h, _ := tokenB64.DecodeString(strings.Split(tok, ".")[0]); string(h) != `{"alg":"HS256","typ":"JWT"}` {
		t.Errorf("header %s", h)
	}
}

func TestTokenRejected(t *testing.T) {
	s := tokenTestSigner(t)
	sign := func(mod func(*Claims)) string {
		c := tokenTestClaims()
		mod(&c)
		tok, err := s.Sign(c)
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	tok := sign(func(*Claims) {})
	parts := strings.Split(tok, ".")
	forged, _ := json.Marshal(func() Claims { c := tokenTestClaims(); c.Access[0].Name = "docker-hosted/other"; return c }())
	other := tokenTestSigner(t) // same secret, new process nonce
	otherTok, _ := other.Sign(tokenTestClaims())
	header := func(h string) string { return tokenB64.EncodeToString([]byte(h)) }
	cases := map[string]string{
		"expired":           sign(func(c *Claims) { c.Expires = tokenTestNow.Unix() }),
		"wrong issuer":      sign(func(c *Claims) { c.Issuer = "other" }),
		"wrong audience":    sign(func(c *Claims) { c.Audience = "" }),
		"tampered payload":  parts[0] + "." + tokenTestFlip(parts[1]) + "." + parts[2],
		"forged payload":    parts[0] + "." + tokenB64.EncodeToString(forged) + "." + parts[2],
		"tampered sig":      parts[0] + "." + parts[1] + "." + tokenTestFlip(parts[2]),
		"sig padding bits":  parts[0] + "." + parts[1] + "." + tokenTestPadFlip(parts[2]),
		"alg none":          header(`{"alg":"none","typ":"JWT"}`) + "." + parts[1] + ".",
		"alg none with sig": header(`{"alg":"none","typ":"JWT"}`) + "." + parts[1] + "." + parts[2],
		"alg HS512":         header(`{"alg":"HS512","typ":"JWT"}`) + "." + parts[1] + "." + parts[2],
		"wrong signer":      otherTok,
		"two parts":         parts[0] + "." + parts[1],
		"four parts":        tok + "." + parts[2],
		"empty":             "",
	}
	for name, tok := range cases {
		if c, err := s.Verify(tok, tokenTestNow); err == nil {
			t.Errorf("%s: want error, got %+v", name, c)
		}
	}
	if _, err := other.Verify(otherTok, tokenTestNow); err != nil {
		t.Errorf("other signer own token: %v", err)
	}
	if _, err := NewSigner(nil); err == nil {
		t.Error("NewSigner(nil): want error")
	}
}

func TestClaimsAllows(t *testing.T) {
	c := tokenTestClaims()
	c.Access = append(c.Access, Access{Type: "registry", Name: "docker-hosted/x", Actions: []string{"pull"}},
		Access{Type: "repository", Name: "docker-public/alpine", Actions: []string{"pull"}})
	cases := []struct {
		name, action string
		want         bool
	}{
		{"docker-hosted/demo/alpine", "pull", true},
		{"docker-hosted/demo/alpine", "push", true},
		{"docker-public/alpine", "pull", true},
		{"docker-public/alpine", "push", false},
		{"docker-hosted/x", "pull", false},
		{"docker-hosted/demo", "pull", false},
		{"docker-hosted/demo/alpine", "*", false},
	}
	for _, x := range cases {
		if got := c.Allows(x.name, x.action); got != x.want {
			t.Errorf("Allows(%s, %s) = %v", x.name, x.action, got)
		}
	}
	if (*Claims)(nil).Allows("a/b", "pull") {
		t.Error("nil claims allow")
	}
}

func TestParseScope(t *testing.T) {
	cases := []struct {
		in   string
		want Access
		ok   bool
	}{
		{"repository:docker-hosted/library/alpine:pull,push", Access{"repository", "docker-hosted/library/alpine", []string{"pull", "push"}}, true},
		{"repository:docker-hosted/demo:pull", Access{"repository", "docker-hosted/demo", []string{"pull"}}, true},
		{"repository:host:5000/img:pull", Access{"repository", "host:5000/img", []string{"pull"}}, true},
		{"repository:r/img:*", Access{"repository", "r/img", []string{"*"}}, true},
		{"registry:catalog:*", Access{}, false},
		{"repository:r/img", Access{}, false},
		{"repository::pull", Access{}, false},
		{"repository:r/img:", Access{}, false},
		{"repository:r/img:pull,,push", Access{}, false},
		{"repository", Access{}, false},
		{"", Access{}, false},
	}
	for _, c := range cases {
		got, ok := ParseScope(c.in)
		if ok != c.ok || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q: %+v %v", c.in, got, ok)
		}
	}
}
