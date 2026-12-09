package apk

import (
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"rsg/internal/repository/format"
	"rsg/internal/repository/repo"
	"rsg/internal/repository/upstream"
	"rsg/internal/security/authz"
	"rsg/internal/storage/asset"
)

var startTime = time.Now()

// verifiedPackages holds "<sha256> <C:>" of proxied packages whose control
// part matched (ponytail: unbounded, one short string per cached package).
var verifiedPackages sync.Map

type keyed[T any] struct {
	key string
	val T
}

// caches keep what indexes cost: the verified, parsed upstream records per
// proxy and architecture (by the stored copy's sha256), and the signed
// archive per repository and architecture (by the leaves' state).
var caches = struct {
	mu       sync.Mutex
	records  map[string]keyed[[]Record]
	archives map[string]keyed[[]byte]
}{records: map[string]keyed[[]Record]{}, archives: map[string]keyed[[]byte]{}}

func cached[T any](m map[string]keyed[T], id, key string) (T, bool) {
	caches.mu.Lock()
	defer caches.mu.Unlock()
	c, ok := m[id]
	return c.val, ok && c.key == key
}

func remember[T any](m map[string]keyed[T], id, key string, v T) {
	caches.mu.Lock()
	m[id] = keyed[T]{key, v}
	caches.mu.Unlock()
}

// leafRecords returns a leaf's records for arch and a string that changes
// when they do. Hosted leaves add their noarch records.
func leafRecords(ctx context.Context, svc *format.Services, l *repo.Repository, arch string) ([]Record, string, error) {
	if l.Type == "hosted" {
		var out []Record
		state := ""
		for _, a := range []string{arch, "noarch"} {
			if a == "noarch" && arch == "noarch" {
				break
			}
			rs, as, err := loadText(ctx, svc, l, a)
			if err != nil {
				return nil, "", err
			}
			if as == nil {
				continue
			}
			state += as.SHA256
			for _, rec := range rs {
				if a == "noarch" { // listed with the index's architecture, as clients fetch /<A>/<file>
					rec = append(Record{}, rec...)
					for i := range rec {
						if rec[i].K == "A" {
							rec[i].V = arch
						}
					}
				}
				out = append(out, rec)
			}
		}
		return out, state, nil
	}
	res, err := svc.Fetcher.Fetch(ctx, upstream.Request{Repo: l, Path: "/" + arch + "/" + indexFile, Kind: "metadata"})
	switch {
	case errors.Is(err, upstream.ErrNotFound), errors.Is(err, upstream.ErrBlocked):
		return nil, "", nil
	case err != nil:
		return nil, "", err
	}
	// Keyed by the upstream keys too: removing a key takes effect at once.
	id := strconv.FormatInt(l.ID, 10) + "/" + arch
	verifiedAs := res.Asset.SHA256 + "|" + strings.Join(l.Signing.UpstreamKeys, "\n")
	if rs, ok := cached(caches.records, id, verifiedAs); ok {
		return rs, res.Asset.SHA256, nil
	}
	b, err := svc.ReadAll(ctx, res.Asset)
	if err != nil {
		return nil, "", err
	}
	var keys []*rsa.PublicKey
	for _, p := range l.Signing.UpstreamKeys {
		if k, err := repo.ParsePublicKey(p); err == nil {
			keys = append(keys, k)
		}
	}
	_, text, err := ReadArchive(b, keys)
	if err != nil {
		if err := svc.Assets.Delete(ctx, l.ID, "/"+arch+"/"+indexFile); err != nil { // not kept as a stale copy
			svc.Log.ErrorContext(ctx, "discarding rejected index failed", "err", err)
		}
		return nil, "", &upstream.Unavailable{Repo: l.Name, Reason: "upstream index rejected: " + err.Error()}
	}
	rs := ParseText(text)
	remember(caches.records, id, verifiedAs, rs)
	return rs, res.Asset.SHA256, nil
}

// coordOf is a package's component: namespace = origin (the source
// package advisories name, spec 044), name = package.
func coordOf(rec Record) asset.Coord {
	o := rec.Get("o")
	if o == "" {
		o = rec.Get("P")
	}
	return asset.Coord{Namespace: o, Name: rec.Get("P"), Version: rec.Get("V")}
}

func ptr[T any](v T) *T { return &v }

func visible(rc *format.RequestContext, path string) bool {
	p := authz.Perm{Type: "repo", Format: rc.Repo.Format, Repo: rc.Repo.Name, Action: "read", Path: path}
	if rc.Principal.Can(p) {
		return true
	}
	p.Action = "browse"
	return rc.Principal.Can(p)
}

