// Package yum serves RPM package repositories (spec 043): signed
// repomd.xml, the metadata it lists and the packages primary lists.
package yum

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
)

// Header tag types.
const (
	typeNull = iota
	typeChar
	typeInt8
	typeInt16
	typeInt32
	typeInt64
	typeString
	typeBin
	typeStringArray
	typeI18NString
)

var headerMagic = []byte{0x8e, 0xad, 0xe8, 0x01}

// Header is a parsed RPM header: its entries and data store.
type Header struct {
	entries map[int]tagEntry
	store   []byte
	Start   int // offset of the header in the file
	End     int // offset just after it
}

type tagEntry struct{ typ, off, count int }

// readHeader parses the header at b[off:].
func readHeader(b []byte, off int) (*Header, error) {
	if off+16 > len(b) || !bytes.Equal(b[off:off+4], headerMagic) {
		return nil, errors.New("not an RPM header")
	}
	n := int(binary.BigEndian.Uint32(b[off+8:]))
	size := int(binary.BigEndian.Uint32(b[off+12:]))
	if n > 1<<16 || size > 256<<20 {
		return nil, errors.New("RPM header too large")
	}
	index := off + 16
	data := index + 16*n
	end := data + size
	if end > len(b) {
		return nil, errors.New("RPM header is not complete in the first bytes read")
	}
	h := &Header{entries: map[int]tagEntry{}, store: b[data:end], Start: off, End: end}
	for i := 0; i < n; i++ {
		e := b[index+16*i:]
		tag := int(binary.BigEndian.Uint32(e))
		en := tagEntry{int(binary.BigEndian.Uint32(e[4:])), int(int32(binary.BigEndian.Uint32(e[8:]))), int(binary.BigEndian.Uint32(e[12:]))}
		if en.off < 0 || en.off > size || en.count > size+1 {
			return nil, fmt.Errorf("RPM header tag %d out of range", tag)
		}
		h.entries[tag] = en
	}
	return h, nil
}

// Strings returns a string, string array or i18n string tag.
func (h *Header) Strings(tag int) []string {
	e, ok := h.entries[tag]
	if !ok || (e.typ != typeString && e.typ != typeStringArray && e.typ != typeI18NString) {
		return nil
	}
	count := e.count
	if e.typ == typeString {
		count = 1
	}
	var out []string
	p := e.off
	for i := 0; i < count && p < len(h.store); i++ {
		z := bytes.IndexByte(h.store[p:], 0)
		if z < 0 {
			break
		}
		out = append(out, string(h.store[p:p+z]))
		p += z + 1
		if e.typ == typeI18NString { // the first (default) locale only
			break
		}
	}
	return out
}

func (h *Header) String(tag int) string {
	if s := h.Strings(tag); len(s) > 0 {
		return s[0]
	}
	return ""
}

// Ints returns an integer tag of any width.
func (h *Header) Ints(tag int) []int64 {
	e, ok := h.entries[tag]
	if !ok {
		return nil
	}
	width := map[int]int{typeChar: 1, typeInt8: 1, typeInt16: 2, typeInt32: 4, typeInt64: 8}[e.typ]
	if width == 0 || e.off+width*e.count > len(h.store) {
		return nil
	}
	out := make([]int64, e.count)
	for i := range out {
		p := h.store[e.off+width*i:]
		switch width {
		case 1:
			out[i] = int64(p[0])
		case 2:
			out[i] = int64(binary.BigEndian.Uint16(p))
		case 4:
			out[i] = int64(binary.BigEndian.Uint32(p))
		case 8:
			out[i] = int64(binary.BigEndian.Uint64(p))
		}
	}
	return out
}

func (h *Header) Int(tag int) (int64, bool) {
	if v := h.Ints(tag); len(v) > 0 {
		return v[0], true
	}
	return 0, false
}

// Bin returns a binary tag.
func (h *Header) Bin(tag int) []byte {
	e, ok := h.entries[tag]
	if !ok || e.typ != typeBin || e.off+e.count > len(h.store) {
		return nil
	}
	return h.store[e.off : e.off+e.count]
}

// Tags lists the header's tags (for diagnostics and tests).
func (h *Header) Tags() map[int]int {
	out := map[int]int{}
	for t, e := range h.entries {
		out[t] = e.typ
	}
	return out
}

// RPM is a package's two headers; the payload starts at Main.End.
type RPM struct {
	Sig, Main *Header
}

// ReadRPM parses the lead and headers from the first bytes of a package.
func ReadRPM(b []byte) (*RPM, error) {
	if len(b) < 96 || !bytes.Equal(b[:4], []byte{0xed, 0xab, 0xee, 0xdb}) {
		return nil, errors.New("not an RPM package")
	}
	sig, err := readHeader(b, 96)
	if err != nil {
		return nil, fmt.Errorf("signature header: %w", err)
	}
	off := sig.End
	if off%8 != 0 {
		off += 8 - off%8
	}
	main, err := readHeader(b, off)
	if err != nil {
		return nil, fmt.Errorf("header: %w", err)
	}
	return &RPM{Sig: sig, Main: main}, nil
}
