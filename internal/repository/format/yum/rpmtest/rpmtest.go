// Package rpmtest builds RPM packages for tests (spec 043): one file
// payload, the digests rpm checks, and an optional OpenPGP signature.
package rpmtest

import (
	"bytes"
	"compress/gzip"
	"crypto"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"path"
	"sort"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
)

// Spec describes a package.
type Spec struct {
	Name, Version, Release, Arch string
	Epoch                        int // 0: none
	Summary                      string
	File                         string // installed path, e.g. /usr/bin/hello
	Content                      string
	Requires                     []string // names only
	Signer                       *openpgp.Entity
}

type value struct {
	typ  int
	data []byte
	n    int
}

func str(s string) value { return value{6, append([]byte(s), 0), 1} }

func i18n(s string) value { return value{9, append([]byte(s), 0), 1} }

func strs(ss ...string) value {
	var b []byte
	for _, s := range ss {
		b = append(append(b, s...), 0)
	}
	return value{8, b, len(ss)}
}

func i32(vs ...int64) value {
	b := make([]byte, 4*len(vs))
	for i, v := range vs {
		binary.BigEndian.PutUint32(b[4*i:], uint32(v))
	}
	return value{4, b, len(vs)}
}

func i16(vs ...int64) value {
	b := make([]byte, 2*len(vs))
	for i, v := range vs {
		binary.BigEndian.PutUint16(b[2*i:], uint16(v))
	}
	return value{3, b, len(vs)}
}

func bin(b []byte) value { return value{7, b, len(b)} }

