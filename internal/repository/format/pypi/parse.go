package pypi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Simple API content types.
const (
	ContentTypeJSON = "application/vnd.pypi.simple.v1+json"
	ContentTypeHTML = "application/vnd.pypi.simple.v1+html"
)

// Parse parses a project page by content type: the JSON types read as
// JSON, any other type as HTML; with no type, a body starting with "{"
// reads as JSON. name is the project name, used for HTML pages.
func Parse(contentType string, b []byte, name string) (*Page, error) {
	mt, _, _ := mime.ParseMediaType(contentType)
	switch {
	case mt == ContentTypeJSON || mt == "application/json":
		return ParseJSON(b)
	case mt == "" && bytes.HasPrefix(bytes.TrimSpace(b), []byte("{")):
		return ParseJSON(b)
	}
	return ParseHTML(b, name)
}

// ParseHTML parses a PEP 503 project page: one file per anchor with an
// href. The file name is the anchor text (or the last path segment of the
// href); a "#alg=hex" fragment becomes Hashes and is cut from URL;
// data-requires-python and data-yanked are kept (data-yanked without a
// value reads as "true"). Metadata hints are ignored.
func ParseHTML(b []byte, name string) (*Page, error) {
	doc, err := html.Parse(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("project page: %w", err)
	}
	p := &Page{Name: Normalize(name)}
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode || n.DataAtom != atom.A {
			continue
		}
		var f File
		href, hasHref := "", false
		for _, a := range n.Attr {
			switch a.Key {
			case "href":
				href, hasHref = a.Val, true
			case "data-requires-python":
				f.RequiresPython = a.Val
			case "data-yanked":
				f.Yanked = a.Val
				if f.Yanked == "" {
					f.Yanked = "true"
				}
			}
		}
		if !hasHref {
			continue
		}
		u, frag, _ := strings.Cut(href, "#")
		if alg, hex, ok := strings.Cut(frag, "="); ok && alg != "" && hex != "" {
			f.Hashes = map[string]string{strings.ToLower(alg): hex}
		}
		f.URL = u
		f.Filename = strings.TrimSpace(text(n))
		if f.Filename == "" {
			u, _, _ = strings.Cut(u, "?")
			f.Filename = u[strings.LastIndex(u, "/")+1:]
		}
		if f.Filename != "" {
			p.Files = append(p.Files, f)
		}
	}
	return p, nil
}

// text returns the concatenated text below n.
func text(n *html.Node) string {
	var sb strings.Builder
	for c := range n.Descendants() {
		if c.Type == html.TextNode {
			sb.WriteString(c.Data)
		}
	}
	return sb.String()
}

// jsonPage is the PEP 691 v1 project page.
type jsonPage struct {
	Meta     map[string]any `json:"meta"` // upstream adds numbers (e.g. a serial)
	Name     string         `json:"name"`
	Files    []jsonFile     `json:"files"`
	Versions []string       `json:"versions"`
}

type jsonFile struct {
	Filename       string            `json:"filename"`
	URL            string            `json:"url"`
	Hashes         map[string]string `json:"hashes"`
	RequiresPython string            `json:"requires-python,omitempty"`
	Yanked         any               `json:"yanked"` // bool or reason
	Size           int64             `json:"size,omitempty"`
	UploadTime     string            `json:"upload-time,omitempty"`
}

// ParseJSON parses a PEP 691 v1 project page. yanked may be a bool or a
// reason string (an empty reason reads as "true").
func ParseJSON(b []byte) (*Page, error) {
	var j jsonPage
	if err := json.Unmarshal(b, &j); err != nil {
		return nil, fmt.Errorf("project page: %w", err)
	}
	p := &Page{Name: Normalize(j.Name)}
	for _, jf := range j.Files {
		f := File{
			Filename: jf.Filename, URL: jf.URL, Hashes: jf.Hashes, RequiresPython: jf.RequiresPython,
			Size: jf.Size, UploadTime: jf.UploadTime,
		}
		switch y := jf.Yanked.(type) {
		case bool:
			if y {
				f.Yanked = "true"
			}
		case string:
			f.Yanked = y
			if y == "" {
				f.Yanked = "true"
			}
		}
		if f.Filename != "" {
			p.Files = append(p.Files, f)
		}
	}
	return p, nil
}
