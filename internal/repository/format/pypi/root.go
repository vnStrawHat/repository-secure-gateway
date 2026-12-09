package pypi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	nethtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"rsg/internal/repository/format"
	"rsg/internal/repository/repo"
)

// rootCaches keep what the root index costs to build: the public upstream
// one lists hundreds of thousands of names (tens of MB).
//   - names: the parsed upstream root per proxy, by the stored copy's sha256;
//   - pages: the rendered root per repository and content type, by the
//     state of its leaves.
type rootCaches struct {
	mu    sync.Mutex
	names map[int64]keyed[[]string]
	pages map[string]keyed[[]byte]
}

// dropRoots forgets what the root caches hold for one repository: its parsed
// upstream names and its rendered pages (spec 050).
func dropRoots(id int64) {
	slot := strconv.FormatInt(id, 10) + " "
	roots.mu.Lock()
	defer roots.mu.Unlock()
	delete(roots.names, id)
	for k := range roots.pages {
		if strings.HasPrefix(k, slot) {
			delete(roots.pages, k)
		}
	}
}

type keyed[T any] struct {
	key string
	val T
}

// root serves the root index /simple/ (spec 034): the project names of
// every leaf, merged and sorted by normalized name. It is not filtered by
// the policy: a name says nothing about a version.
func (m *Module) root(rc *format.RequestContext, w http.ResponseWriter, r *http.Request) {
	ctx, svc := r.Context(), rc.Svc
	leaves, err := svc.Leaves(ctx, rc.Repo)
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	accept := r.Header.Get("Accept")
	ct := "text/html; charset=utf-8"
	switch {
	case strings.Contains(accept, jsonType):
		ct = jsonType
	case strings.Contains(accept, ContentTypeHTML):
		ct = ContentTypeHTML
	}
	var lists [][]string
	keys := []string{ct}
	found := false
	var unavailable error
	for _, l := range leaves {
		names, key, err := m.leafNames(ctx, svc, l)
		switch {
		case errors.Is(err, format.ErrNotFound):
			continue
		case errors.Is(err, format.ErrUnavailable):
			unavailable = errors.Join(unavailable, err)
			continue
		case err != nil:
			svc.WriteError(w, r, err)
			return
		}
		found = true
		lists = append(lists, names)
		keys = append(keys, strconv.FormatInt(l.ID, 10)+"="+key)
	}
	if !found {
		err = format.ErrNotFound
		if unavailable != nil {
			err = unavailable
		}
		svc.WriteError(w, r, err)
		return
	}
	key := strings.Join(keys, ",")
	slot := strconv.FormatInt(rc.Repo.ID, 10) + " " + ct
	roots.mu.Lock()
	page, ok := roots.pages[slot]
	roots.mu.Unlock()
	if !ok || page.key != key {
		page = keyed[[]byte]{key, renderRoot(lists, ct == jsonType)}
		roots.mu.Lock()
		if roots.pages == nil {
			roots.pages = map[string]keyed[[]byte]{}
		}
		roots.pages[slot] = page
		roots.mu.Unlock()
	}
	w.Header().Set("Vary", "Accept")
	sum := sha256.Sum256(page.val)
	format.ServeBytes(w, r, ct, hex.EncodeToString(sum[:]), time.Time{}, page.val)
}

