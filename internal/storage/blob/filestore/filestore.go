// Package filestore is a blob.Store on the local file system.
package filestore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"rsg/internal/storage/blob"
)

// Store keeps objects at <root>/blobs/ab/cd/<sha256>.
type Store struct {
	root, tmpDir string
}

var _ blob.Store = (*Store)(nil)

// TempName is the directory under the root that holds temp copies: on the
// same file system as the objects, so a commit is a rename even when the
// root is a shared mount (spec 054).
const TempName = ".tmp"

// New returns a store rooted at root; both are created if missing.
func New(root string) (*Store, error) {
	tmpDir := filepath.Join(root, TempName)
	for _, d := range []string{root, tmpDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	return &Store{root: root, tmpDir: tmpDir}, nil
}

// TempDir is where temp copies go; blob-gc cleans what a crash left there.
func (s *Store) TempDir() string { return s.tmpDir }

func (s *Store) path(sha string) string {
	return filepath.Join(s.root, filepath.FromSlash(blob.Key(sha)))
}

func (s *Store) Create(ctx context.Context) (blob.TempWriter, error) {
	t, err := blob.NewLocalTemp(s.tmpDir)
	if err != nil {
		return nil, err
	}
	return &tempWriter{LocalTemp: t, s: s}, nil
}

type tempWriter struct {
	*blob.LocalTemp
	s *Store
}

// Commit renames the temp file to its final path, or drops it if the object
// exists already. It never renames over an existing file.
func (w *tempWriter) Commit(ctx context.Context) error {
	tmp, err := w.Path()
	if err != nil {
		return err
	}
	sha, _ := w.Sum()
	dst := w.s.path(sha)
	if !exists(dst) {
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		// A concurrent writer of the same content may create dst between the
		// check and the rename; the rename then fails (Windows) or replaces
		// identical bytes (POSIX). Either way dst is correct if it exists.
		if err := os.Rename(tmp, dst); err != nil && !exists(dst) {
			return err
		}
	}
	if err := os.Remove(tmp); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	w.Done()
	return nil
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func (s *Store) Open(ctx context.Context, sha string) (io.ReadSeekCloser, int64, error) {
	f, err := os.Open(s.path(sha))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, blob.ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	return f, fi.Size(), nil
}

func (s *Store) Exists(ctx context.Context, sha string) (bool, error) {
	_, err := os.Stat(s.path(sha))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) Delete(ctx context.Context, sha string) error {
	err := os.Remove(s.path(sha))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// Check verifies the root exists and is writable.
func (s *Store) Check(ctx context.Context) error {
	f, err := os.CreateTemp(s.root, ".check-*")
	if err != nil {
		return fmt.Errorf("blob root %s not writable: %w", s.root, err)
	}
	f.Close()
	return os.Remove(f.Name())
}
