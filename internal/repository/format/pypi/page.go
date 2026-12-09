package pypi

import "slices"

// File is one distribution file listed on a project page.
type File struct {
	Filename       string
	URL            string            // absolute or relative to the page URL as received
	Hashes         map[string]string // "sha256" -> hex
	RequiresPython string
	Yanked         string // "" = not yanked; reason (may be "true" for no reason) otherwise
	UploadTime     string // RFC 3339, JSON only
	Size           int64  // JSON only, 0 unknown
}

// Page is a project page: the files of one project.
type Page struct {
	Name  string // normalized project name
	Files []File
}

// Versions returns the distinct versions of the files, sorted lexically.
// Files whose names do not parse are skipped.
func (p *Page) Versions() []string {
	vs := []string{}
	for _, f := range p.Files {
		if d, err := ParseFilename(f.Filename); err == nil {
			vs = append(vs, d.Version)
		}
	}
	slices.Sort(vs)
	return slices.Compact(vs)
}

// Filter drops the files whose version keep rejects, and the files whose
// names do not parse (no version to judge). It reports whether a file was
// dropped.
func (p *Page) Filter(keep func(version string) bool) bool {
	n := len(p.Files)
	p.Files = slices.DeleteFunc(p.Files, func(f File) bool {
		d, err := ParseFilename(f.Filename)
		return err != nil || !keep(d.Version)
	})
	return len(p.Files) != n
}

// Add adds f, replacing a file of the same name.
func (p *Page) Add(f File) {
	if i := slices.IndexFunc(p.Files, func(g File) bool { return g.Filename == f.Filename }); i >= 0 {
		p.Files[i] = f
		return
	}
	p.Files = append(p.Files, f)
}

// Merge combines the pages of a group's members, in member order: the name
// of the first page, and each file from the first page that lists it. Nil
// pages are skipped; with none left, Merge returns nil.
func Merge(pages []*Page) *Page {
	var r *Page
	seen := map[string]bool{}
	for _, p := range pages {
		if p == nil {
			continue
		}
		if r == nil {
			r = &Page{Name: p.Name}
		}
		for _, f := range p.Files {
			if !seen[f.Filename] {
				seen[f.Filename] = true
				r.Files = append(r.Files, f)
			}
		}
	}
	return r
}
