package filestore

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"rsg/internal/storage/blob"
	"rsg/internal/storage/blob/blobtest"
)

func TestStore(t *testing.T) {
	root := t.TempDir()
	s, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(root, TempName)
	blobtest.Run(t, s, tmp)

	// Layout and dedup: one file per content, at <root>/blobs/ab/cd/<sha>.
	sha := blobtest.Put(t, s, []byte("layout"))
	blobtest.Put(t, s, []byte("layout"))
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(blob.Key(sha)))); err != nil {
		t.Fatal(err)
	}
	var files []string
	filepath.WalkDir(filepath.Join(root, "blobs"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, p)
		}
		return err
	})
	// "hello blob", "same content", OpenSeekRange data, "layout".
	if len(files) != 4 {
		t.Fatalf("files under root: %v", files)
	}
}

func TestCheckFailsOnMissingRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "root")
	s, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	os.RemoveAll(root)
	if err := s.Check(t.Context()); err == nil {
		t.Fatal("Check succeeded on a missing root")
	}
}
