package yum

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"

	"rsg/internal/security/signing"
)

// Data is one file a repomd.xml lists.
type Data struct {
	Type     string
	Location string
	SHA256   string // or SHA512, by Algo
	Algo     string // sha256 | sha512
}

// ParseRepomd reads the files a repomd.xml lists. Only sha256 and sha512
// checksums are accepted.
func ParseRepomd(b []byte) ([]Data, error) {
	var doc struct {
		Data []struct {
			Type     string `xml:"type,attr"`
			Checksum struct {
				Type  string `xml:"type,attr"`
				Value string `xml:",chardata"`
			} `xml:"checksum"`
			Location struct {
				Href string `xml:"href,attr"`
			} `xml:"location"`
		} `xml:"data"`
	}
	if err := xml.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("repomd.xml: %w", err)
	}
	var out []Data
	for _, d := range doc.Data {
		algo, sum := strings.ToLower(d.Checksum.Type), strings.ToLower(strings.TrimSpace(d.Checksum.Value))
		href := d.Location.Href
		if (algo != "sha256" && algo != "sha512") || href == "" || strings.Contains(href, "..") || strings.HasPrefix(href, "/") || strings.Contains(href, "://") {
			continue
		}
		out = append(out, Data{Type: d.Type, Location: href, SHA256: sum, Algo: algo})
	}
	if len(out) == 0 {
		return nil, errors.New("repomd.xml lists no sha256 or sha512 files")
	}
	return out, nil
}

// MetaFile is a generated metadata file.
type MetaFile struct {
	Type     string
	Location string
	Body     []byte // compressed
	Open     []byte // uncompressed
}

// RenderRepomd lists generated files.
func RenderRepomd(files []MetaFile, revision time.Time) []byte {
	var b strings.Builder
	b.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n")
	b.WriteString("<repomd xmlns=\"http://linux.duke.edu/metadata/repo\" xmlns:rpm=\"http://linux.duke.edu/metadata/rpm\">\n")
	fmt.Fprintf(&b, "  <revision>%d</revision>\n", revision.Unix())
	for _, f := range files {
		fmt.Fprintf(&b, "  <data type=\"%s\">\n    <checksum type=\"sha256\">%s</checksum>\n    <open-checksum type=\"sha256\">%s</open-checksum>\n",
			f.Type, sha256hex(f.Body), sha256hex(f.Open))
		fmt.Fprintf(&b, "    <location href=\"%s\"/>\n    <timestamp>%d</timestamp>\n    <size>%d</size>\n    <open-size>%d</open-size>\n  </data>\n",
			f.Location, revision.Unix(), len(f.Body), len(f.Open))
	}
	b.WriteString("</repomd>\n")
	return []byte(b.String())
}

// Sign makes repomd.xml.asc.
func Sign(repomd []byte, key *signing.Private) ([]byte, error) {
	if key == nil || key.PGP == nil {
		return nil, errors.New("the repository's signing key is not an OpenPGP key")
	}
	var b bytes.Buffer
	if err := openpgp.ArmoredDetachSign(&b, key.PGP, bytes.NewReader(repomd), signing.SignConfig(key.PGP)); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// VerifyRepomd checks a detached armored signature of repomd.xml.
func VerifyRepomd(repomd, asc []byte, keys openpgp.EntityList) error {
	if _, err := openpgp.CheckArmoredDetachedSignature(keys, bytes.NewReader(repomd), bytes.NewReader(asc), nil); err != nil {
		return errors.New("repomd.xml signature does not verify with the upstream keys")
	}
	return nil
}
