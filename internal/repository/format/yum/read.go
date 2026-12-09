package yum

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"

	"rsg/internal/repository/format"
	"rsg/internal/repository/repo"
	"rsg/internal/repository/upstream"
	"rsg/internal/storage/asset"
)

type keyed[T any] struct {
	key string
	val T
}

// proxyState is a proxy's verified upstream repomd.xml.
type proxyState struct {
	sha256 string
	text   []byte
	data   []Data
}

// primaryIndex maps the locations a proxy's latest primary lists.
type primaryIndex struct {
	sha256 string
	pkgs   map[string]pkgRef
}

// genFiles is what a repository serves under repodata/.
type genFiles struct {
	repomd, asc []byte
	files       map[string][]byte // generated metadata (hosted, group)
}

// caches hold what is costly to rebuild, keyed by the state it was built
// from. Proxy entries are keyed by proxyKey, so changing the upstream keys
// or check drops everything verified with the old ones.
//   - repomd: a proxy's verified repomd.xml;
//   - primary: a proxy's latest primary, parsed;
//   - signed: a repository's signed repomd.xml (and generated files).
var caches = struct {
	mu      sync.Mutex
	repomd  map[string]keyed[*proxyState]
	primary map[string]*primaryIndex
	signed  map[int64]keyed[*genFiles]
}{repomd: map[string]keyed[*proxyState]{}, primary: map[string]*primaryIndex{}, signed: map[int64]keyed[*genFiles]{}}

// verifiedPackages remembers packages that passed VerifyPackage, by
// proxyKey and content hash.
var verifiedPackages sync.Map

// maxPrimary bounds a decompressed primary a proxy parses as a stream;
// maxGroupPrimary one a group reads into memory to copy its entries.
const (
	maxPrimary      = 4 << 30
	maxGroupPrimary = 512 << 20
)

// buildLocks make concurrent requests wait for one parse or render.
var buildLocks format.Locks

func proxyKey(l *repo.Repository) string {
	return strconv.FormatInt(l.ID, 10) + ":" + sha256hex([]byte(strings.Join(l.Signing.UpstreamKeys, "\n") + "|" + l.Signing.UpstreamCheck))[:16]
}

// byHash is where a proxy stores a metadata file, by its checksum.
func byHash(sum string) string { return "/.rsg/by-hash/" + sum }

// ascAsset is where a proxy stores the upstream signature of a repomd.xml,
// by that file's hash, so a signature never meets another version.
func ascAsset(sum string) string { return "/.rsg/repomd-asc/" + sum }

func upstreamKeys(l *repo.Repository) (keys openpgp.EntityList, err error) {
	for _, k := range l.Signing.UpstreamKeys {
		es, err := repo.ParsePGPKeys(k)
		if err != nil {
			return nil, err
		}
		keys = append(keys, es...)
	}
	return keys, nil
}

func unavailable(l *repo.Repository, reason string) error {
	return &upstream.Unavailable{Repo: l.Name, Reason: reason}
}

func notFound(err error) bool {
	return errors.Is(err, upstream.ErrNotFound) || errors.Is(err, upstream.ErrBlocked)
}

// proxyRepomd fetches and verifies a proxy's repomd.xml. The file and its
// signature are fetched separately, so a rejected pair is dropped and
// fetched once more before the proxy reports the upstream unavailable.
func proxyRepomd(ctx context.Context, svc *format.Services, l *repo.Repository) (*proxyState, error) {
	st, retry, err := fetchRepomd(ctx, svc, l)
	if retry {
		st, _, err = fetchRepomd(ctx, svc, l)
	}
	return st, err
}

