package blob

import (
	"crypto/sha256"
	"encoding/hex"
	"hash"
	"os"
)

// LocalTemp is the temp copy shared by every Store: a local file in dir,
// hashed while written. Stores embed it and implement Commit.
type LocalTemp struct {
	f      *os.File
	h      hash.Hash
	size   int64
	closed bool
	done   bool // committed or aborted
}

// NewLocalTemp creates the temp file in dir (never the system temp dir).
func NewLocalTemp(dir string) (*LocalTemp, error) {
	f, err := os.CreateTemp(dir, "blob-*")
	if err != nil {
		return nil, err
	}
	return &LocalTemp{f: f, h: sha256.New()}, nil
}

func (t *LocalTemp) Write(p []byte) (int, error) {
	n, err := t.f.Write(p)
	t.h.Write(p[:n])
	t.size += int64(n)
	return n, err
}

// Sum returns the hex sha256 and size written so far.
func (t *LocalTemp) Sum() (string, int64) { return hex.EncodeToString(t.h.Sum(nil)), t.size }

// Path closes the file (once) and returns its path, ready to be renamed or
// uploaded by a Store's Commit.
func (t *LocalTemp) Path() (string, error) {
	if !t.closed {
		t.closed = true
		if err := t.f.Close(); err != nil {
			return "", err
		}
	}
	return t.f.Name(), nil
}

// Done marks the temp copy as consumed; later Abort calls are no-ops.
// Call it at the end of a successful Commit.
func (t *LocalTemp) Done() { t.done = true }

// Abort removes the temp file. No-op after Done.
func (t *LocalTemp) Abort() error {
	if t.done {
		return nil
	}
	t.done = true
	p, _ := t.Path()
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
