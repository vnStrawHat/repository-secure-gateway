package yum

import (
	"encoding/xml"
	"errors"
	"io"
	"strings"
)

// pkgRef is what a primary entry says about one package file.
type pkgRef struct {
	sum, algo                   string // checksum, sha256 | sha512
	name, arch, epoch, ver, rel string
}

type primaryPkg struct {
	Name    string `xml:"name"`
	Arch    string `xml:"arch"`
	Version struct {
		Epoch string `xml:"epoch,attr"`
		Ver   string `xml:"ver,attr"`
		Rel   string `xml:"rel,attr"`
	} `xml:"version"`
	Checksum struct {
		Type  string `xml:"type,attr"`
		Value string `xml:",chardata"`
	} `xml:"checksum"`
	Location struct {
		Href  string     `xml:"href,attr"`
		Attrs []xml.Attr `xml:",any,attr"`
	} `xml:"location"`
}

// ref returns the entry's location and reference; ok is false for entries
// the gateway does not serve (unknown checksum, xml:base, unsafe location).
func (p *primaryPkg) ref() (string, pkgRef, bool) {
	algo, sum := strings.ToLower(p.Checksum.Type), strings.ToLower(strings.TrimSpace(p.Checksum.Value))
	loc := p.Location.Href
	for _, a := range p.Location.Attrs {
		if a.Name.Local == "base" {
			return "", pkgRef{}, false
		}
	}
	if !((algo == "sha256" && len(sum) == 64) || (algo == "sha512" && len(sum) == 128)) || !validLocation(loc) || !strings.HasSuffix(loc, ".rpm") {
		return "", pkgRef{}, false
	}
	epoch := p.Version.Epoch
	if epoch == "" {
		epoch = "0"
	}
	return loc, pkgRef{sum, algo, p.Name, p.Arch, epoch, p.Version.Ver, p.Version.Rel}, true
}

// scanPrimary calls fn for each package of a primary document read from r.
// When raw is the whole document (and r reads it), fn also gets the
// entry's bytes.
func scanPrimary(r io.Reader, raw []byte, fn func(loc string, ref pkgRef, chunk []byte)) error {
	d := xml.NewDecoder(r)
	seen := false
	for {
		start := d.InputOffset()
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			if !seen {
				return errors.New("primary: no metadata element")
			}
			return nil
		}
		if err != nil {
			return err
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if se.Name.Local == "metadata" {
			seen = true
			continue
		}
		if se.Name.Local != "package" {
			if err := d.Skip(); err != nil {
				return err
			}
			continue
		}
		var p primaryPkg
		if err := d.DecodeElement(&p, &se); err != nil {
			return err
		}
		loc, ref, ok := p.ref()
		if !ok {
			continue
		}
		var chunk []byte
		if raw != nil {
			chunk = raw[start:d.InputOffset()]
		}
		fn(loc, ref, chunk)
	}
}
