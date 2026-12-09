package apt

import (
	"context"
	"errors"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"

	"rsg/internal/repository/format"
	"rsg/internal/repository/repo"
	"rsg/internal/repository/upstream"
	"rsg/internal/security/signing"
	"rsg/internal/storage/asset"
)

type keyed[T any] struct {
	key string
	val T
}

// debEntry is what a verified Packages index says about one package file.
type debEntry struct {
	sha256 string
	coord  asset.Coord
}

// coordOf is a package's component: namespace = source package (what
// advisories name, spec 044), name = package.
func coordOf(p Paragraph) asset.Coord {
	src, _, _ := strings.Cut(p.Get("Source"), " ") // "name (version)" when the versions differ
	if src == "" {
		src = p.Get("Package")
	}
	return asset.Coord{Namespace: src, Name: p.Get("Package"), Version: p.Get("Version")}
}

// index is a parsed, verified Packages index of a proxy.
type index struct {
	sha256 string
	ps     []Paragraph
	debs   map[string]debEntry // Filename → entry
}

// caches hold what is costly to rebuild, each entry keyed by the state it
// was built from. Proxy entries are keyed by proxyKey, so changing the
// upstream keys drops everything verified with the old ones.
//   - releases: a proxy's verified upstream Release per InRelease path;
//   - indexes: a proxy's parsed Packages, per index name (a new version replaces the old);
//   - signed: a repository's signed Release (and generated files) per suite.
var caches = struct {
	mu       sync.Mutex
	releases map[string]keyed[*Release]
	indexes  map[string]map[string]*index
	signed   map[string]keyed[*suiteFiles]
}{releases: map[string]keyed[*Release]{}, indexes: map[string]map[string]*index{}, signed: map[string]keyed[*suiteFiles]{}}

// proxyKey identifies a proxy and the upstream keys its content was verified with.
func proxyKey(l *repo.Repository) string {
	return strconv.FormatInt(l.ID, 10) + ":" + sha256hex([]byte(strings.Join(l.Signing.UpstreamKeys, "\n")))[:16]
}

// suiteFiles is what a repository serves under dists/<suite>/.
type suiteFiles struct {
	signed *Signed
	files  map[string][]byte // generated indexes (hosted, group)
}

func distsAsset(suite, name string) string { return "/dists/" + suite + "/" + name }

// byHashAsset is where a proxy stores an index file: by its hash, so a
// newer Release never meets an older file.
func byHashAsset(suite, name, sum string) string {
	return "/dists/" + suite + "/" + path.Dir(name) + "/by-hash/SHA256/" + sum
}

// proxyRelease fetches and verifies a proxy's upstream InRelease. ok is
// false when the upstream has no such suite.
func proxyRelease(ctx context.Context, svc *format.Services, l *repo.Repository, suite string) (*Release, string, bool, error) {
	res, err := svc.Fetcher.Fetch(ctx, upstream.Request{Repo: l, Path: distsAsset(suite, "InRelease"), Kind: "metadata"})
	switch {
	case errors.Is(err, upstream.ErrNotFound), errors.Is(err, upstream.ErrBlocked):
		return nil, "", false, nil
	case err != nil:
		return nil, "", false, err
	}
	rel, err := verifiedRelease(ctx, svc, l, res.Asset)
	if err != nil {
		return nil, "", false, err
	}
	return rel, res.Asset.SHA256, true, nil
}

