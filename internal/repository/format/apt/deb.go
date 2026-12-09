package apt

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
)

// Package is what an uploaded .deb declares.
type Package struct {
	Control Paragraph
	Name    string
	Version string
	Arch    string
}

var (
	pkgRE  = regexp.MustCompile(`^[a-z0-9][a-z0-9+.-]{1,127}$`)
	verRE  = regexp.MustCompile(`^([0-9]+:)?[0-9][A-Za-z0-9.+~:-]{0,127}$`)
	archRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
)

// arMember returns the next member of an ar archive at b[off:].
func arMember(b []byte, off int) (name string, body []byte, next int, err error) {
	if off+60 > len(b) {
		return "", nil, 0, io.EOF
	}
	h := b[off : off+60]
	if string(h[58:60]) != "`\n" {
		return "", nil, 0, errors.New("not an ar archive")
	}
	size, err := strconv.Atoi(strings.TrimSpace(string(h[48:58])))
	if err != nil || size < 0 || off+60+size > len(b) {
		return "", nil, 0, errors.New("truncated ar member")
	}
	name = strings.TrimSuffix(strings.TrimSpace(string(h[0:16])), "/")
	next = off + 60 + size
	if size%2 == 1 {
		next++
	}
	return name, b[off+60 : off+60+size], next, nil
}

// ReadDeb reads the control file of a .deb from its first bytes (the
// control member comes before the data member).
func ReadDeb(head []byte) (*Package, error) {
	if !bytes.HasPrefix(head, []byte("!<arch>\n")) {
		return nil, errors.New("not a Debian package (ar archive)")
	}
	off := 8
	var control []byte
	for i := 0; i < 3 && control == nil; i++ {
		name, body, next, err := arMember(head, off)
		if err != nil {
			return nil, errors.New("the control member must be complete in the first 16 MiB: " + err.Error())
		}
		off = next
		switch {
		case name == "debian-binary":
			if !strings.HasPrefix(string(body), "2.") {
				return nil, errors.New("unsupported package format " + strings.TrimSpace(string(body)))
			}
		case strings.HasPrefix(name, "control.tar"):
			tarBody, err := decompress(name, body, 64<<20)
			if err != nil {
				return nil, errors.New(name + ": " + err.Error())
			}
			if control, err = controlFile(tarBody); err != nil {
				return nil, err
			}
		}
	}
	if control == nil {
		return nil, errors.New("no control member")
	}
	ps := ParseParagraphs(control)
	if len(ps) != 1 {
		return nil, errors.New("control must hold one paragraph")
	}
	p := &Package{Control: ps[0], Name: ps[0].Get("Package"), Version: ps[0].Get("Version"), Arch: ps[0].Get("Architecture")}
	switch {
	case !pkgRE.MatchString(p.Name):
		return nil, errors.New("control: Package must be lowercase letters, digits, + - .")
	case !verRE.MatchString(p.Version):
		return nil, errors.New("control: Version is not a Debian version")
	case !archRE.MatchString(p.Arch):
		return nil, errors.New("control: Architecture is missing or invalid")
	}
	return p, nil
}

func controlFile(tarBody []byte) ([]byte, error) {
	tr := tar.NewReader(bytes.NewReader(tarBody))
	for {
		h, err := tr.Next()
		if err != nil {
			return nil, errors.New("no control file in the control member")
		}
		if strings.TrimPrefix(h.Name, "./") == "control" && h.Typeflag == tar.TypeReg {
			if h.Size > 1<<20 {
				return nil, errors.New("control file larger than 1 MiB")
			}
			return io.ReadAll(tr)
		}
	}
}

// PoolPath is where a hosted repository stores a package.
func PoolPath(p *Package) string {
	prefix := p.Name[:1]
	if strings.HasPrefix(p.Name, "lib") && len(p.Name) > 3 {
		prefix = p.Name[:4]
	}
	ver := p.Version
	if _, v, ok := strings.Cut(ver, ":"); ok {
		ver = v
	}
	return "pool/main/" + prefix + "/" + p.Name + "/" + p.Name + "_" + ver + "_" + p.Arch + ".deb"
}
