// Package secret encrypts configuration secrets at rest with AES-256-GCM
// using the bootstrap secret_key (002 §7.3). Sealed values are strings of
// the form "sealed:<base64(nonce|ciphertext)>".
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

const prefix = "sealed:"

type Box struct{ aead cipher.AEAD }

// New takes the base64 secret_key (32 bytes), already validated by config.
func New(keyB64 string) (*Box, error) {
	key, err := base64.StdEncoding.DecodeString(keyB64)
	if err != nil || len(key) != 32 {
		return nil, errors.New("secret_key must be 32 bytes, base64")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Box{aead: aead}, nil
}

// Seal encrypts plain. An empty string stays empty (no secret set).
func (b *Box) Seal(plain string) string {
	if plain == "" {
		return ""
	}
	nonce := make([]byte, b.aead.NonceSize())
	rand.Read(nonce)
	return prefix + base64.StdEncoding.EncodeToString(b.aead.Seal(nonce, nonce, []byte(plain), nil))
}

// Open decrypts a sealed value. An empty string stays empty.
func (b *Box) Open(sealed string) (string, error) {
	if sealed == "" {
		return "", nil
	}
	if !strings.HasPrefix(sealed, prefix) {
		return "", errors.New("secret: value is not sealed")
	}
	raw, err := base64.StdEncoding.DecodeString(sealed[len(prefix):])
	n := b.aead.NonceSize()
	if err != nil || len(raw) < n {
		return "", errors.New("secret: malformed sealed value")
	}
	plain, err := b.aead.Open(nil, raw[:n], raw[n:], nil)
	if err != nil {
		return "", fmt.Errorf("secret: cannot decrypt (wrong secret_key?): %w", err)
	}
	return string(plain), nil
}
