package scanner

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// artifact is one database Trivy reads from its cache directory.
type artifact struct {
	name      string // directory under the cache directory
	mediaType string // layer media type
	dbFile    string // the database file in the layer
	version   int    // schema version metadata.json must state
}

var artifacts = []artifact{
	{"db", "application/vnd.aquasec.trivy.db.layer.v1.tar+gzip", "trivy.db", 2},
	{"java-db", "application/vnd.aquasec.trivy.javadb.layer.v1.tar+gzip", "trivy-java.db", 1},
}

const maxDBFile = 8 << 30

// Sync downloads both databases when their published layer changed and
// swaps them in. It returns true when a database was replaced.
func (s *Scanner) Sync(ctx context.Context, logf func(string, ...any)) (bool, error) {
	set, err := s.Load(ctx)
	if err != nil {
		return false, err
	}
	st, err := s.syncStatus(ctx)
	if err != nil {
		return false, err
	}
	if st.Digests == nil {
		st.Digests = map[string]string{}
	}
	changed := false
	var first error
	for _, a := range artifacts {
		ref := map[string]string{"db": set.DBRepository, "java-db": set.JavaDBRepository}[a.name]
		digest, err := s.syncOne(ctx, a, ref, st.Digests[a.name], logf)
		if err != nil {
			logf("%s: %v", a.name, err)
			if first == nil {
				first = fmt.Errorf("%s: %w", a.name, err)
			}
			continue
		}
		if digest != st.Digests[a.name] {
			st.Digests[a.name] = digest
			changed = true
		}
	}
	now := time.Now()
	st.At, st.Status, st.Error = &now, "ok", ""
	if first != nil {
		st.Status, st.Error = "failed", first.Error()
	}
	if err := s.saveSyncStatus(context.WithoutCancel(ctx), st); err != nil {
		return changed, err
	}
	return changed, first
}

// syncOne fetches one artifact unless this node already holds its layer
// digest (another replica may have recorded a newer one, spec 054); it
// returns the digest now in use.
func (s *Scanner) syncOne(ctx context.Context, a artifact, ref, last string, logf func(string, ...any)) (string, error) {
	host, repo, tag, err := splitRef(ref)
	if err != nil {
		return last, err
	}
	c, err := s.client()
	if err != nil {
		return last, err
	}
	r := &registryClient{c: c, base: "https://" + host, repo: repo}
	if strings.HasPrefix(host, "127.0.0.1:") || strings.HasPrefix(host, "localhost:") {
		r.base = "http://" + host // loopback registries (tests, local mirrors)
	}
	var mf struct {
		Layers []struct {
			MediaType string `json:"mediaType"`
			Digest    string `json:"digest"`
		} `json:"layers"`
	}
	if err := r.getJSON(ctx, "/manifests/"+tag, "application/vnd.oci.image.manifest.v1+json", &mf); err != nil {
		return last, err
	}
	if len(mf.Layers) != 1 || mf.Layers[0].MediaType != a.mediaType || !strings.HasPrefix(mf.Layers[0].Digest, "sha256:") {
		return last, fmt.Errorf("%s is not a %s artifact", ref, a.name)
	}
	digest := mf.Layers[0].Digest
	if digest == s.localDigest(a.name) && s.meta(a.name) != nil {
		logf("%s: unchanged", a.name)
		return digest, nil
	}
	staging := filepath.Join(s.dir, a.name+".new")
	os.RemoveAll(staging)
	defer os.RemoveAll(staging)
	if err := r.extract(ctx, digest, staging, a.dbFile); err != nil {
		return last, err
	}
	b, err := os.ReadFile(filepath.Join(staging, "metadata.json"))
	if err != nil {
		return last, fmt.Errorf("no metadata.json in the artifact")
	}
	var m DBMeta
	if err := json.Unmarshal(b, &m); err != nil || m.Version != a.version {
		return last, fmt.Errorf("schema version %d, want %d", m.Version, a.version)
	}
	if _, err := os.Stat(filepath.Join(staging, a.dbFile)); err != nil {
		return last, fmt.Errorf("no %s in the artifact", a.dbFile)
	}
	now := time.Now().UTC()
	m.DownloadedAt = &now
	if b, err = json.Marshal(m); err == nil {
		err = os.WriteFile(filepath.Join(staging, "metadata.json"), b, 0o640)
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(staging, digestFile), []byte(digest), 0o640)
	}
	if err != nil {
		return last, err
	}
	if err := s.swap(a.name, staging); err != nil {
		return last, err
	}
	logf("%s: updated to %s (published %v)", a.name, digest, m.UpdatedAt)
	return digest, nil
}

// digestFile in a database directory holds the layer digest it came from.
const digestFile = "rsg-digest"