func verifiedRelease(ctx context.Context, svc *format.Services, l *repo.Repository, a *asset.Asset) (*Release, error) {
	id := proxyKey(l) + a.Path
	caches.mu.Lock()
	c, cached := caches.releases[id]
	caches.mu.Unlock()
	if cached && c.key == a.SHA256 {
		return c.val, nil
	}
	b, err := svc.ReadAll(ctx, a)
	if err != nil {
		return nil, err
	}
	var rel *Release
	keys, err := upstreamKeys(l)
	if err == nil {
		var text []byte
		if text, err = VerifyInRelease(b, keys); err == nil {
			rel, err = ParseRelease(text)
		}
	}
	if err != nil {
		if err := svc.Assets.Delete(ctx, l.ID, a.Path); err != nil { // not kept as a stale copy
			svc.Log.ErrorContext(ctx, "discarding rejected InRelease failed", "err", err)
		}
		return nil, &upstream.Unavailable{Repo: l.Name, Reason: "upstream InRelease rejected: " + err.Error()}
	}
	caches.mu.Lock()
	caches.releases[id] = keyed[*Release]{a.SHA256, rel}
	caches.mu.Unlock()
	if cached { // an upstream update: drop the index files the new Release no longer lists
		prune(ctx, svc, l, strings.TrimSuffix(a.Path, "InRelease"), rel)
	}
	return rel, nil
}

// prune deletes the stored by-hash index files under dir (a suite) that
// rel does not list.
func prune(ctx context.Context, svc *format.Services, l *repo.Repository, dir string, rel *Release) {
	keep := map[string]bool{}
	for _, fh := range rel.Files {
		keep[fh.SHA256] = true
	}
	err := eachAsset(ctx, svc, l, dir, func(a *asset.Asset) error {
		if m := byHashRE.FindStringSubmatch(a.Path); m != nil && !keep[m[2]] {
			return svc.Assets.Delete(ctx, l.ID, a.Path)
		}
		return nil
	})
	if err != nil {
		svc.Log.WarnContext(ctx, "pruning old index files failed", "repo", l.Name, "err", err)
	}
}

// eachAsset calls fn for every stored asset of l under prefix.
func eachAsset(ctx context.Context, svc *format.Services, l *repo.Repository, prefix string, fn func(*asset.Asset) error) error {
	after := ""
	for {
		page, err := svc.Assets.List(ctx, l.ID, prefix, after, 500)
		if err != nil {
			return err
		}
		for _, a := range page {
			if err := fn(a); err != nil && !errors.Is(err, asset.ErrNotFound) {
				return err
			}
		}
		if len(page) < 500 {
			return nil
		}
		after = page[len(page)-1].Path
	}
}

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

// proxyIndex fetches an index file the verified Release lists, checked
// against its hash; Packages indexes are parsed into the proxy's package map.
func proxyIndex(ctx context.Context, svc *format.Services, l *repo.Repository, suite, name string, rel *Release) (*asset.Asset, error) {
	fh, ok := rel.Files[name]
	if !ok {
		return nil, format.ErrNotFound
	}
	base := strings.TrimSuffix(l.Proxy.URL, "/")
	stored := byHashAsset(suite, name, fh.SHA256)
	url := base + distsAsset(suite, name)
	if rel.ByHash {
		url = base + stored
	}
	res, err := svc.Fetcher.Fetch(ctx, upstream.Request{Repo: l, Path: stored, Kind: "artifact", URL: url,
		Check: upstream.Check{Want: upstream.Digests{SHA256: fh.SHA256}}})
	switch {
	case errors.Is(err, upstream.ErrNotFound), errors.Is(err, upstream.ErrBlocked):
		return nil, format.ErrNotFound
	case err != nil:
		return nil, err
	}
	if packagesRE.MatchString(name) {
		if _, err := proxyPackages(ctx, svc, l, suite+"/"+name, res.Asset); err != nil {
			return nil, err
		}
	}
	return res.Asset, nil
}

var packagesRE = regexp.MustCompile(`(^|/)binary-[a-z0-9-]+/Packages(\.gz|\.xz)?$`)

