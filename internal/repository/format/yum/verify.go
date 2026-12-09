package yum

import (
	"bytes"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"hash"
	"io"

	"github.com/ProtonMail/go-crypto/openpgp"
)

// Signature header tags holding an OpenPGP signature of the main header.
var headerSigTags = []int{268, 267, 278} // RSA, DSA, OPENPGP

// VerifyPackage checks an RPM read from r (packages mode, spec 043): a
// header signature by one of keys, the payload digest the header states,
// and the name, epoch, version, release and arch primary listed.
func VerifyPackage(r io.Reader, keys openpgp.EntityList, want pkgRef) error {
	head, err := io.ReadAll(io.LimitReader(r, maxHead))
	if err != nil {
		return err
	}
	pr, err := ReadRPM(head)
	if err != nil {
		return err
	}
	signed := head[pr.Main.Start:pr.Main.End]
	verified, present := false, false
	for _, tag := range headerSigTags {
		sig := pr.Sig.Bin(tag)
		if sig == nil {
			continue
		}
		present = true
		if _, err := openpgp.CheckDetachedSignature(keys, bytes.NewReader(signed), bytes.NewReader(sig), nil); err == nil {
			verified = true
			break
		}
	}
	switch {
	case !present:
		return errors.New("the package has no header signature")
	case !verified:
		return errors.New("the package signature does not verify with the upstream keys")
	}
	digests := pr.Main.Strings(tagPayloadDigest)
	algo, _ := pr.Main.Int(tagPayloadAlgo)
	var h hash.Hash
	switch algo {
	case 8:
		h = sha256.New()
	case 10:
		h = sha512.New()
	}
	if len(digests) == 0 || h == nil {
		return errors.New("the package states no SHA-256 or SHA-512 payload digest (built by an rpm older than 4.14)")
	}
	h.Write(head[pr.Main.End:])
	if _, err := io.Copy(h, r); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != digests[0] {
		return errors.New("the package payload does not match its signed digest")
	}
	p, err := Metadata(pr)
	if err != nil {
		return err
	}
	epoch := p.Epoch
	if epoch == "" {
		epoch = "0"
	}
	if p.Name != want.name || p.Arch != want.arch || epoch != want.epoch || p.Version != want.ver || p.Release != want.rel {
		return errors.New("the signed package is " + p.Name + "-" + p.EVR() + "." + p.Arch + ", not what primary lists")
	}
	return nil
}