func (s *Scanner) localDigest(name string) string {
	b, _ := os.ReadFile(filepath.Join(s.dir, name, digestFile))
	return strings.TrimSpace(string(b))
}

// Stale reports whether this node lacks a database another node recorded
// as current; the leader then syncs at once (spec 054).
func (s *Scanner) Stale(ctx context.Context) (bool, error) {
	st, err := s.syncStatus(ctx)
	if err != nil {
		return false, err
	}
	for _, a := range artifacts {
		if rec := st.Digests[a.name]; rec != "" && (rec != s.localDigest(a.name) || s.meta(a.name) == nil) {
			return true, nil
		}
	}
	return false, nil
}

// swap replaces the database directory under the write lock.
func (s *Scanner) swap(name, staging string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, old := filepath.Join(s.dir, name), filepath.Join(s.dir, name+".old")
	os.RemoveAll(old)
	if err := os.Rename(cur, old); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Rename(staging, cur); err != nil {
		os.Rename(old, cur) // keep the old database
		return err
	}
	return os.RemoveAll(old)
}

func splitRef(ref string) (host, repo, tag string, err error) {
	host, rest, ok := strings.Cut(ref, "/")
	i := strings.LastIndex(rest, ":")
	if !ok || i <= 0 {
		return "", "", "", fmt.Errorf("invalid repository %q", ref)
	}
	return host, rest[:i], rest[i+1:], nil
}

// registryClient reads an OCI artifact, answering a Bearer challenge with
// an anonymous token.
type registryClient struct {
	c          *http.Client
	base, repo string
	token      string
}

func (r *registryClient) get(ctx context.Context, path, accept string) (*http.Response, error) {
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.base+"/v2/"+r.repo+path, nil)
		if err != nil {
			return nil, err
		}
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		if r.token != "" {
			req.Header.Set("Authorization", "Bearer "+r.token)
		}
		res, err := r.c.Do(req)
		if err != nil {
			return nil, err
		}
		if res.StatusCode == http.StatusUnauthorized && attempt == 0 {
			ch := res.Header.Get("WWW-Authenticate")
			res.Body.Close()
			if err := r.authenticate(ctx, ch); err != nil {
				return nil, err
			}
			continue
		}
		if res.StatusCode != http.StatusOK {
			res.Body.Close()
			return nil, fmt.Errorf("GET %s: %s", path, res.Status)
		}
		return res, nil
	}
}

func (r *registryClient) authenticate(ctx context.Context, challenge string) error {
	scheme, params, _ := strings.Cut(challenge, " ")
	if !strings.EqualFold(scheme, "Bearer") {
		return fmt.Errorf("registry asks for %q authentication", scheme)
	}
	p := map[string]string{}
	for _, kv := range strings.Split(params, ",") {
		if k, v, ok := strings.Cut(strings.TrimSpace(kv), "="); ok {
			p[strings.ToLower(k)] = strings.Trim(v, `"`)
		}
	}
	u, err := url.Parse(p["realm"])
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return fmt.Errorf("invalid token realm %q", p["realm"])
	}
	q := u.Query()
	if p["service"] != "" {
		q.Set("service", p["service"])
	}
	q.Set("scope", "repository:"+r.repo+":pull")
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	res, err := r.c.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("token: %s", res.Status)
	}
	var t struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&t); err != nil {
		return err
	}
	r.token = t.Token
	if r.token == "" {
		r.token = t.AccessToken
	}
	return nil
}

func (r *registryClient) getJSON(ctx context.Context, path, accept string, v any) error {
	res, err := r.get(ctx, path, accept)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	return json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(v)
}

// extract downloads the layer digest and writes only metadata.json and
// dbFile into dir, checking the digest over the whole stream.
func (r *registryClient) extract(ctx context.Context, digest, dir, dbFile string) error {
	res, err := r.get(ctx, "/blobs/"+digest, "")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	h := sha256.New()
	zr, err := gzip.NewReader(io.TeeReader(res.Body, h))
	if err != nil {
		return err
	}
	tr := tar.NewReader(zr)
	for {
		hd, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := filepath.Base(hd.Name)
		if hd.Typeflag != tar.TypeReg || (name != "metadata.json" && name != dbFile) {
			continue
		}
		if hd.Size > maxDBFile {
			return fmt.Errorf("%s is larger than %d bytes", name, int64(maxDBFile))
		}
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		_, err = io.Copy(f, io.LimitReader(tr, maxDBFile))
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
	}
	if _, err := io.Copy(io.Discard, zr); err != nil { // the rest of the stream, for the digest
		return err
	}
	io.Copy(h, res.Body)
	if got := "sha256:" + hex.EncodeToString(h.Sum(nil)); got != digest {
		return fmt.Errorf("layer digest %s, want %s", got, digest)
	}
	return nil
}
