package yum

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Header tags used for metadata.
const (
	tagName, tagVersion, tagRelease, tagEpoch            = 1000, 1001, 1002, 1003
	tagSummary, tagDescription, tagBuildTime             = 1004, 1005, 1006
	tagBuildHost, tagSize, tagVendor, tagLicense         = 1007, 1009, 1011, 1014
	tagPackager, tagGroup, tagURL, tagArch               = 1015, 1016, 1020, 1022
	tagOldFileNames, tagFileModes, tagFileFlags          = 1027, 1030, 1037
	tagSourceRPM, tagArchiveSize                         = 1044, 1046
	tagChangelogTime, tagChangelogName, tagChangelogText = 1080, 1081, 1082
	tagDirIndexes, tagBaseNames, tagDirNames             = 1116, 1117, 1118
	tagLongSize, tagPayloadDigest, tagPayloadAlgo        = 5009, 5092, 5093
	sigPayloadSize                                       = 1007
)

// depTags are (name, flags, version) tags of each dependency kind.
var depTags = []struct {
	kind             string
	name, flags, ver int
}{
	{"provides", 1047, 1112, 1113}, {"requires", 1049, 1048, 1050}, {"conflicts", 1054, 1053, 1055},
	{"obsoletes", 1090, 1114, 1115}, {"suggests", 5049, 5051, 5050}, {"enhances", 5055, 5057, 5056},
	{"recommends", 5046, 5048, 5047}, {"supplements", 5052, 5054, 5053},
}

// Package is the metadata of one RPM.
type Package struct {
	Name, Arch, Epoch, Version, Release          string
	Summary, Description, Packager, URL          string
	License, Vendor, Group, BuildHost, SourceRPM string
	BuildTime, Installed, Archive                int64
	HeaderStart, HeaderEnd                       int
	Deps                                         map[string][]Dep
	Files                                        []File
	Changelogs                                   []Changelog
}

type Dep struct {
	Name, Flags, Epoch, Ver, Rel string
	Pre                          bool
}

type File struct{ Path, Type string } // Type: "", "dir" or "ghost"

type Changelog struct {
	Author, Text string
	Date         int64
}

