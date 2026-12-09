package harness

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"testing"
)

// Random returns n incompressible bytes.
func Random(n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	return b
}

// SHA256 is the hex sha256 of b.
func SHA256(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// SHA1 is the hex sha1 of b.
func SHA1(b []byte) string {
	s := sha1.Sum(b)
	return hex.EncodeToString(s[:])
}

// OSVZip packs OSV records (id → JSON) into an all.zip.
func OSVZip(records map[string]string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for id, rec := range records {
		w, _ := zw.Create(id + ".json")
		io.WriteString(w, rec)
	}
	zw.Close()
	return buf.Bytes()
}

// ImportOSV loads records for one ecosystem through the air-gapped import.
func (a *API) ImportOSV(t testing.TB, ecosystem string, records map[string]string) {
	t.Helper()
	res, out := a.Do(t, "POST", "/api/v1/intel/sources/osv/import?ecosystem="+ecosystem, OSVZip(records), "Content-Type", "application/zip")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("import %s: %d %s", ecosystem, res.StatusCode, out)
	}
}

// Get downloads path with the API's credentials and returns status and body.
func (a *API) Get(t testing.TB, path string, hdr ...string) (int, []byte) {
	t.Helper()
	res, out := a.Do(t, "GET", path, nil, hdr...)
	return res.StatusCode, out
}

// Put uploads body to path.
func (a *API) Put(t testing.TB, path string, body []byte) int {
	t.Helper()
	res, _ := a.Do(t, "PUT", path, body)
	return res.StatusCode
}
