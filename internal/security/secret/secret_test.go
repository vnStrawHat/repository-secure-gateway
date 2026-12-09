package secret

import (
	"strings"
	"testing"
)

const k1 = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="
const k2 = "ZmVkY2JhOTg3NjU0MzIxMGZlZGNiYTk4NzY1NDMyMTA="

func TestRoundTripAndErrors(t *testing.T) {
	b, err := New(k1)
	if err != nil {
		t.Fatal(err)
	}
	s := b.Seal("hunter2")
	if !strings.HasPrefix(s, "sealed:") || strings.Contains(s, "hunter2") {
		t.Fatalf("sealed value: %q", s)
	}
	if s == b.Seal("hunter2") {
		t.Error("same plaintext sealed twice must differ (random nonce)")
	}
	if p, err := b.Open(s); err != nil || p != "hunter2" {
		t.Fatalf("open: %q %v", p, err)
	}
	if b.Seal("") != "" {
		t.Error("empty must stay empty")
	}
	if p, err := b.Open(""); err != nil || p != "" {
		t.Error("open empty")
	}
	other, _ := New(k2)
	if _, err := other.Open(s); err == nil {
		t.Error("wrong key must fail")
	}
	for _, bad := range []string{"plain", "sealed:!!", "sealed:AAAA"} {
		if _, err := b.Open(bad); err == nil {
			t.Errorf("Open(%q) should fail", bad)
		}
	}
	if _, err := New("short"); err == nil {
		t.Error("bad key accepted")
	}
}
