package pypi

import (
	"bytes"
	"cmp"
	"encoding/json"
	"html"
	"slices"
	"strings"
)

// sorted returns the files sorted by file name.
func (p *Page) sorted() []File {
	fs := slices.Clone(p.Files)
	slices.SortFunc(fs, func(a, b File) int { return cmp.Compare(a.Filename, b.Filename) })
	return fs
}

// HTML renders the PEP 503 page (repository version 1.1). Each file links
// to fileURL(f), any fragment cut, with a "#sha256=" fragment when that hash is known, plus
// data-requires-python and data-yanked when set (a "true" reason renders as
// an empty value). Files are sorted by name; metadata hints are never sent.
func (p *Page) HTML(fileURL func(File) string) []byte {
	var b bytes.Buffer
	name := html.EscapeString(p.Name)
	b.WriteString(`<!DOCTYPE html><html><head><meta name="pypi:repository-version" content="1.1"><title>Links for ` +
		name + `</title></head><body><h1>Links for ` + name + "</h1>\n")
	for _, f := range p.sorted() {
		href, _, _ := strings.Cut(fileURL(f), "#")
		if h := f.Hashes["sha256"]; h != "" {
			href += "#sha256=" + h
		}
		b.WriteString(`<a href="` + html.EscapeString(href) + `"`)
		if f.RequiresPython != "" {
			b.WriteString(` data-requires-python="` + html.EscapeString(f.RequiresPython) + `"`)
		}
		if f.Yanked != "" {
			reason := f.Yanked
			if reason == "true" {
				reason = ""
			}
			b.WriteString(` data-yanked="` + html.EscapeString(reason) + `"`)
		}
		b.WriteString(">" + html.EscapeString(f.Filename) + "</a><br/>\n")
	}
	b.WriteString("</body></html>\n")
	return b.Bytes()
}

// JSON renders the PEP 691 v1 page (api-version 1.1). url carries no
// fragment; yanked is false, true (reason "true") or the reason; size and
// upload-time only when known. Files are sorted by name.
func (p *Page) JSON(fileURL func(File) string) []byte {
	j := jsonPage{Meta: map[string]any{"api-version": "1.1"}, Name: p.Name, Files: []jsonFile{}, Versions: p.Versions()}
	for _, f := range p.sorted() {
		u, _, _ := strings.Cut(fileURL(f), "#")
		jf := jsonFile{
			Filename: f.Filename, URL: u, Hashes: f.Hashes, RequiresPython: f.RequiresPython,
			Yanked: false, Size: f.Size, UploadTime: f.UploadTime,
		}
		if jf.Hashes == nil {
			jf.Hashes = map[string]string{}
		}
		switch f.Yanked {
		case "":
		case "true":
			jf.Yanked = true
		default:
			jf.Yanked = f.Yanked
		}
		j.Files = append(j.Files, jf)
	}
	// Marshal cannot fail on strings, numbers and string maps.
	b, _ := json.Marshal(j)
	return b
}