// proxyPackages parses a verified Packages index (named <suite>/<path>)
// once per version, replacing the previous version of that index.
func proxyPackages(ctx context.Context, svc *format.Services, l *repo.Repository, name string, a *asset.Asset) ([]Paragraph, error) {
	pk := proxyKey(l)
	caches.mu.Lock()
	ix := caches.indexes[pk][name]
	caches.mu.Unlock()
	if ix != nil && ix.sha256 == a.SHA256 {
		return ix.ps, nil
	}
	b, err := svc.ReadAll(ctx, a)
	if err != nil {
		return nil, err
	}
	if b, err = decompress(name, b, maxIndex); err != nil {
		return nil, &upstream.Unavailable{Repo: l.Name, Reason: name + ": " + err.Error()}
	}
	ix = &index{sha256: a.SHA256, ps: ParseParagraphs(b), debs: map[string]debEntry{}}
	for _, p := range ix.ps {
		if f, sum := p.Get("Filename"), strings.ToLower(p.Get("SHA256")); f != "" && len(sum) == 64 {
			ix.debs[f] = debEntry{sum, coordOf(p)}
		}
	}
	caches.mu.Lock()
	defer caches.mu.Unlock()
	if caches.indexes[pk] == nil {
		caches.indexes[pk] = map[string]*index{}
	}
	caches.indexes[pk][name] = ix // ponytail: the latest version of each index a proxy served stays in memory
	return ix.ps, nil
}

// proxyDeb returns the index entry of a package a proxy may serve. After a
// restart the map is rebuilt from the stored InRelease files and indexes.
func proxyDeb(ctx context.Context, svc *format.Services, l *repo.Repository, file string) (debEntry, error) {
	lookup := func() (debEntry, bool) {
		caches.mu.Lock()
		defer caches.mu.Unlock()
		for _, ix := range caches.indexes[proxyKey(l)] {
			if e, ok := ix.debs[file]; ok {
				return e, true
			}
		}
		return debEntry{}, false
	}
	if e, ok := lookup(); ok {
		return e, nil
	}
	var releases []*asset.Asset
	if err := eachAsset(ctx, svc, l, "/dists/", func(a *asset.Asset) error {
		if strings.HasSuffix(a.Path, "/InRelease") {
			releases = append(releases, a)
		}
		return nil
	}); err != nil {
		return debEntry{}, err
	}
	for _, a := range releases {
		suite, rest, ok := distsPath(strings.TrimPrefix(a.Path, "/"))
		if !ok || rest != "InRelease" {
			continue
		}
		rel, err := verifiedRelease(ctx, svc, l, a)
		if err != nil {
			continue
		}
		for name, fh := range rel.Files {
			if !packagesRE.MatchString(name) {
				continue
			}
			if ia, err := svc.Assets.Get(ctx, l.ID, byHashAsset(suite, name, fh.SHA256)); err == nil {
				if _, err := proxyPackages(ctx, svc, l, suite+"/"+name, ia); err != nil {
					return debEntry{}, err
				}
			}
		}
	}
	if e, ok := lookup(); ok {
		return e, nil
	}
	return debEntry{}, format.ErrNotFound
}

// leafSuite returns a leaf's Packages entries for a suite by component, for
// archs, and a string that changes when they do. ok is false when the leaf
// does not serve the suite.
func leafSuite(ctx context.Context, svc *format.Services, l *repo.Repository, suite string, archs []string) (map[string][]Paragraph, string, bool, error) {
	if l.Type == "hosted" {
		if l.Apt == nil || l.Apt.Distribution != suite {
			return nil, "", false, nil
		}
		ps, a, err := loadIndex(ctx, svc, l)
		if err != nil {
			return nil, "", false, err
		}
		state := "empty"
		if a != nil {
			state = a.SHA256
		}
		return map[string][]Paragraph{"main": ps}, state, true, nil
	}
	rel, state, ok, err := proxyRelease(ctx, svc, l, suite)
	if err != nil || !ok {
		return nil, "", ok, err
	}
	out := map[string][]Paragraph{}
	for _, comp := range rel.Components {
		out[comp] = nil
		for _, arch := range archs {
			dir := comp + "/binary-" + arch + "/Packages"
			for _, name := range []string{dir + ".gz", dir + ".xz", dir} {
				if _, listed := rel.Files[name]; !listed {
					continue
				}
				a, err := proxyIndex(ctx, svc, l, suite, name, rel)
				if errors.Is(err, format.ErrNotFound) { // listed but not on the upstream: try the next form
					continue
				}
				if err != nil {
					return nil, "", false, err
				}
				ps, err := proxyPackages(ctx, svc, l, suite+"/"+name, a)
				if err != nil {
					return nil, "", false, err
				}
				out[comp] = append(out[comp], ps...)
				break
			}
		}
	}
	return out, state, true, nil
}