var (
	nameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,127}$`)
	evrRE  = regexp.MustCompile(`^[A-Za-z0-9._+~^-]{1,128}$`)
)

// EVR is the component version: [epoch:]version-release.
func (p *Package) EVR() string {
	v := p.Version + "-" + p.Release
	if p.Epoch != "" && p.Epoch != "0" {
		v = p.Epoch + ":" + v
	}
	return v
}

// Location is where a hosted repository stores the package.
func (p *Package) Location() string {
	return "Packages/" + strings.ToLower(p.Name[:1]) + "/" + p.Name + "-" + p.Version + "-" + p.Release + "." + p.Arch + ".rpm"
}

// Metadata reads the metadata of a parsed RPM.
func Metadata(r *RPM) (*Package, error) {
	h := r.Main
	if h.Bin(tagSourceRPM) == nil && h.String(tagSourceRPM) == "" {
		return nil, errors.New("source packages (.src.rpm) are not supported")
	}
	p := &Package{
		Name: h.String(tagName), Arch: h.String(tagArch), Version: h.String(tagVersion), Release: h.String(tagRelease),
		Summary: h.String(tagSummary), Description: h.String(tagDescription), Packager: h.String(tagPackager),
		URL: h.String(tagURL), License: h.String(tagLicense), Vendor: h.String(tagVendor), Group: h.String(tagGroup),
		BuildHost: h.String(tagBuildHost), SourceRPM: h.String(tagSourceRPM),
		HeaderStart: h.Start, HeaderEnd: h.End, Deps: map[string][]Dep{},
	}
	switch {
	case !nameRE.MatchString(p.Name):
		return nil, errors.New("name must start with a letter or digit, then letters, digits, . _ + -")
	case !evrRE.MatchString(p.Version) || !evrRE.MatchString(p.Release):
		return nil, errors.New("version and release must be letters, digits, . _ + ~ ^ -")
	case !nameRE.MatchString(p.Arch) || p.Arch == "src" || p.Arch == "nosrc":
		return nil, errors.New("arch is missing or a source arch")
	}
	if e, ok := h.Int(tagEpoch); ok {
		p.Epoch = strconv.FormatInt(e, 10)
	}
	p.BuildTime, _ = h.Int(tagBuildTime)
	if p.Installed, _ = h.Int(tagLongSize); p.Installed == 0 {
		p.Installed, _ = h.Int(tagSize)
	}
	if p.Archive, _ = r.Sig.Int(sigPayloadSize); p.Archive == 0 {
		p.Archive, _ = h.Int(tagArchiveSize)
	}
	for _, d := range depTags {
		names, flags, vers := h.Strings(d.name), h.Ints(d.flags), h.Strings(d.ver)
		seen := map[string]bool{}
		for i, n := range names {
			if strings.HasPrefix(n, "rpmlib(") {
				continue
			}
			var f int64
			if i < len(flags) {
				f = flags[i]
			}
			v := ""
			if i < len(vers) {
				v = vers[i]
			}
			dep := Dep{Name: n, Flags: map[int64]string{2: "LT", 4: "GT", 8: "EQ", 10: "LE", 12: "GE"}[f&0x0e]}
			if v != "" {
				dep.Epoch, dep.Ver, dep.Rel = splitEVR(v)
			}
			dep.Pre = d.kind == "requires" && f&(64|512|1024) != 0
			key := fmt.Sprint(dep)
			if !seen[key] {
				seen[key] = true
				p.Deps[d.kind] = append(p.Deps[d.kind], dep)
			}
		}
	}
	provided := map[Dep]bool{}
	for _, d := range p.Deps["provides"] {
		provided[d] = true
	}
	var reqs []Dep
	for _, d := range p.Deps["requires"] { // what the package provides itself is left out, as createrepo does
		if !provided[Dep{Name: d.Name, Flags: d.Flags, Epoch: d.Epoch, Ver: d.Ver, Rel: d.Rel}] {
			reqs = append(reqs, d)
		}
	}
	p.Deps["requires"] = reqs
	modes, fflags := h.Ints(tagFileModes), h.Ints(tagFileFlags)
	paths := h.Strings(tagOldFileNames)
	if paths == nil {
		dirs, idx := h.Strings(tagDirNames), h.Ints(tagDirIndexes)
		for i, b := range h.Strings(tagBaseNames) {
			if i < len(idx) && int(idx[i]) < len(dirs) {
				paths = append(paths, dirs[idx[i]]+b)
			}
		}
	}
	for i, f := range paths {
		typ := ""
		if i < len(modes) && modes[i]&0o170000 == 0o040000 {
			typ = "dir"
		} else if i < len(fflags) && fflags[i]&64 != 0 {
			typ = "ghost"
		}
		p.Files = append(p.Files, File{f, typ})
	}
	times, names, texts := h.Ints(tagChangelogTime), h.Strings(tagChangelogName), h.Strings(tagChangelogText)
	for i := 0; i < len(times) && i < len(names) && i < len(texts) && i < 10; i++ {
		p.Changelogs = append(p.Changelogs, Changelog{names[i], texts[i], times[i]})
	}
	return p, nil
}

func splitEVR(v string) (epoch, ver, rel string) {
	epoch = "0"
	if e, rest, ok := strings.Cut(v, ":"); ok {
		epoch, v = e, rest
	}
	ver, rel, _ = strings.Cut(v, "-")
	return epoch, ver, rel
}

// inPrimary is createrepo's rule for files listed in primary.
func inPrimary(f string) bool {
	return strings.HasPrefix(f, "/etc/") || strings.Contains(f, "bin/") || f == "/usr/lib/sendmail"
}

// esc makes text safe for XML: valid UTF-8, no control characters but tab
// and newline (kept as they are, as createrepo writes them), markup escaped.
func esc(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 && r != '\t' && r != '\n' || r == 0xfffe || r == 0xffff {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "\ufffd"))
	return xmlText.Replace(s)
}

var xmlText = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")

func versionXML(epoch, ver, rel string) string {
	if epoch == "" {
		epoch = "0"
	}
	return fmt.Sprintf(`<version epoch="%s" ver="%s" rel="%s"/>`, esc(epoch), esc(ver), esc(rel))
}

// Entries renders the package's primary, filelists and other entries.
func (p *Package) Entries(sha256, location string, fileTime, size int64) (primary, filelists, other string) {
	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	w("<package type=\"rpm\">\n  <name>%s</name>\n  <arch>%s</arch>\n  %s\n", esc(p.Name), esc(p.Arch), versionXML(p.Epoch, p.Version, p.Release))
	w("  <checksum type=\"sha256\" pkgid=\"YES\">%s</checksum>\n", sha256)
	w("  <summary>%s</summary>\n  <description>%s</description>\n  <packager>%s</packager>\n  <url>%s</url>\n",
		esc(p.Summary), esc(p.Description), esc(p.Packager), esc(p.URL))
	w("  <time file=\"%d\" build=\"%d\"/>\n  <size package=\"%d\" installed=\"%d\" archive=\"%d\"/>\n", fileTime, p.BuildTime, size, p.Installed, p.Archive)
	w("  <location href=\"%s\"/>\n  <format>\n", esc(location))
	w("    <rpm:license>%s</rpm:license>\n    <rpm:vendor>%s</rpm:vendor>\n    <rpm:group>%s</rpm:group>\n", esc(p.License), esc(p.Vendor), esc(p.Group))
	w("    <rpm:buildhost>%s</rpm:buildhost>\n    <rpm:sourcerpm>%s</rpm:sourcerpm>\n", esc(p.BuildHost), esc(p.SourceRPM))
	w("    <rpm:header-range start=\"%d\" end=\"%d\"/>\n", p.HeaderStart, p.HeaderEnd)
	for _, d := range depTags {
		deps := p.Deps[d.kind]
		if len(deps) == 0 {
			continue
		}
		w("    <rpm:%s>\n", d.kind)
		for _, dep := range deps {
			w("      <rpm:entry name=\"%s\"", esc(dep.Name))
			if dep.Flags != "" {
				w(" flags=\"%s\"", dep.Flags)
			}
			if dep.Ver != "" {
				w(" epoch=\"%s\" ver=\"%s\"", esc(dep.Epoch), esc(dep.Ver))
				if dep.Rel != "" {
					w(" rel=\"%s\"", esc(dep.Rel))
				}
			}
			if dep.Pre {
				w(" pre=\"1\"")
			}
			w("/>\n")
		}
		w("    </rpm:%s>\n", d.kind)
	}
	var fl strings.Builder
	for _, f := range p.Files {
		line := "<file>" + esc(f.Path) + "</file>"
		if f.Type != "" {
			line = "<file type=\"" + f.Type + "\">" + esc(f.Path) + "</file>"
		}
		if inPrimary(f.Path) {
			w("    %s\n", line)
		}
		fl.WriteString("  " + line + "\n")
	}
	w("  </format>\n</package>\n")
	head := fmt.Sprintf("<package pkgid=\"%s\" name=\"%s\" arch=\"%s\">\n  %s\n", sha256, esc(p.Name), esc(p.Arch), versionXML(p.Epoch, p.Version, p.Release))
	filelists = head + fl.String() + "</package>\n"
	var o strings.Builder
	o.WriteString(head)
	for _, c := range p.Changelogs {
		fmt.Fprintf(&o, "  <changelog author=\"%s\" date=\"%d\">%s</changelog>\n", esc(c.Author), c.Date, esc(c.Text))
	}
	o.WriteString("</package>\n")
	return b.String(), filelists, o.String()
}

// Wrap puts entries into a metadata document of the given type.
func Wrap(typ string, entries []string) []byte {
	open := map[string]string{
		"primary":   `<metadata xmlns="http://linux.duke.edu/metadata/common" xmlns:rpm="http://linux.duke.edu/metadata/rpm" packages="%d">`,
		"filelists": `<filelists xmlns="http://linux.duke.edu/metadata/filelists" packages="%d">`,
		"other":     `<otherdata xmlns="http://linux.duke.edu/metadata/other" packages="%d">`,
	}[typ]
	closing := map[string]string{"primary": "</metadata>", "filelists": "</filelists>", "other": "</otherdata>"}[typ]
	var b strings.Builder
	b.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n")
	fmt.Fprintf(&b, open+"\n", len(entries))
	for _, e := range entries {
		b.WriteString(e)
	}
	b.WriteString(closing + "\n")
	return []byte(b.String())
}
