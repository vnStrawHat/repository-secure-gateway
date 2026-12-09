// Package blobtest is the conformance suite every blob.Store must pass.
package blobtest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"rsg/internal/storage/blob"
)

// Run tests s, whose temp copies go to tmpDir.
func Run(t *testing.T, s blob.Store, tmpDir string) {
	ctx := context.Background()

	t.Run("Check", func(t *testing.T) {
		if err := s.Check(ctx); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("WriteCommitRead", func(t *testing.T) {
		data := []byte("hello blob")
		w, err := s.Create(ctx)
		if err != nil {
			t.Fatal(err)
		}
		mustWrite(t, w, data)
		sha, size := w.Sum()
		if want := Sha(data); sha != want || size != int64(len(data)) {
			t.Fatalf("Sum = %s %d, want %s %d", sha, size, want, len(data))
		}
		if n := countFiles(t, tmpDir); n != 1 {
			t.Fatalf("%d files in tmpDir before Commit, want 1", n)
		}
		if err := w.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		if n := countFiles(t, tmpDir); n != 0 {
			t.Fatalf("%d files in tmpDir after Commit, want 0", n)
		}
		if err := w.Abort(); err != nil {
			t.Fatalf("Abort after Commit: %v", err)
		}
		if got := ReadAll(t, s, sha); !bytes.Equal(got, data) {
			t.Fatalf("read %q, want %q", got, data)
		}
		if ok, err := s.Exists(ctx, sha); err != nil || !ok {
			t.Fatalf("Exists = %v, %v", ok, err)
		}
	})

	t.Run("ConcurrentSameContent", func(t *testing.T) {
		data := []byte("same content")
		const n = 8
		ws := make([]blob.TempWriter, n)
		for i := range ws {
			w, err := s.Create(ctx)
			if err != nil {
				t.Fatal(err)
			}
			mustWrite(t, w, data)
			ws[i] = w
		}
		var wg sync.WaitGroup
		errs := make([]error, n)
		for i, w := range ws {
			wg.Go(func() { errs[i] = w.Commit(ctx) })
		}
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Errorf("writer %d: %v", i, err)
			}
		}
		if got := ReadAll(t, s, Sha(data)); !bytes.Equal(got, data) {
			t.Fatalf("read %q, want %q", got, data)
		}
		if n := countFiles(t, tmpDir); n != 0 {
			t.Fatalf("%d files left in tmpDir", n)
		}
	})

	t.Run("OpenSeekRange", func(t *testing.T) {
		data := make([]byte, 100_000)
		for i := range data {
			data[i] = byte(i * 7)
		}
		sha := Put(t, s, data)
		r, size, err := s.Open(ctx, sha)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		if size != int64(len(data)) {
			t.Fatalf("size = %d", size)
		}
		readAt := func(off int64, whence, n int, want []byte) {
			t.Helper()
			if _, err := r.Seek(off, whence); err != nil {
				t.Fatal(err)
			}
			got := make([]byte, n)
			if _, err := io.ReadFull(r, got); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("Seek(%d,%d): wrong bytes", off, whence)
			}
		}
		readAt(10, io.SeekStart, 20, data[10:30])
		readAt(5, io.SeekCurrent, 10, data[35:45])
		readAt(-5, io.SeekEnd, 5, data[len(data)-5:])
		readAt(0, io.SeekStart, 3, data[:3])
		if n, err := r.Read(make([]byte, 1)); err != nil || n != 1 {
			t.Fatalf("Read after ranges: %d %v", n, err)
		}
		if _, err := r.Seek(0, io.SeekEnd); err != nil {
			t.Fatal(err)
		}
		if n, err := r.Read(make([]byte, 1)); n != 0 || err != io.EOF {
			t.Fatalf("Read at end = %d %v, want EOF", n, err)
		}

		// The way the HTTP layer serves a blob.
		if _, err := r.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("GET", "/b", nil)
		req.Header.Set("Range", "bytes=1000-1999")
		rec := httptest.NewRecorder()
		http.ServeContent(rec, req, "b", time.Time{}, r)
		if rec.Code != http.StatusPartialContent || !bytes.Equal(rec.Body.Bytes(), data[1000:2000]) {
			t.Fatalf("ServeContent range: %d, %d bytes", rec.Code, rec.Body.Len())
		}
	})

	t.Run("Missing", func(t *testing.T) {
		sha := Sha([]byte("never written"))
		if _, _, err := s.Open(ctx, sha); !errors.Is(err, blob.ErrNotFound) {
			t.Fatalf("Open missing: %v, want ErrNotFound", err)
		}
		if ok, err := s.Exists(ctx, sha); err != nil || ok {
			t.Fatalf("Exists missing = %v, %v", ok, err)
		}
		if err := s.Delete(ctx, sha); err != nil {
			t.Fatalf("Delete missing: %v", err)
		}
	})

	t.Run("Delete", func(t *testing.T) {
		sha := Put(t, s, []byte("to delete"))
		if err := s.Delete(ctx, sha); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.Open(ctx, sha); !errors.Is(err, blob.ErrNotFound) {
			t.Fatalf("Open deleted: %v", err)
		}
	})

	t.Run("Abort", func(t *testing.T) {
		data := []byte("aborted")
		w, err := s.Create(ctx)
		if err != nil {
			t.Fatal(err)
		}
		mustWrite(t, w, data)
		if err := w.Abort(); err != nil {
			t.Fatal(err)
		}
		if err := w.Abort(); err != nil {
			t.Fatalf("second Abort: %v", err)
		}
		if n := countFiles(t, tmpDir); n != 0 {
			t.Fatalf("%d files left in tmpDir", n)
		}
		if ok, _ := s.Exists(ctx, Sha(data)); ok {
			t.Fatal("aborted blob exists")
		}
	})
}

// Put stores data and returns its sha256.
func Put(t *testing.T, s blob.Store, data []byte) string {
	t.Helper()
	w, err := s.Create(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, w, data)
	if err := w.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	sha, _ := w.Sum()
	return sha
}

// ReadAll reads a whole object.
func ReadAll(t *testing.T, s blob.Store, sha string) []byte {
	t.Helper()
	r, size, err := s.Open(context.Background(), sha)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(b)) != size {
		t.Fatalf("read %d bytes, size %d", len(b), size)
	}
	return b
}

// Sha is the lowercase hex sha256 of b.
func Sha(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func mustWrite(t *testing.T, w io.Writer, b []byte) {
	t.Helper()
	if _, err := w.Write(b); err != nil {
		t.Fatal(err)
	}
}

func countFiles(t *testing.T, dir string) int {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return len(es)
}
