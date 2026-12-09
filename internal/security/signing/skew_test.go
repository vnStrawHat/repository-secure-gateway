package signing

import (
	"testing"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
)

// TestClockSkew: keys and signatures made here are dated ClockSkew back, so
// a client whose clock runs behind accepts them; a key made elsewhere moments
// ago still signs, dated now.
func TestClockSkew(t *testing.T) {
	limit := time.Now().Add(-ClockSkew + time.Minute)
	e, err := generatePGP("t")
	if err != nil {
		t.Fatal(err)
	}
	if c := e.PrimaryKey.CreationTime; c.After(limit) {
		t.Fatalf("key dated %v", c)
	}
	if s := SignConfig(e).Now(); s.After(limit) {
		t.Fatalf("signature dated %v", s)
	}
	fresh, err := openpgp.NewEntity("x", "", "", &packet.Config{RSABits: 2048})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := fresh.SigningKey(SignConfig(fresh).Now()); !ok {
		t.Fatal("a key made moments ago cannot sign")
	}
}
