package pypi

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"io"
	"strings"

	"rsg/internal/repository/format"
	"rsg/internal/storage/asset"
)

// maxMetadata caps the core metadata read from a distribution.
const maxMetadata = 1 << 20

// requiresPython reads Requires-Python from a stored distribution's core
// metadata: a wheel's <x>.dist-info/METADATA, an sdist's <x>/PKG-INFO (zip
// or tar archive). "" when the file holds none or is not a readable
// archive; an error only when the stored file cannot be opened.
// ponytail: a read error inside the archive also yields "", and later runs
// keep that entry as is; return read errors apart from format errors if
// flaky blob stores make this matter.
func requiresPython(ctx context.Context, svc *format.Services, a *asset.Asset, filename string) (string, error) {
	f, err := svc.Assets.Open(ctx, a)
	if err != nil {
		return "", err
	}
	defer f.Close()
	isMeta := func(name string) bool {
		dir, file, _ := strings.Cut(name, "/")
		if strings.HasSuffix(filename, ".whl") {
			return file == "METADATA" && strings.HasSuffix(dir, ".dist-info")
		}
		return dir != "" && file == "PKG-INFO"
	}
	switch {
	case strings.HasSuffix(filename, ".whl"), strings.HasSuffix(filename, ".zip"):
		zr, err := zip.NewReader(readerAt{f}, a.Size)
		if err != nil {
			return "", nil
		}
		for _, zf := range zr.File {
			if isMeta(zf.Name) {
				r, err := zf.Open()
				if err != nil {
					return "", nil
				}
				defer r.Close()
				return metadataField(r, "Requires-Python"), nil
			}
		}
	case strings.HasSuffix(filename, ".tar.gz"), strings.HasSuffix(filename, ".tgz"), strings.HasSuffix(filename, ".tar.bz2"):
		var r io.Reader
		if strings.HasSuffix(filename, ".bz2") {
			r = bzip2.NewReader(f)
		} else if r, err = gzip.NewReader(f); err != nil {
			return "", nil
		}
		tr := tar.NewReader(r)
		for {
			h, err := tr.Next()
			if err != nil {
				return "", nil
			}
			if isMeta(strings.TrimPrefix(h.Name, "./")) {
				return metadataField(tr, "Requires-Python"), nil
			}
		}
	}
	return "", nil
}

// metadataField returns a header field of an RFC 822 style core metadata
// file (headers end at the first blank line); "" when absent.
func metadataField(r io.Reader, key string) string {
	sc := bufio.NewScanner(io.LimitReader(r, maxMetadata))
	sc.Buffer(nil, maxMetadata)
	for sc.Scan() && sc.Text() != "" {
		if k, v, ok := strings.Cut(sc.Text(), ":"); ok && strings.EqualFold(k, key) {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// readerAt serves ReadAt from a stored blob's ReadSeeker, for zip.NewReader.
type readerAt struct{ io.ReadSeeker }

func (r readerAt) ReadAt(p []byte, off int64) (int, error) {
	if _, err := r.Seek(off, io.SeekStart); err != nil {
		return 0, err
	}
	n, err := io.ReadFull(r.ReadSeeker, p)
	if err == io.ErrUnexpectedEOF {
		err = io.EOF
	}
	return n, err
}