func fetchRepomd(ctx context.Context, svc *format.Services, l *repo.Repository) (*proxyState, bool, error) {
	res, err := svc.Fetcher.Fetch(ctx, upstream.Request{Repo: l, Path: "/" + repomdPath, Kind: "metadata"})
	switch {
	case notFound(err):
		return nil, false, format.ErrNotFound
	case err != nil:
		return nil, false, err
	}
	a, pk := res.Asset, proxyKey(l)
	caches.mu.Lock()
	c, cached := caches.repomd[pk]
	caches.mu.Unlock()
	if cached && c.key == a.SHA256 {
		return c.val, false, nil
	}
	reject := func(reason string) (*proxyState, bool, error) {
		for _, p := range []string{a.Path, ascAsset(a.SHA256)} { // not kept as a stale copy
			if err := svc.Assets.Delete(ctx, l.ID, p); err != nil && !errors.Is(err, asset.ErrNotFound) {
				svc.Log.ErrorContext(ctx, "discarding rejected repomd.xml failed", "err", err)
			}
		}
		return nil, true, unavailable(l, "upstream repomd.xml rejected: "+reason)
	}
	text, err := svc.ReadAll(ctx, a)
	if err != nil {
		return nil, false, err
	}
	if l.Signing.UpstreamCheck != "packages" {
		keys, err := upstreamKeys(l)
		if err != nil {
			return nil, false, err
		}
		sres, err := svc.Fetcher.Fetch(ctx, upstream.Request{Repo: l, Path: ascAsset(a.SHA256), Kind: "artifact",
			URL: strings.TrimSuffix(l.Proxy.URL, "/") + "/" + repomdPath + ".asc"})
		switch {
		case notFound(err):
			return reject("repomd.xml.asc is missing; set the upstream check to packages for an upstream that signs only its packages")
		case err != nil:
			return nil, false, err
		}
		asc, err := svc.ReadAll(ctx, sres.Asset)
		if err != nil {
			return nil, false, err
		}
		if err := VerifyRepomd(text, asc, keys); err != nil {
			return reject(err.Error())
		}
	}
	data, err := ParseRepomd(text)
	if err != nil {
		return reject(err.Error())
	}
	st := &proxyState{sha256: a.SHA256, text: text, data: data}
	caches.mu.Lock()
	caches.repomd[pk] = keyed[*proxyState]{a.SHA256, st}
	caches.mu.Unlock()
	if cached { // an upstream update: drop the files the new repomd.xml no longer lists
		prune(ctx, svc, l, st)
	}
	return st, false, nil
}

// prune deletes a proxy's stored metadata files and signatures that st does not list.
func prune(ctx context.Context, svc *format.Services, l *repo.Repository, st *proxyState) {
	keep := map[string]bool{ascAsset(st.sha256): true}
	for _, d := range st.data {
		keep[byHash(d.SHA256)] = true
	}
	after := ""
	for {
		page, err := svc.Assets.List(ctx, l.ID, "/.rsg/", after, 500)
		if err != nil {
			svc.Log.WarnContext(ctx, "pruning old metadata failed", "repo", l.Name, "err", err)
			return
		}
		for _, a := range page {
			if !keep[a.Path] {
				if err := svc.Assets.Delete(ctx, l.ID, a.Path); err != nil && !errors.Is(err, asset.ErrNotFound) {
					svc.Log.WarnContext(ctx, "pruning old metadata failed", "repo", l.Name, "err", err)
				}
			}
		}
		if len(page) < 500 {
			return
		}
		after = page[len(page)-1].Path
	}
}

func digests(algo, sum string) upstream.Digests {
	if algo == "sha512" {
		return upstream.Digests{SHA512: sum}
	}
	return upstream.Digests{SHA256: sum}
}

// proxyMeta fetches a file the verified repomd.xml lists, checked against its checksum.
func proxyMeta(ctx context.Context, svc *format.Services, l *repo.Repository, st *proxyState, loc string) (*asset.Asset, error) {
	for _, d := range st.data {
		if d.Location != loc {
			continue
		}
		res, err := svc.Fetcher.Fetch(ctx, upstream.Request{Repo: l, Path: byHash(d.SHA256), Kind: "artifact",
			URL: strings.TrimSuffix(l.Proxy.URL, "/") + "/" + loc, Check: upstream.Check{Want: digests(d.Algo, d.SHA256)}})
		switch {
		case notFound(err):
			return nil, format.ErrNotFound
		case err != nil:
			return nil, err
		}
		return res.Asset, nil
	}
	return nil, format.ErrNotFound
}

// primaryOf returns the location and stored file of a proxy's primary.
func primaryOf(ctx context.Context, svc *format.Services, l *repo.Repository, st *proxyState) (string, *asset.Asset, error) {
	for _, d := range st.data {
		if d.Type == "primary" {
			a, err := proxyMeta(ctx, svc, l, st, d.Location)
			if errors.Is(err, format.ErrNotFound) {
				err = unavailable(l, "the primary metadata repomd.xml lists is missing upstream")
			}
			return d.Location, a, err
		}
	}
	return "", nil, unavailable(l, "upstream repomd.xml lists no primary metadata")
}

