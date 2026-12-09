package apt

import (
	"bytes"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/clearsign"
	"github.com/ProtonMail/go-crypto/openpgp/packet"

	"rsg/internal/security/signing"
)

// FileHash is one entry of a Release file's SHA256 list.
type FileHash struct {
	SHA256 string
	Size   int64
}

// Release is a parsed Release file.
type Release struct {
	Text       []byte // as signed
	Fields     Paragraph
	Files      map[string]FileHash // path below dists/<suite>/
	ByHash     bool
	Components []string
}

func ParseRelease(text []byte) (*Release, error) {
	ps := ParseParagraphs(text)
	if len(ps) == 0 {
		return nil, errors.New("empty Release")
	}
	r := &Release{Text: text, Fields: ps[0], Files: map[string]FileHash{}}
	for _, f := range ps[0] {
		if !strings.EqualFold(f.K, "SHA256") {
			continue
		}
		for _, line := range strings.Split(f.V, "\n") {
			parts := strings.Fields(line)
			if len(parts) != 3 || len(parts[0]) != 64 {
				continue
			}
			size, err := strconv.ParseInt(parts[1], 10, 64)
			if err != nil || strings.Contains(parts[2], "..") {
				continue
			}
			r.Files[parts[2]] = FileHash{strings.ToLower(parts[0]), size}
		}
	}
	if len(r.Files) == 0 {
		return nil, errors.New("Release lists no SHA256 hashes")
	}
	r.ByHash = strings.EqualFold(r.Fields.Get("Acquire-By-Hash"), "yes")
	r.Components = strings.Fields(r.Fields.Get("Components"))
	return r, nil
}

// VerifyInRelease checks a clearsigned InRelease: one signed block with
// nothing outside it, and at least one signature (each is checked on its
// own: upstream files carry several) made by one of keys. It returns the
// signed text.
func VerifyInRelease(data []byte, keys openpgp.EntityList) ([]byte, error) {
	trimmed := bytes.TrimLeft(data, " \t\r\n")
	if !bytes.HasPrefix(trimmed, []byte("-----BEGIN PGP SIGNED MESSAGE-----")) {
		return nil, errors.New("InRelease is not clearsigned")
	}
	b, rest := clearsign.Decode(trimmed)
	if b == nil || len(bytes.TrimSpace(rest)) > 0 {
		return nil, errors.New("InRelease is not one clearsigned block")
	}
	sigs, err := io.ReadAll(b.ArmoredSignature.Body)
	if err != nil {
		return nil, err
	}
	pr := packet.NewReader(bytes.NewReader(sigs))
	for {
		p, err := pr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		s, ok := p.(*packet.Signature)
		if !ok {
			continue
		}
		var one bytes.Buffer
		if s.Serialize(&one) != nil {
			continue
		}
		if _, err := openpgp.CheckDetachedSignature(keys, bytes.NewReader(b.Bytes), &one, nil); err == nil {
			return b.Plaintext, nil
		}
	}
	return nil, errors.New("no InRelease signature verifies with the upstream keys")
}

// Signed is a Release text with its two signed forms.
type Signed struct {
	Release   []byte
	InRelease []byte
	Detached  []byte // Release.gpg
}

// Sign makes InRelease and Release.gpg for text with key.
func Sign(text []byte, key *signing.Private) (*Signed, error) {
	if key == nil || key.PGP == nil {
		return nil, errors.New("the repository's signing key is not an OpenPGP key")
	}
	cfg := signing.SignConfig(key.PGP)
	sk, ok := key.PGP.SigningKey(cfg.Now())
	if !ok {
		return nil, errors.New("the OpenPGP key cannot sign")
	}
	var in, det bytes.Buffer
	w, err := clearsign.Encode(&in, sk.PrivateKey, cfg)
	if err != nil {
		return nil, err
	}
	w.Write(text)
	if err := w.Close(); err != nil {
		return nil, err
	}
	if err := openpgp.ArmoredDetachSign(&det, key.PGP, bytes.NewReader(text), cfg); err != nil {
		return nil, err
	}
	return &Signed{Release: text, InRelease: in.Bytes(), Detached: det.Bytes()}, nil
}

// RenderRelease writes a Release for generated indexes.
func RenderRelease(name, suite string, archs, components []string, files map[string][]byte, now time.Time) []byte {
	var b strings.Builder
	b.WriteString("Origin: " + name + "\nLabel: " + name + "\nSuite: " + suite + "\nCodename: " + suite + "\n")
	b.WriteString("Date: " + now.UTC().Format(time.RFC1123) + "\n")
	b.WriteString("Architectures: " + strings.Join(archs, " ") + "\nComponents: " + strings.Join(components, " ") + "\n")
	b.WriteString("Description: " + name + " through the gateway\nSHA256:\n")
	for _, p := range sortedKeys(files) {
		b.WriteString(" " + sha256hex(files[p]) + " " + strconv.Itoa(len(files[p])) + " " + p + "\n")
	}
	return []byte(b.String())
}