// header encodes tags with a leading region tag (62 or 63).
func header(region int, tags map[int]value) []byte {
	keys := make([]int, 0, len(tags))
	for k := range tags {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	n := len(keys) + 1
	var store, index bytes.Buffer
	entry := func(tag, typ, off, count int) {
		var e [16]byte
		binary.BigEndian.PutUint32(e[0:], uint32(tag))
		binary.BigEndian.PutUint32(e[4:], uint32(typ))
		binary.BigEndian.PutUint32(e[8:], uint32(int32(off)))
		binary.BigEndian.PutUint32(e[12:], uint32(count))
		index.Write(e[:])
	}
	align := map[int]int{3: 2, 4: 4, 5: 8}
	type placed struct{ tag, typ, off, n int }
	var ps []placed
	for _, k := range keys {
		v := tags[k]
		if a := align[v.typ]; a > 0 {
			for store.Len()%a != 0 {
				store.WriteByte(0)
			}
		}
		ps = append(ps, placed{k, v.typ, store.Len(), v.n})
		store.Write(v.data)
	}
	trailer := store.Len()
	var t [16]byte
	binary.BigEndian.PutUint32(t[0:], uint32(region))
	binary.BigEndian.PutUint32(t[4:], 7)
	binary.BigEndian.PutUint32(t[8:], uint32(int32(-16*n)))
	binary.BigEndian.PutUint32(t[12:], 16)
	store.Write(t[:])
	entry(region, 7, trailer, 16)
	for _, p := range ps {
		entry(p.tag, p.typ, p.off, p.n)
	}
	var out bytes.Buffer
	out.Write([]byte{0x8e, 0xad, 0xe8, 0x01, 0, 0, 0, 0})
	binary.Write(&out, binary.BigEndian, uint32(n))
	binary.Write(&out, binary.BigEndian, uint32(store.Len()))
	out.Write(index.Bytes())
	out.Write(store.Bytes())
	return out.Bytes()
}

// cpio writes a newc archive with one file (rpm's "./" prefixed names).
func cpio(name string, mode int64, content []byte, mtime int64) []byte {
	var b bytes.Buffer
	rec := func(ino int, name string, mode int64, data []byte) {
		fmt.Fprintf(&b, "070701%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x",
			ino, mode, 0, 0, 1, mtime, len(data), 0, 0, 0, 0, len(name)+1, 0)
		b.WriteString(name)
		b.WriteByte(0)
		for b.Len()%4 != 0 {
			b.WriteByte(0)
		}
		b.Write(data)
		for b.Len()%4 != 0 {
			b.WriteByte(0)
		}
	}
	rec(1, "."+name, mode, content)
	rec(0, "TRAILER!!!", 0, nil)
	return b.Bytes()
}

// Build makes the package.
func Build(s Spec) []byte {
	const mtime = 1700000000
	content := []byte(s.Content)
	archive := cpio(s.File, 0o100755, content, mtime)
	var pz bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&pz, 9)
	zw.Write(archive)
	zw.Close()
	payload := pz.Bytes()
	paySum := sha256.Sum256(payload)
	fileSum := sha256.Sum256(content)

	evr := s.Version + "-" + s.Release
	if s.Epoch > 0 {
		evr = fmt.Sprint(s.Epoch) + ":" + evr
	}
	reqNames := []string{"rpmlib(CompressedFileNames)", "rpmlib(FileDigests)", "rpmlib(PayloadFilesHavePrefix)"}
	reqFlags := []int64{16777226, 16777226, 16777226}
	reqVers := []string{"3.0.4-1", "4.6.0-1", "4.0-1"}
	for _, r := range s.Requires {
		reqNames, reqFlags, reqVers = append(reqNames, r), append(reqFlags, 0), append(reqVers, "")
	}
	tags := map[int]value{
		1000: str(s.Name), 1001: str(s.Version), 1002: str(s.Release),
		1004: i18n(s.Summary), 1005: i18n(s.Summary + ".\nBuilt for tests."), 1006: i32(mtime), 1007: str("build.example"),
		1009: i32(int64(len(content))), 1014: str("MIT"), 1016: i18n("Unspecified"), 1020: str("https://example.com/"),
		1021: str("linux"), 1022: str(s.Arch), 1028: i32(int64(len(content))), 1030: i16(0o100755), 1033: i16(0),
		1034: i32(mtime), 1035: strs(hex.EncodeToString(fileSum[:])), 1036: strs(""), 1037: i32(0), 1039: strs("root"),
		1040: strs("root"), 1044: str(s.Name + "-" + s.Version + "-" + s.Release + ".src.rpm"), 1045: i32(-1),
		1047: strs(s.Name), 1112: i32(8), 1113: strs(evr),
		1048: i32(reqFlags...), 1049: strs(reqNames...), 1050: strs(reqVers...),
		1064: str("4.16.1.3"), 1095: i32(1), 1096: i32(1), 1097: strs(""),
		1116: i32(0), 1117: strs(path.Base(s.File)), 1118: strs(path.Dir(s.File) + "/"),
		1124: str("cpio"), 1125: str("gzip"), 1126: str("9"),
		5011: i32(8), 5092: strs(hex.EncodeToString(paySum[:])), 5093: i32(8),
	}
	if s.Epoch > 0 {
		tags[1003] = i32(int64(s.Epoch))
	}
	main := header(63, tags)

	hs1, hs256 := sha1.Sum(main), sha256.Sum256(main)
	md := md5.New()
	md.Write(main)
	md.Write(payload)
	sig := map[int]value{
		269: str(hex.EncodeToString(hs1[:])), 273: str(hex.EncodeToString(hs256[:])),
		1000: i32(int64(len(main) + len(payload))), 1004: bin(md.Sum(nil)), 1007: i32(int64(len(archive))),
	}
	if s.Signer != nil {
		var b bytes.Buffer
		if err := openpgp.DetachSign(&b, s.Signer, bytes.NewReader(main), &packet.Config{DefaultHash: crypto.SHA256,
			Time: func() time.Time { return s.Signer.PrimaryKey.CreationTime }}); err != nil {
			panic(err)
		}
		sig[268] = bin(b.Bytes())
	}
	sigHdr := header(62, sig)

	var out bytes.Buffer
	lead := make([]byte, 96)
	copy(lead, []byte{0xed, 0xab, 0xee, 0xdb, 3, 0})
	binary.BigEndian.PutUint16(lead[8:], 1)
	copy(lead[10:76], s.Name+"-"+s.Version+"-"+s.Release)
	binary.BigEndian.PutUint16(lead[76:], 1)
	binary.BigEndian.PutUint16(lead[78:], 5)
	out.Write(lead)
	out.Write(sigHdr)
	for out.Len()%8 != 0 {
		out.WriteByte(0)
	}
	out.Write(main)
	out.Write(payload)
	return out.Bytes()
}