// openPrimary decompresses a stored primary.
func openPrimary(ctx context.Context, svc *format.Services, l *repo.Repository, loc string, a *asset.Asset) (io.Reader, func(), error) {
	rc, err := svc.Assets.Open(ctx, a)
	if err != nil {
		return nil, nil, err
	}
	r, done, err := decompressor(loc, rc)
	if err != nil {
		rc.Close()
		return nil, nil, unavailable(l, loc+": "+err.Error())
	}
	return io.LimitReader(r, maxPrimary), func() { done(); rc.Close() }, nil
}

// proxyPrimary parses a proxy's latest primary into its location map.
func proxyPrimary(ctx context.Context, svc *format.Services, l *repo.Repository) (*primaryIndex, error) {
	st, err := proxyRepomd(ctx, svc, l)
	if err != nil {
		return nil, err
	}
	loc, a, err := primaryOf(ctx, svc, l, st)
	if err != nil {
		return nil, err
	}
	pk := proxyKey(l)
	cachedPrimary := func() *primaryIndex {
		caches.mu.Lock()
		defer caches.mu.Unlock()
		if pi := caches.primary[pk]; pi != nil && pi.sha256 == a.SHA256 {
			return pi
		}
		return nil
	}
	if pi := cachedPrimary(); pi != nil {
		return pi, nil
	}
	defer buildLocks.Lock("primary:" + pk)()
	if pi := cachedPrimary(); pi != nil {
		return pi, nil
	}
	r, done, err := openPrimary(ctx, svc, l, loc, a)
	if err != nil {
		return nil, err
	}
	defer done()
	pi := &primaryIndex{sha256: a.SHA256, pkgs: map[string]pkgRef{}}
	if err := scanPrimary(r, nil, func(loc string, ref pkgRef, _ []byte) { pi.pkgs[loc] = ref }); err != nil {
		return nil, unavailable(l, loc+": "+err.Error())
	}
	caches.mu.Lock()
	caches.primary[pk] = pi // ponytail: each proxy's latest primary map stays in memory
	caches.mu.Unlock()
	return pi, nil
}

func (r pkgRef) coord() asset.Coord {
	return asset.Coord{Namespace: r.arch, Name: r.name, Version: r.evr()}
}

func (r pkgRef) evr() string {
	v := r.ver + "-" + r.rel
	if r.epoch != "0" && r.epoch != "" {
		v = r.epoch + ":" + v
	}
	return v
}

// leafPackage finds a package in one leaf. A proxy serves only locations
// its verified primary lists, checked against the listed checksum and, in
// packages mode, the package's own signature.
func leafPackage(ctx context.Context, svc *format.Services, l *repo.Repository, loc string) (*asset.Asset, asset.Coord, error) {
	if l.Type == "hosted" {
		es, _, err := loadIndex(ctx, svc, l)
		if err != nil {
			return nil, asset.Coord{}, err
		}
		for _, e := range es {
			if e.Location == loc {
				a, err := svc.Assets.Get(ctx, l.ID, "/"+loc)
				if errors.Is(err, asset.ErrNotFound) {
					err = format.ErrNotFound
				}
				return a, e.coord(), err
			}
		}
		return nil, asset.Coord{}, format.ErrNotFound
	}
	pi, err := proxyPrimary(ctx, svc, l)
	if err != nil {
		return nil, asset.Coord{}, err
	}
	ref, ok := pi.pkgs[loc]
	if !ok {
		return nil, asset.Coord{}, format.ErrNotFound
	}
	a, err := proxyPackage(ctx, svc, l, loc, ref)
	return a, ref.coord(), err
}

func proxyPackage(ctx context.Context, svc *format.Services, l *repo.Repository, loc string, ref pkgRef) (*asset.Asset, error) {
	a, err := fetchPackage(ctx, svc, l, loc, ref)
	if err != nil {
		return nil, err
	}
	if ref.algo == "sha256" && a.SHA256 != ref.sum { // re-published under the same name: fetch the listed file
		if err := svc.Assets.Delete(ctx, l.ID, a.Path); err != nil && !errors.Is(err, asset.ErrNotFound) {
			return nil, err
		}
		if a, err = fetchPackage(ctx, svc, l, loc, ref); err != nil {
			return nil, err
		}
	}
	if l.Signing.UpstreamCheck != "packages" {
		return a, nil
	}
	memo := proxyKey(l) + "/" + loc + "/" + a.SHA256 // the name check depends on the location
	if _, ok := verifiedPackages.Load(memo); ok {
		return a, nil
	}
	keys, err := upstreamKeys(l)
	if err != nil {
		return nil, err
	}
	rc, err := svc.Assets.Open(ctx, a)
	if err != nil {
		return nil, err
	}
	verr := VerifyPackage(rc, keys, ref)
	rc.Close()
	if verr != nil {
		if err := svc.Assets.Delete(ctx, l.ID, a.Path); err != nil && !errors.Is(err, asset.ErrNotFound) {
			svc.Log.ErrorContext(ctx, "discarding a rejected package failed", "err", err)
		}
		return nil, unavailable(l, loc+": "+verr.Error())
	}
	verifiedPackages.Store(memo, true)
	return a, nil
}

