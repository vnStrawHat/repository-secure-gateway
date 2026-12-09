package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// prepareDataDir creates the data_dir layout (002 §12.1) and points every
// temp-dir env var at data_dir/tmp, so no library writes to the system temp.
func prepareDataDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for _, sub := range []string{"tmp", "uploads", "blobs"} {
		if err := os.MkdirAll(filepath.Join(abs, sub), 0o750); err != nil {
			return "", fmt.Errorf("data_dir: %w", err)
		}
	}
	tmp := filepath.Join(abs, "tmp")
	for _, k := range []string{"TMPDIR", "TMP", "TEMP"} {
		os.Setenv(k, tmp)
	}
	return tmp, nil
}

func writable(dir string) error {
	f, err := os.CreateTemp(dir, ".probe-*")
	if err != nil {
		return err
	}
	f.Close()
	return os.Remove(f.Name())
}
