package signing

import (
	"bytes"
	"crypto"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
)

// ClockSkew is how far behind the gateway a client's clock may run: keys,
// signatures and Release dates are made that far in the past, since GnuPG
// skips a key or signature from the future and apt refuses a Release that
// is not valid yet.
const ClockSkew = 5 * time.Minute

// Now is the time keys, signatures and Release dates carry.
func Now() time.Time { return time.Now().Add(-ClockSkew) }

// PGPConfig makes keys with SHA-256 (apt refuses SHA-1) dated Now.
var PGPConfig = &packet.Config{Algorithm: packet.PubKeyAlgoRSA, RSABits: 4096, DefaultHash: crypto.SHA256, Time: Now}

// SignConfig signs with e dated Now, or dated now when e could not sign
// then (a key made elsewhere moments ago).
func SignConfig(e *openpgp.Entity) *packet.Config {
	c := *PGPConfig
	t := Now()
	if _, ok := e.SigningKey(t); !ok {
		t = time.Now()
	}
	c.Time = func() time.Time { return t }
	return &c
}

func generatePGP(name string) (*openpgp.Entity, error) {
	return openpgp.NewEntity("rsg "+name, "repository signing key", "", PGPConfig)
}

// parsePGP reads an armored private key that can sign without a passphrase.
func parsePGP(text string) (*openpgp.Entity, error) {
	es, err := openpgp.ReadArmoredKeyRing(strings.NewReader(text))
	if err != nil {
		return nil, errors.New("not an armored OpenPGP key")
	}
	for _, e := range es {
		if e.PrivateKey == nil {
			continue
		}
		if e.PrivateKey.Encrypted {
			return nil, errors.New("the key is protected by a passphrase; export it without one")
		}
		if _, ok := e.SigningKey(time.Now()); ok {
			return e, nil
		}
	}
	return nil, errors.New("no private key that can sign")
}

// armorPGP returns the armored private and public keys of e.
func armorPGP(e *openpgp.Entity) ([]byte, string, error) {
	var priv, pub bytes.Buffer
	w, err := armor.Encode(&priv, openpgp.PrivateKeyType, nil)
	if err != nil {
		return nil, "", err
	}
	if err := e.SerializePrivate(w, nil); err != nil {
		return nil, "", err
	}
	w.Close()
	if w, err = armor.Encode(&pub, openpgp.PublicKeyType, nil); err != nil {
		return nil, "", err
	}
	if err := e.Serialize(w); err != nil {
		return nil, "", err
	}
	w.Close()
	return priv.Bytes(), pub.String() + "\n", nil
}

func PGPFingerprint(e *openpgp.Entity) string {
	return strings.ToUpper(hex.EncodeToString(e.PrimaryKey.Fingerprint))
}
