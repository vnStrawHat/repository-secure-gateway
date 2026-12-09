// Package apk serves Alpine package repositories (spec 041): per
// architecture, a signed APKINDEX.tar.gz and the packages it lists.
package apk

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
)

// member returns the length of the gzip member at the start of b (it is
// decompressed to find its end) and its decompressed content, up to limit.
func member(b []byte, limit int64) (int, []byte, error) {
	r := bytes.NewReader(b) // an io.ByteReader: gzip and flate read no further than the member
	zr, err := gzip.NewReader(r)
	if err != nil {
		return 0, nil, errors.New("not a gzip stream")
	}
	zr.Multistream(false)
	out, err := io.ReadAll(io.LimitReader(zr, limit+1))
	if err != nil {
		return 0, nil, err
	}
	if int64(len(out)) > limit {
		return 0, nil, errors.New("gzip member too large")
	}
	return len(b) - r.Len(), out, nil
}

// tarFiles reads the regular files of a (possibly cut) tar stream.
func tarFiles(b []byte) (map[string][]byte, []string, error) {
	files, names := map[string][]byte{}, []string{}
	tr := tar.NewReader(bytes.NewReader(b))
	for {
		h, err := tr.Next()
		if err == io.EOF || err == io.ErrUnexpectedEOF && len(names) > 0 {
			return files, names, nil
		}
		if err != nil {
			return nil, nil, err
		}
		names = append(names, h.Name)
		if h.Typeflag == tar.TypeReg {
			if files[h.Name], err = io.ReadAll(tr); err != nil {
				return nil, nil, err
			}
		}
	}
}

// Package is what an uploaded package declares.
type Package struct {
	Record  Record
	Name    string
	Version string
	Arch    string
}

var (
	nameRE = regexp.MustCompile(`^[A-Za-z0-9+_.][A-Za-z0-9+_.-]{0,127}$`)
	verRE  = regexp.MustCompile(`^[A-Za-z0-9+_.~-]{1,128}$`)
	archRE = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)
)

// controlChecksum is the index C: field: "Q1" + base64(SHA-1 of the control member).
func controlChecksum(control []byte) string {
	sum := sha1.Sum(control)
	return "Q1" + base64.StdEncoding.EncodeToString(sum[:])
}

// split returns the control member of a package: after an optional
// signature member (a tar of .SIGN.* files).
func split(pkg []byte) (control []byte, pkginfo []byte, err error) {
	n, first, err := member(pkg, 1<<20)
	if err != nil {
		return nil, nil, err
	}
	files, names, err := tarFiles(first)
	if err != nil {
		return nil, nil, errors.New("not a tar stream: " + err.Error())
	}
	if len(names) > 0 && strings.HasPrefix(names[0], ".SIGN.") {
		m, ctl, err := member(pkg[n:], 16<<20)
		if err != nil {
			return nil, nil, err
		}
		if files, _, err = tarFiles(ctl); err != nil {
			return nil, nil, errors.New("not a tar stream: " + err.Error())
		}
		control = pkg[n : n+m]
	} else {
		control = pkg[:n]
	}
	info, ok := files[".PKGINFO"]
	if !ok {
		return nil, nil, errors.New("no .PKGINFO in the control part")
	}
	return control, info, nil
}

// ReadPackage reads an .apk: its .PKGINFO and the index record for it.
func ReadPackage(pkg []byte) (*Package, error) {
	control, info, err := split(pkg)
	if err != nil {
		return nil, err
	}
	kv := map[string][]string{}
	sc := bufio.NewScanner(bytes.NewReader(info))
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, " = ")
		if ok {
			kv[k] = append(kv[k], v)
		}
	}
	one := func(k string) string {
		if v := kv[k]; len(v) > 0 {
			return v[0]
		}
		return ""
	}
	p := &Package{Name: one("pkgname"), Version: one("pkgver"), Arch: one("arch")}
	switch {
	case !nameRE.MatchString(p.Name):
		return nil, errors.New(".PKGINFO: pkgname must be letters, digits, + _ . -")
	case !verRE.MatchString(p.Version):
		return nil, errors.New(".PKGINFO: pkgver is missing or invalid")
	case !archRE.MatchString(p.Arch):
		return nil, errors.New(".PKGINFO: arch is missing or invalid")
	}
	r := Record{{"C", controlChecksum(control)}, {"P", p.Name}, {"V", p.Version}, {"A", p.Arch},
		{"S", strconv.Itoa(len(pkg))}, {"I", one("size")}}
	for _, f := range [][2]string{{"T", "pkgdesc"}, {"U", "url"}, {"L", "license"}, {"o", "origin"}, {"m", "maintainer"},
		{"t", "builddate"}, {"c", "commit"}, {"k", "provider_priority"}} {
		if v := one(f[1]); v != "" {
			r = append(r, Field{f[0], v})
		}
	}
	for _, f := range [][2]string{{"D", "depend"}, {"p", "provides"}, {"i", "install_if"}} {
		if v := kv[f[1]]; len(v) > 0 {
			r = append(r, Field{f[0], strings.Join(v, " ")})
		}
	}
	p.Record = r
	return p, nil
}

// ControlMatches reports whether a package's control member has the checksum an index lists.
func ControlMatches(pkg []byte, c string) bool {
	control, _, err := split(pkg)
	return err == nil && controlChecksum(control) == c
}
