// Package blob is content-addressed storage: every object is identified by
// the sha256 of its content inside one blob store (002 §6, spec 007).
package blob

import (
	"context"
	"errors"
	"io"
)

// ErrNotFound is returned by Store.Open for a missing object.
var ErrNotFound = errors.New("blob not found")

// Store is one blob store backend (file or S3).
type Store interface {
	// Create starts a write. The temp copy is a local file under the
	// configured temp dir; sha256 is computed while writing.
	Create(ctx context.Context) (TempWriter, error)
	// Open returns the object and its size, or ErrNotFound.
	Open(ctx context.Context, sha256 string) (io.ReadSeekCloser, int64, error)
	Exists(ctx context.Context, sha256 string) (bool, error)
	// Delete removes the object; a missing object is not an error.
	Delete(ctx context.Context, sha256 string) error
	// Check reports whether the store is usable (readiness probe).
	Check(ctx context.Context) error
}

// TempWriter is an in-progress write.
type TempWriter interface {
	io.Writer
	// Sum returns the lowercase hex sha256 and size of what was written.
	Sum() (sha256 string, size int64)
	// Commit moves the content to its final key. If the key exists already,
	// the temp copy is dropped (dedup). Call it only through Manager.Commit,
	// which upserts the blob row first.
	Commit(ctx context.Context) error
	// Abort drops the temp copy. Safe to call after Commit (no-op).
	Abort() error
}

// Key returns the object key for a sha256: "blobs/ab/cd/<sha256>".
func Key(sha256 string) string {
	return "blobs/" + sha256[0:2] + "/" + sha256[2:4] + "/" + sha256
}