func fetchPackage(ctx context.Context, svc *format.Services, l *repo.Repository, loc string, ref pkgRef) (*asset.Asset, error) {
	res, err := svc.Fetcher.Fetch(ctx, upstream.Request{Repo: l, Path: "/" + loc, Kind: "artifact",
		Coord: ptr(ref.coord()),
		Check: upstream.Check{Want: digests(ref.algo, ref.sum)}})
	switch {
	case notFound(err):
		return nil, format.ErrNotFound
	case err != nil:
		return nil, err
	}
	return res.Asset, nil
}

// leafSource is one leaf's part of a generated repository.
type leafSource struct {
	hosted  []entry
	changed time.Time
	l       *repo.Repository
	loc     string // proxy: primary location and file
	primary *asset.Asset
}

// generated renders and signs the metadata of a hosted or group repository.
// Hosted repositories list primary, filelists and other; groups list primary
// only, members' entries copied unchanged, the first member winning a location.
func generated(ctx context.Context, svc *format.Services, rp *repo.Repository) (*genFiles, error) {
	leaves, err := svc.Leaves(ctx, rp)
	if err != nil {
		return nil, err
	}
	state := rp.Signing.Key
	var srcs []leafSource
	var unavail error
	for _, l := range leaves {
		if l.Type == "hosted" {
			es, a, err := loadIndex(ctx, svc, l)
			if err != nil {
				return nil, err
			}
			s, changed := "empty", time.Time{}
			if a != nil {
				s, changed = a.SHA256, a.LastVerified
			}
			state += "|" + strconv.FormatInt(l.ID, 10) + ":" + s
			srcs = append(srcs, leafSource{hosted: es, changed: changed})
			continue
		}
		st, err := proxyRepomd(ctx, svc, l)
		var loc string
		var a *asset.Asset
		if err == nil {
			loc, a, err = primaryOf(ctx, svc, l, st)
		}
		switch {
		case errors.Is(err, format.ErrNotFound):
			continue
		case errors.Is(err, format.ErrUnavailable):
			unavail = errors.Join(unavail, err)
			continue
		case err != nil:
			return nil, err
		}
		state += "|" + proxyKey(l) + ":" + a.SHA256
		srcs = append(srcs, leafSource{l: l, loc: loc, primary: a, changed: a.CreatedAt})
	}
	if len(srcs) == 0 && unavail != nil {
		return nil, unavail
	}
	if g := cachedSigned(rp.ID, state); g != nil {
		return g, nil
	}
	defer buildLocks.Lock("signed:" + strconv.FormatInt(rp.ID, 10))()
	if g := cachedSigned(rp.ID, state); g != nil {
		return g, nil
	}
	revision := time.Unix(0, 0) // the newest change, so a render is the same whenever it happens
	for _, s := range srcs {
		if s.changed.After(revision) {
			revision = s.changed
		}
	}
	seen := map[string]bool{}
	var prim, fl, oth []string
	for _, s := range srcs {
		if s.l == nil {
			for _, e := range s.hosted {
				if !seen[e.Location] {
					seen[e.Location] = true
					prim, fl, oth = append(prim, e.Primary), append(fl, e.Filelists), append(oth, e.Other)
				}
			}
			continue
		}
		r, done, err := openPrimary(ctx, svc, s.l, s.loc, s.primary)
		if err != nil {
			return nil, err
		}
		raw, err := io.ReadAll(io.LimitReader(r, maxGroupPrimary+1))
		done()
		if err == nil && len(raw) > maxGroupPrimary {
			err = errors.New("over 512 MiB uncompressed, too large to merge into a group")
		}
		if err != nil {
			return nil, unavailable(s.l, s.loc+": "+err.Error())
		}
		err = scanPrimary(bytes.NewReader(raw), raw, func(loc string, _ pkgRef, chunk []byte) {
			if !seen[loc] {
				seen[loc] = true
				prim = append(prim, string(chunk)+"\n")
			}
		})
		if err != nil {
			return nil, unavailable(s.l, s.loc+": "+err.Error())
		}
	}
	type doc struct {
		typ     string
		entries []string
	}
	docs := []doc{{"primary", prim}}
	if rp.Type == "hosted" {
		docs = append(docs, doc{"filelists", fl}, doc{"other", oth})
	}
	g := &genFiles{files: map[string][]byte{}}
	var mfs []MetaFile
	for _, d := range docs {
		open := Wrap(d.typ, d.entries)
		body := gz(open)
		loc := "repodata/" + sha256hex(body) + "-" + d.typ + ".xml.gz"
		mfs = append(mfs, MetaFile{Type: d.typ, Location: loc, Body: body, Open: open})
		g.files[loc] = body
	}
	g.repomd = RenderRepomd(mfs, revision)
	key, err := svc.SigningKey(ctx, rp.Signing.Key)
	if err != nil {
		return nil, err
	}
	if g.asc, err = Sign(g.repomd, key); err != nil {
		return nil, err
	}
	caches.mu.Lock()
	caches.signed[rp.ID] = keyed[*genFiles]{state, g}
	caches.mu.Unlock()
	return g, nil
}

