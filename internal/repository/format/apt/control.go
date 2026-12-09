// Package apt serves Debian package repositories (spec 042): signed
// Release files, Packages indexes and the packages they list.
package apt

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"strings"

	"github.com/klauspost/compress/zstd"
	"github.com/ulikunitz/xz"
)

// Field is one field of a paragraph. V is the raw text after the colon,
// continuation lines included, so a paragraph renders back byte for byte.
type Field struct{ K, V string }

// Paragraph is one stanza of a control file, Packages index or Release.
type Paragraph []Field

// Get is the field's value without surrounding space ("" when absent).
func (p Paragraph) Get(k string) string {
	for _, f := range p {
		if strings.EqualFold(f.K, k) {
			return strings.TrimSpace(f.V)
		}
	}
	return ""
}

// Set replaces or appends a single-line field.
func (p Paragraph) Set(k, v string) Paragraph {
	for i, f := range p {
		if strings.EqualFold(f.K, k) {
			p[i].V = " " + v
			return p
		}
	}
	return append(p, Field{k, " " + v})
}

// ParseParagraphs reads blank-line separated stanzas.
func ParseParagraphs(b []byte) []Paragraph {
	var out []Paragraph
	var cur Paragraph
	for _, line := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		switch {
		case strings.TrimSpace(line) == "":
			if len(cur) > 0 {
				out = append(out, cur)
				cur = nil
			}
		case line[0] == ' ' || line[0] == '\t':
			if len(cur) > 0 {
				cur[len(cur)-1].V += "\n" + line
			}
		case line[0] == '#':
		default:
			if k, v, ok := strings.Cut(line, ":"); ok && k != "" {
				cur = append(cur, Field{k, v})
			}
		}
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

// Render writes paragraphs, each followed by a blank line.
func Render(ps []Paragraph) []byte {
	var b strings.Builder
	for _, p := range ps {
		for _, f := range p {
			b.WriteString(f.K + ":" + f.V + "\n")
		}
		b.WriteString("\n")
	}
	return []byte(b.String())
}

// maxIndex caps a decompressed index or control file.
const maxIndex = 512 << 20

// decompress reads a .gz, .xz or .zst body (by name), or returns it as is.
func decompress(name string, b []byte, limit int64) ([]byte, error) {
	var r io.Reader
	var err error
	switch {
	case strings.HasSuffix(name, ".gz"):
		r, err = gzip.NewReader(bytes.NewReader(b))
	case strings.HasSuffix(name, ".xz"):
		r, err = xz.NewReader(bytes.NewReader(b))
	case strings.HasSuffix(name, ".zst"):
		var d *zstd.Decoder
		if d, err = zstd.NewReader(bytes.NewReader(b), zstd.WithDecoderMaxMemory(uint64(limit))); err == nil {
			defer d.Close()
			r = d
		}
	default:
		if int64(len(b)) > limit {
			return nil, errors.New("too large")
		}
		return b, nil
	}
	if err != nil {
		return nil, err
	}
	out, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(out)) > limit {
		return nil, errors.New("too large once decompressed")
	}
	return out, nil
}