// generated renders and signs the indexes of a hosted or group repository
// for a suite; nil when no leaf serves it.
func generated(ctx context.Context, svc *format.Services, rp *repo.Repository, suite string) (*suiteFiles, error) {
	leaves, err := svc.Leaves(ctx, rp)
	if err != nil {
		return nil, err
	}
	archs := rp.Apt.Architectures
	comps := map[string][]Paragraph{}
	seen := map[string]bool{}
	state := rp.Signing.Key + "|" + strings.Join(archs, ",")
	var unavailable error
	served := false
	for _, l := range leaves {
		byComp, st, ok, err := leafSuite(ctx, svc, l, suite, archs)
		if errors.Is(err, format.ErrUnavailable) {
			unavailable = errors.Join(unavailable, err)
			continue
		}
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		served, state = true, state+"|"+strconv.FormatInt(l.ID, 10)+":"+st
		for _, comp := range sortedKeys(byComp) {
			if _, ok := comps[comp]; !ok {
				comps[comp] = nil
			}
			for _, p := range byComp[comp] {
				if f := p.Get("Filename"); f != "" && !seen[f] {
					seen[f] = true
					comps[comp] = append(comps[comp], p)
				}
			}
		}
	}
	if !served {
		if unavailable != nil {
			return nil, unavailable
		}
		return nil, nil
	}
	id := strconv.FormatInt(rp.ID, 10) + "/" + suite
	caches.mu.Lock()
	c, ok := caches.signed[id]
	caches.mu.Unlock()
	if ok && c.key == state {
		return c.val, nil
	}
	files := map[string][]byte{}
	for comp, ps := range comps {
		for _, arch := range archs {
			var sel []Paragraph
			for _, p := range ps {
				if a := p.Get("Architecture"); a == arch || a == "all" {
					sel = append(sel, p)
				}
			}
			text := Render(sel)
			files[comp+"/binary-"+arch+"/Packages"] = text
			files[comp+"/binary-"+arch+"/Packages.gz"] = gz(text)
		}
	}
	key, err := svc.SigningKey(ctx, rp.Signing.Key)
	if err != nil {
		return nil, err
	}
	signed, err := Sign(RenderRelease(rp.Name, suite, archs, sortedKeys(comps), files, signing.Now()), key)
	if err != nil {
		return nil, err
	}
	sf := &suiteFiles{signed: signed, files: files}
	caches.mu.Lock()
	caches.signed[id] = keyed[*suiteFiles]{state, sf}
	caches.mu.Unlock()
	return sf, nil
}

// proxySigned is a proxy's upstream Release, re-signed with its own key.
func proxySigned(ctx context.Context, svc *format.Services, rp *repo.Repository, suite string, rel *Release, state string) (*Signed, error) {
	id := strconv.FormatInt(rp.ID, 10) + "/" + suite
	state = rp.Signing.Key + "|" + state
	caches.mu.Lock()
	c, ok := caches.signed[id]
	caches.mu.Unlock()
	if ok && c.key == state {
		return c.val.signed, nil
	}
	key, err := svc.SigningKey(ctx, rp.Signing.Key)
	if err != nil {
		return nil, err
	}
	s, err := Sign(rel.Text, key)
	if err != nil {
		return nil, err
	}
	caches.mu.Lock()
	caches.signed[id] = keyed[*suiteFiles]{state, &suiteFiles{signed: s}}
	caches.mu.Unlock()
	return s, nil
}