func cachedSigned(id int64, state string) *genFiles {
	caches.mu.Lock()
	defer caches.mu.Unlock()
	if c, ok := caches.signed[id]; ok && c.key == state {
		return c.val
	}
	return nil
}

func ptr[T any](v T) *T { return &v }

// proxySigned is a proxy's upstream repomd.xml with the proxy's own signature.
func proxySigned(ctx context.Context, svc *format.Services, rp *repo.Repository, st *proxyState) (*genFiles, error) {
	state := rp.Signing.Key + "|" + st.sha256
	if g := cachedSigned(rp.ID, state); g != nil {
		return g, nil
	}
	key, err := svc.SigningKey(ctx, rp.Signing.Key)
	if err != nil {
		return nil, err
	}
	asc, err := Sign(st.text, key)
	if err != nil {
		return nil, err
	}
	g := &genFiles{repomd: st.text, asc: asc}
	caches.mu.Lock()
	caches.signed[rp.ID] = keyed[*genFiles]{state, g}
	caches.mu.Unlock()
	return g, nil
}

func serveRepomd(rc *format.RequestContext, asc bool, w http.ResponseWriter, r *http.Request) {
	ctx, svc, rp := r.Context(), rc.Svc, rc.Repo
	var g *genFiles
	var err error
	if rp.Type == "proxy" {
		var st *proxyState
		if st, err = proxyRepomd(ctx, svc, rp); err == nil {
			g, err = proxySigned(ctx, svc, rp, st)
		}
	} else {
		g, err = generated(ctx, svc, rp)
	}
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	b, ct := g.repomd, "application/xml"
	if asc {
		b, ct = g.asc, "application/pgp-signature"
	}
	format.ServeBytes(w, r, ct, sha256hex(b), time.Now(), b)
}

func serveMeta(rc *format.RequestContext, p string, w http.ResponseWriter, r *http.Request) {
	ctx, svc, rp := r.Context(), rc.Svc, rc.Repo
	if rp.Type != "proxy" {
		g, err := generated(ctx, svc, rp)
		if err != nil {
			svc.WriteError(w, r, err)
			return
		}
		b, ok := g.files[p]
		if !ok {
			svc.WriteError(w, r, format.ErrNotFound)
			return
		}
		format.ServeBytes(w, r, contentType(p), sha256hex(b), time.Now(), b)
		return
	}
	st, err := proxyRepomd(ctx, svc, rp)
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	a, err := proxyMeta(ctx, svc, rp, st, p)
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	svc.ServeAsset(w, r, rc, rp, a)
}

func servePackage(rc *format.RequestContext, loc string, w http.ResponseWriter, r *http.Request) {
	ctx, svc := r.Context(), rc.Svc
	leaves, err := svc.Leaves(ctx, rc.Repo)
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	var unavail error
	for _, l := range leaves {
		a, c, err := leafPackage(ctx, svc, l, loc)
		switch {
		case errors.Is(err, format.ErrUnavailable):
			unavail = errors.Join(unavail, err)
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
	if unavail != nil {
		svc.WriteError(w, r, unavail)
		return
	}
	svc.WriteError(w, r, format.ErrNotFound)
}
