package upstream

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"net/http"
	"strings"
	"time"

	"rsg/internal/repository/repo"
)

// defaultIdleTimeout aborts an upstream body that sends nothing for this
// long, so a stalled upstream fails its waiting clients instead of holding
// them for the whole flight timeout (spec 032 finding).
const defaultIdleTimeout = 60 * time.Second

// idleReader cancels the request when its body sends nothing for d.
type idleReader struct {
	r io.Reader
	t *time.Timer
	d time.Duration
}

func newIdleReader(r io.Reader, d time.Duration, cancel func()) *idleReader {
	return &idleReader{r: r, t: time.AfterFunc(d, cancel), d: d}
}

func (i *idleReader) Read(p []byte) (int, error) {
	n, err := i.r.Read(p)
	if n > 0 {
		i.t.Reset(i.d)
	}
	return n, err
}

func (i *idleReader) stop() { i.t.Stop() }

// Check names what a download must match before it is stored (spec 032);
// zero fields check nothing.
type Check struct {
	// Want are digests known before the download (a Docker digest, a PyPI
	// index hash).
	Want Digests
	// Sidecar is the path of the upstream's checksum file for this content
	// (Maven: path + ".sha1"); checked when the upstream serves one.
	Sidecar string
	// Expect returns the digests the proxy repository leaf's index states
	// for this content (npm: the packument's dist); empty when none is known.
	Expect func(ctx context.Context, leaf *repo.Repository) Digests
}

// Digests are hex digests; empty ones are not checked.
type Digests struct{ SHA1, SHA256, SHA512 string }

// sums hashes a download with what its Check needs (nothing for most).
type sums struct{ sha1, sha256, sha512 hash.Hash }

// newSums hashes only what c can compare: Want's digests, every kind for
// Expect, sha1 and sha256 for a sidecar.
func newSums(c Check) *sums {
	s := &sums{}
	all := c.Expect != nil
	if all || c.Sidecar != "" || c.Want.SHA1 != "" {
		s.sha1 = sha1.New()
	}
	if all || c.Sidecar != "" || c.Want.SHA256 != "" {
		s.sha256 = sha256.New()
	}
	if all || c.Want.SHA512 != "" {
		s.sha512 = sha512.New()
	}
	return s
}

func (s *sums) Write(p []byte) (int, error) {
	for _, h := range []hash.Hash{s.sha1, s.sha256, s.sha512} {
		if h != nil {
			h.Write(p)
		}
	}
	return len(p), nil
}

func (s *sums) digests() Digests {
	hx := func(h hash.Hash) string {
		if h == nil {
			return ""
		}
		return hex.EncodeToString(h.Sum(nil))
	}
	return Digests{SHA1: hx(s.sha1), SHA256: hx(s.sha256), SHA512: hx(s.sha512)}
}

// verify applies req.Check to the downloaded content's digests.
func (f *Fetcher) verify(ctx context.Context, c *repoClient, req Request, got Digests) error {
	if err := match(req.Check.Want, got, "the request"); err != nil {
		return err
	}
	if req.Check.Expect != nil {
		if err := match(req.Check.Expect(ctx, req.Repo), got, "the index"); err != nil {
			return err
		}
	}
	if req.Check.Sidecar == "" {
		return nil
	}
	want, err := f.sidecar(ctx, c, req)
	if err != nil {
		return err
	}
	return match(want, got, "the checksum file")
}

// match compares every digest want states.
func match(want, got Digests, source string) error {
	for _, p := range [][2]string{{want.SHA1, got.SHA1}, {want.SHA256, got.SHA256}, {want.SHA512, got.SHA512}} {
		if p[0] != "" && !strings.EqualFold(p[0], p[1]) {
			return fmt.Errorf("checksum mismatch: got %s, %s says %s", p[1], source, p[0])
		}
	}
	return nil
}

// sidecar reads the upstream's checksum file (sha1 or sha256 by length).
// No checksum file, or one that is not a hex digest, states nothing: not
// every upstream publishes them.
func (f *Fetcher) sidecar(ctx context.Context, c *repoClient, req Request) (Digests, error) {
	resp, err := f.get(ctx, c, strings.TrimRight(req.Repo.Proxy.URL, "/")+req.Check.Sidecar, "", nil)
	if err != nil {
		return Digests{}, fmt.Errorf("checksum file: %v", err)
	}
	defer drain(resp)
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusGone:
		return Digests{}, nil
	default:
		return Digests{}, fmt.Errorf("checksum file: status %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if err != nil {
		return Digests{}, fmt.Errorf("checksum file: %v", err)
	}
	fields := strings.Fields(string(b))
	if len(fields) == 0 {
		return Digests{}, nil
	}
	v := strings.ToLower(fields[0])
	if strings.Trim(v, "0123456789abcdef") != "" {
		return Digests{}, nil
	}
	switch len(v) {
	case 40:
		return Digests{SHA1: v}, nil
	case 64:
		return Digests{SHA256: v}, nil
	}
	return Digests{}, nil
}
