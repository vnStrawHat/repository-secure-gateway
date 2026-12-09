package apk

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"errors"
	"strings"
)

// Field is one "K:value" line of an index record.
type Field struct{ K, V string }

// Record is one package of an APKINDEX, fields in their order.
type Record []Field

func (r Record) Get(k string) string {
	for _, f := range r {
		if f.K == k {
			return f.V
		}
	}
	return ""
}

// File is the package file name a record refers to.
func (r Record) File() string { return r.Get("P") + "-" + r.Get("V") + ".apk" }

// ParseText reads APKINDEX records (blank-line separated).
func ParseText(b []byte) []Record {
	var out []Record
	var cur Record
	for _, line := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		if line == "" {
			if len(cur) > 0 {
				out = append(out, cur)
				cur = nil
			}
			continue
		}
		if k, v, ok := strings.Cut(line, ":"); ok && k != "" {
			cur = append(cur, Field{k, v})
		}
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

// RenderText writes records in the APKINDEX text format.
func RenderText(rs []Record) []byte {
	var b strings.Builder
	for _, r := range rs {
		for _, f := range r {
			b.WriteString(f.K + ":" + f.V + "\n")
		}
		b.WriteString("\n")
	}
	return []byte(b.String())
}

// ReadArchive verifies an APKINDEX.tar.gz with any of keys and returns its
// DESCRIPTION and APKINDEX. The signature member signs the rest of the file.
func ReadArchive(b []byte, keys []*rsa.PublicKey) (desc string, text []byte, err error) {
	n, first, err := member(b, 1<<20)
	if err != nil {
		return "", nil, err
	}
	files, names, err := tarFiles(first)
	if err != nil || len(names) == 0 || !strings.HasPrefix(names[0], ".SIGN.RSA") {
		return "", nil, errors.New("index is not signed")
	}
	sig, signed := files[names[0]], b[n:]
	var h crypto.Hash
	var sum []byte
	if strings.HasPrefix(names[0], ".SIGN.RSA256.") {
		s := sha256.Sum256(signed)
		h, sum = crypto.SHA256, s[:]
	} else {
		s := sha1.Sum(signed)
		h, sum = crypto.SHA1, s[:]
	}
	ok := false
	for _, k := range keys {
		if rsa.VerifyPKCS1v15(k, h, sum, sig) == nil {
			ok = true
			break
		}
	}
	if !ok {
		return "", nil, errors.New("index signature does not verify with the upstream keys")
	}
	zr, err := gzip.NewReader(bytes.NewReader(signed))
	if err != nil {
		return "", nil, err
	}
	var body bytes.Buffer
	if _, err := body.ReadFrom(zr); err != nil {
		return "", nil, err
	}
	if files, _, err = tarFiles(body.Bytes()); err != nil {
		return "", nil, err
	}
	text, ok = files["APKINDEX"]
	if !ok {
		return "", nil, errors.New("no APKINDEX in the index")
	}
	return string(files["DESCRIPTION"]), text, nil
}

func gz(b []byte) []byte {
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	zw.Write(b)
	zw.Close()
	return out.Bytes()
}

// WriteArchive renders a signed APKINDEX.tar.gz: a signature member made
// with key (named for /etc/apk/keys/<keyFile>), then the index member.
func WriteArchive(desc string, text []byte, key *rsa.PrivateKey, keyFile string) ([]byte, error) {
	var idx bytes.Buffer
	tw := tar.NewWriter(&idx)
	for _, f := range []struct {
		name string
		body []byte
	}{{"DESCRIPTION", []byte(desc)}, {"APKINDEX", text}} {
		if err := tw.WriteHeader(&tar.Header{Name: f.name, Mode: 0o644, Size: int64(len(f.body)), Typeflag: tar.TypeReg, Format: tar.FormatUSTAR}); err != nil {
			return nil, err
		}
		tw.Write(f.body)
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	control := gz(idx.Bytes())
	sum := sha1.Sum(control)
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA1, sum[:])
	if err != nil {
		return nil, err
	}
	var st bytes.Buffer
	sw := tar.NewWriter(&st)
	if err := sw.WriteHeader(&tar.Header{Name: ".SIGN.RSA." + keyFile, Mode: 0o644, Size: int64(len(sig)), Typeflag: tar.TypeReg, Format: tar.FormatUSTAR}); err != nil {
		return nil, err
	}
	sw.Write(sig)
	sw.Flush() // no end-of-archive blocks: apk reads both members as one tar stream
	return append(gz(st.Bytes()), control...), nil
}