var byHashRE = regexp.MustCompile(`^(.+)/by-hash/SHA256/([0-9a-f]{64})$`)

func serveSigned(w http.ResponseWriter, r *http.Request, s *Signed, rest string) bool {
	var b []byte
	switch rest {
	case "InRelease":
		b = s.InRelease
	case "Release":
		b = s.Release
	case "Release.gpg":
		b = s.Detached
	default:
		return false
	}
	format.ServeBytes(w, r, "text/plain; charset=utf-8", sha256hex(b), time.Now(), b)
	return true
}

func serveDists(rc *format.RequestContext, suite, rest string, w http.ResponseWriter, r *http.Request) {
	ctx, svc, rp := r.Context(), rc.Svc, rc.Repo
	if rp.Type != "proxy" {
		sf, err := generated(ctx, svc, rp, suite)
		if err != nil {
			svc.WriteError(w, r, err)
			return
		}
		if sf == nil {
			svc.WriteError(w, r, format.ErrNotFound)
			return
		}
		if serveSigned(w, r, sf.signed, rest) {
			return
		}
		if b, ok := sf.files[rest]; ok {
			format.ServeBytes(w, r, contentType(rest), sha256hex(b), time.Now(), b)
			return
		}
		svc.WriteError(w, r, format.ErrNotFound)
		return
	}
	rel, state, ok, err := proxyRelease(ctx, svc, rp, suite)
	if err == nil && !ok {
		err = format.ErrNotFound
	}
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	if rest == "InRelease" || rest == "Release" || rest == "Release.gpg" {
		s, err := proxySigned(ctx, svc, rp, suite, rel, state)
		if err != nil {
			svc.WriteError(w, r, err)
			return
		}
		serveSigned(w, r, s, rest)
		return
	}
	name := rest
	if m := byHashRE.FindStringSubmatch(rest); m != nil { // the file of that directory with that hash
		name = ""
		for n, fh := range rel.Files {
			if path.Dir(n) == m[1] && fh.SHA256 == m[2] {
				name = n
				break
			}
		}
	}
	a, err := proxyIndex(ctx, svc, rp, suite, name, rel)
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	svc.ServeAsset(w, r, rc, rp, a)
}

// leafPackage finds a pool file in one leaf, with its component.
func leafPackage(ctx context.Context, svc *format.Services, l *repo.Repository, file string) (*asset.Asset, asset.Coord, error) {
	if l.Type == "hosted" {
		ps, _, err := loadIndex(ctx, svc, l)
		if err != nil {
			return nil, asset.Coord{}, err
		}
		for _, p := range ps {
			if p.Get("Filename") != file {
				continue
			}
			a, err := svc.Assets.Get(ctx, l.ID, "/"+file)
			if errors.Is(err, asset.ErrNotFound) {
				err = format.ErrNotFound
			}
			return a, coordOf(p), err
		}
		return nil, asset.Coord{}, format.ErrNotFound
	}
	p, err := proxyDeb(ctx, svc, l, file)
	if err != nil {
		return nil, asset.Coord{}, err
	}
	res, err := svc.Fetcher.Fetch(ctx, upstream.Request{Repo: l, Path: "/" + file, Kind: "artifact", Coord: &p.coord,
		Check: upstream.Check{Want: upstream.Digests{SHA256: p.sha256}}})
	switch {
	case errors.Is(err, upstream.ErrNotFound), errors.Is(err, upstream.ErrBlocked):
		return nil, asset.Coord{}, format.ErrNotFound
	case err != nil:
		return nil, asset.Coord{}, err
	}
	return res.Asset, p.coord, nil
}

func servePackage(rc *format.RequestContext, file string, w http.ResponseWriter, r *http.Request) {
	ctx, svc := r.Context(), rc.Svc
	leaves, err := svc.Leaves(ctx, rc.Repo)
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	var unavailable error
	for _, l := range leaves {
		a, c, err := leafPackage(ctx, svc, l, file)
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

func ptr[T any](v T) *T { return &v }