// serveIndex merges the leaves' records (the first leaf wins for a
// package file) and signs the result with the repository's key.
func serveIndex(rc *format.RequestContext, arch string, w http.ResponseWriter, r *http.Request) {
	ctx, svc := r.Context(), rc.Svc
	leaves, err := svc.Leaves(ctx, rc.Repo)
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	var merged []Record
	seen := map[string]bool{}
	state := rc.Repo.Signing.Key
	var unavailable error
	served := false
	for _, l := range leaves {
		rs, st, err := leafRecords(ctx, svc, l, arch)
		if errors.Is(err, format.ErrUnavailable) {
			unavailable = errors.Join(unavailable, err)
			continue
		}
		if err != nil {
			svc.WriteError(w, r, err)
			return
		}
		served, state = true, state+"|"+strconv.FormatInt(l.ID, 10)+":"+st
		for _, rec := range rs {
			if f := rec.File(); !seen[f] {
				seen[f] = true
				merged = append(merged, rec)
			}
		}
	}
	if !served && unavailable != nil {
		svc.WriteError(w, r, unavailable)
		return
	}
	shown := merged[:0:0]
	for _, rec := range merged {
		if visible(rc, "/"+arch+"/"+rec.File()) {
			shown = append(shown, rec)
		}
	}
	id := strconv.FormatInt(rc.Repo.ID, 10) + "/" + arch
	b, ok := cached(caches.archives, id, state)
	if !ok || len(shown) != len(merged) {
		key, err := svc.SigningKey(ctx, rc.Repo.Signing.Key)
		if err != nil {
			svc.WriteError(w, r, err)
			return
		}
		if key.RSA == nil {
			svc.WriteError(w, r, errors.New("signing key "+rc.Repo.Signing.Key+" is not an RSA key"))
			return
		}
		if b, err = WriteArchive(rc.Repo.Name+" "+arch, RenderText(shown), key.RSA, keyFile(rc.Repo.Signing.Key)); err != nil {
			svc.WriteError(w, r, err)
			return
		}
		if len(shown) == len(merged) {
			remember(caches.archives, id, state, b)
		}
	}
	sum := sha256.Sum256(b)
	format.ServeBytes(w, r, "application/gzip", hex.EncodeToString(sum[:]), time.Now(), b)
}

// leafPackage finds a package in one leaf, with its component. A proxy
// fetches it from the same path upstream and checks its control part
// against the verified index.
func leafPackage(ctx context.Context, svc *format.Services, l *repo.Repository, arch, file string) (*asset.Asset, asset.Coord, error) {
	a, rec, err := leafFile(ctx, svc, l, arch, file)
	if err != nil {
		return nil, asset.Coord{}, err
	}
	return a, coordOf(rec), nil
}

func leafFile(ctx context.Context, svc *format.Services, l *repo.Repository, arch, file string) (*asset.Asset, Record, error) {
	rs, _, err := leafRecords(ctx, svc, l, arch)
	if err != nil {
		return nil, nil, err
	}
	var rec Record
	for _, x := range rs {
		if x.File() == file {
			rec = x
		}
	}
	if rec == nil {
		return nil, nil, format.ErrNotFound
	}
	if l.Type == "hosted" {
		for _, a := range []string{arch, "noarch"} {
			got, err := svc.Assets.Get(ctx, l.ID, "/"+a+"/"+file)
			if err == nil || !errors.Is(err, asset.ErrNotFound) {
				return got, rec, err
			}
		}
		return nil, nil, format.ErrNotFound
	}
	path := "/" + arch + "/" + file
	res, err := svc.Fetcher.Fetch(ctx, upstream.Request{Repo: l, Path: path, Kind: "artifact", Coord: ptr(coordOf(rec))})
	switch {
	case errors.Is(err, upstream.ErrNotFound), errors.Is(err, upstream.ErrBlocked):
		return nil, nil, format.ErrNotFound
	case err != nil:
		return nil, nil, err
	}
	checked := res.Asset.SHA256 + " " + rec.Get("C")
	if _, ok := verifiedPackages.Load(checked); ok {
		return res.Asset, rec, nil
	}
	body, err := svc.Assets.Open(ctx, res.Asset)
	if err != nil {
		return nil, nil, err
	}
	head, err := io.ReadAll(io.LimitReader(body, 32<<20)) // signature and control members come first
	body.Close()
	if err != nil {
		return nil, nil, err
	}
	if !ControlMatches(head, rec.Get("C")) {
		svc.Log.WarnContext(ctx, "upstream package does not match its index checksum; discarded", "repo", l.Name, "path", path)
		if err := svc.Assets.Delete(ctx, l.ID, path); err != nil {
			svc.Log.ErrorContext(ctx, "discarding mismatched package failed", "err", err)
		}
		return nil, nil, &upstream.Unavailable{Repo: l.Name, Reason: "package does not match its index checksum"}
	}
	verifiedPackages.Store(checked, true)
	return res.Asset, rec, nil
}

func servePackage(rc *format.RequestContext, arch, file string, w http.ResponseWriter, r *http.Request) {
	ctx, svc := r.Context(), rc.Svc
	leaves, err := svc.Leaves(ctx, rc.Repo)
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	var unavailable error
	for _, l := range leaves {
		a, c, err := leafPackage(ctx, svc, l, arch, file)
		switch {
		case errors.Is(err, format.ErrUnavailable):
			unavailable = errors.Join(unavailable, err)
			continue
		case errors.Is(err, format.ErrNotFound):
			continue
		case err != nil:
			svc.WriteError(w, r, err)
			return
		}
		if svc.Permit(w, r, rc, l, c) {
			svc.ServeAsset(w, r, rc, l, a)
		}
		return
	}
	if unavailable != nil {
		svc.WriteError(w, r, unavailable)
		return
	}
	svc.WriteError(w, r, format.ErrNotFound)
}