// renderRoot merges the lists (the first spelling of a normalized name wins)
// and renders PEP 691 JSON or PEP 503 HTML.
func renderRoot(lists [][]string, asJSON bool) []byte {
	byNorm := map[string]string{}
	for _, names := range lists {
		for _, n := range names {
			if k := Normalize(n); byNorm[k] == "" {
				byNorm[k] = n
			}
		}
	}
	keys := make([]string, 0, len(byNorm))
	for k := range byNorm {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b bytes.Buffer
	if asJSON {
		projects := make([]map[string]string, len(keys))
		for i, k := range keys {
			projects[i] = map[string]string{"name": byNorm[k]}
		}
		json.NewEncoder(&b).Encode(map[string]any{"meta": map[string]string{"api-version": "1.0"}, "projects": projects})
		return b.Bytes()
	}
	b.WriteString("<!DOCTYPE html>\n<html><head><meta name=\"pypi:repository-version\" content=\"1.0\"><title>Simple index</title></head><body>\n")
	for _, k := range keys {
		b.WriteString(`<a href="` + html.EscapeString(k) + `/">` + html.EscapeString(byNorm[k]) + "</a>\n")
	}
	b.WriteString("</body></html>\n")
	return b.Bytes()
}

// leafNames lists the projects of one hosted or proxy repository, with a key
// that changes when they do: hosted from its stored project pages, proxy
// from the upstream root index.
func (m *Module) leafNames(ctx context.Context, svc *format.Services, l *repo.Repository) ([]string, string, error) {
	if l.Type == "hosted" {
		var names []string
		h := sha256.New()
		for after := ""; ; {
			page, err := svc.Assets.List(ctx, l.ID, "/simple/", after, 1000)
			if err != nil {
				return nil, "", err
			}
			for _, a := range page {
				if n := strings.TrimSuffix(strings.TrimPrefix(a.Path, "/simple/"), "/"); n != "" && !strings.Contains(n, "/") {
					names = append(names, n)
					h.Write([]byte(n + "\n"))
				}
			}
			if len(page) < 1000 {
				return names, hex.EncodeToString(h.Sum(nil)), nil
			}
			after = page[len(page)-1].Path
		}
	}
	a, _, err := svc.Locate(ctx, l, "/simple/", "metadata", nil)
	if err != nil {
		return nil, "", err
	}
	roots.mu.Lock()
	c, ok := roots.names[l.ID]
	roots.mu.Unlock()
	if ok && c.key == a.SHA256 {
		return c.val, a.SHA256, nil
	}
	b, err := svc.ReadAll(ctx, a)
	if err != nil {
		return nil, "", err
	}
	names, err := parseRoot(a.ContentType, b)
	if err != nil {
		return nil, "", format.ErrNotFound // a broken copy must not hide the others
	}
	roots.mu.Lock()
	if roots.names == nil {
		roots.names = map[int64]keyed[[]string]{}
	}
	roots.names[l.ID] = keyed[[]string]{a.SHA256, names}
	roots.mu.Unlock()
	return names, a.SHA256, nil
}

// parseRoot reads the project names of a root index: PEP 691 JSON, or the
// anchor texts of a PEP 503 page.
func parseRoot(contentType string, b []byte) ([]string, error) {
	mt, _, _ := mime.ParseMediaType(contentType)
	if mt == ContentTypeJSON || mt == "application/json" || (mt == "" && bytes.HasPrefix(bytes.TrimSpace(b), []byte("{"))) {
		var doc struct{ Projects []struct{ Name string } }
		if err := json.Unmarshal(b, &doc); err != nil {
			return nil, err
		}
		names := make([]string, 0, len(doc.Projects))
		for _, p := range doc.Projects {
			if p.Name != "" {
				names = append(names, p.Name)
			}
		}
		return names, nil
	}
	var names []string
	z := nethtml.NewTokenizer(bytes.NewReader(b))
	in := false
	var text strings.Builder
	for {
		switch z.Next() {
		case nethtml.ErrorToken:
			return names, nil
		case nethtml.StartTagToken:
			if name, _ := z.TagName(); atom.Lookup(name) == atom.A {
				in = true
				text.Reset()
			}
		case nethtml.TextToken:
			if in {
				text.Write(z.Text())
			}
		case nethtml.EndTagToken:
			if name, _ := z.TagName(); in && atom.Lookup(name) == atom.A {
				in = false
				if n := strings.TrimSpace(text.String()); n != "" {
					names = append(names, n)
				}
			}
		}
	}
}
