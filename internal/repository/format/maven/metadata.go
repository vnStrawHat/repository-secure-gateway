package maven

import (
	"cmp"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"hash"
	"regexp"
	"slices"
	"strings"

	"rsg/internal/supplychain/version"
)

// Metadata is a maven-metadata.xml document (group, artifact or version
// level).
type Metadata struct {
	XMLName      xml.Name    `xml:"metadata"`
	ModelVersion string      `xml:"modelVersion,attr,omitempty"`
	GroupID      string      `xml:"groupId,omitempty"`
	ArtifactID   string      `xml:"artifactId,omitempty"`
	Version      string      `xml:"version,omitempty"`
	Versioning   *Versioning `xml:"versioning,omitempty"`
	Plugins      []Plugin    `xml:"plugins>plugin,omitempty"`
}

type Versioning struct {
	Latest           string            `xml:"latest,omitempty"`
	Release          string            `xml:"release,omitempty"`
	Snapshot         *Snapshot         `xml:"snapshot,omitempty"`
	Versions         []string          `xml:"versions>version,omitempty"`
	LastUpdated      string            `xml:"lastUpdated,omitempty"` // yyyyMMddHHmmss
	SnapshotVersions []SnapshotVersion `xml:"snapshotVersions>snapshotVersion,omitempty"`
}

type Snapshot struct {
	Timestamp   string `xml:"timestamp,omitempty"`
	BuildNumber int    `xml:"buildNumber,omitempty"`
	LocalCopy   bool   `xml:"localCopy,omitempty"`
}

type SnapshotVersion struct {
	Classifier string `xml:"classifier,omitempty"`
	Extension  string `xml:"extension,omitempty"`
	Value      string `xml:"value,omitempty"`
	Updated    string `xml:"updated,omitempty"`
}

type Plugin struct {
	Name       string `xml:"name,omitempty"`
	Prefix     string `xml:"prefix,omitempty"`
	ArtifactID string `xml:"artifactId,omitempty"`
}

func ParseMetadata(b []byte) (*Metadata, error) {
	var m Metadata
	if err := xml.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("maven metadata: %w", err)
	}
	return &m, nil
}

// Bytes encodes m as indented UTF-8 XML with a header; empty elements are
// left out.
func (m *Metadata) Bytes() []byte {
	c := *m
	if c.Versioning != nil && isEmpty(c.Versioning) {
		c.Versioning = nil
	}
	b, _ := xml.MarshalIndent(&c, "", "  ") // cannot fail: plain struct model
	b = emptyWrapper.ReplaceAll(b, nil)
	return append([]byte(xml.Header+string(b)), '\n')
}

// emptyWrapper matches an indented empty element: encoding/xml writes the
// wrapper of an "a>b" slice field (<versions>, <plugins>, ...) even when the
// slice is empty. Every scalar field is omitempty, so only wrappers match.
var emptyWrapper = regexp.MustCompile(`\n +<\w+></\w+>`)

func isEmpty(v *Versioning) bool {
	return v.Latest == "" && v.Release == "" && v.Snapshot == nil && len(v.Versions) == 0 &&
		v.LastUpdated == "" && len(v.SnapshotVersions) == 0
}

// Versions lists the versions in document order.
func (m *Metadata) Versions() []string {
	if m.Versioning == nil {
		return nil
	}
	return slices.Clone(m.Versioning.Versions)
}

// Filter removes the versions keep rejects. When any is removed, latest and
// release are recomputed from the rest; otherwise m is left untouched.
// Reports whether m changed.
func (m *Metadata) Filter(keep func(version string) bool) bool {
	if m.Versioning == nil {
		return false
	}
	v := m.Versioning
	kept := slices.DeleteFunc(slices.Clone(v.Versions), func(s string) bool { return !keep(s) })
	if len(kept) == len(v.Versions) {
		return false
	}
	v.Versions = kept
	v.Latest, v.Release = latestRelease(kept)
	return true
}

// latestRelease returns the highest version and the highest non-SNAPSHOT
// version by the Maven ordering; "" when there is none.
func latestRelease(versions []string) (latest, release string) {
	for _, s := range versions {
		if latest == "" || version.CompareMaven(s, latest) > 0 {
			latest = s
		}
		if !strings.HasSuffix(s, "-SNAPSHOT") && (release == "" || version.CompareMaven(s, release) > 0) {
			release = s
		}
	}
	return latest, release
}

// Merge combines the metadata of group members: versions are the union,
// sorted ascending by the Maven ordering, with latest and release
// recomputed; lastUpdated is the latest; plugins are the union by prefix
// (first wins); ids, snapshot and snapshotVersions come from the first
// member that has them. Nil entries are skipped.
func Merge(ms []*Metadata) *Metadata {
	out := &Metadata{}
	v := &Versioning{}
	seenVersion := map[string]bool{}
	seenPrefix := map[string]bool{}
	for _, m := range ms {
		if m == nil {
			continue
		}
		out.ModelVersion = cmp.Or(out.ModelVersion, m.ModelVersion)
		out.GroupID = cmp.Or(out.GroupID, m.GroupID)
		out.ArtifactID = cmp.Or(out.ArtifactID, m.ArtifactID)
		out.Version = cmp.Or(out.Version, m.Version)
		for _, p := range m.Plugins {
			if !seenPrefix[p.Prefix] {
				seenPrefix[p.Prefix] = true
				out.Plugins = append(out.Plugins, p)
			}
		}
		mv := m.Versioning
		if mv == nil {
			continue
		}
		for _, s := range mv.Versions {
			if !seenVersion[s] {
				seenVersion[s] = true
				v.Versions = append(v.Versions, s)
			}
		}
		v.LastUpdated = max(v.LastUpdated, mv.LastUpdated)
		if v.Snapshot == nil && mv.Snapshot != nil {
			s := *mv.Snapshot
			v.Snapshot = &s
		}
		if len(v.SnapshotVersions) == 0 {
			v.SnapshotVersions = slices.Clone(mv.SnapshotVersions)
		}
	}
	slices.SortFunc(v.Versions, func(a, b string) int {
		if c := version.CompareMaven(a, b); c != 0 {
			return c
		}
		return strings.Compare(a, b) // equal by Maven ordering ("1" and "1.0"): stable output
	})
	v.Latest, v.Release = latestRelease(v.Versions)
	if !isEmpty(v) {
		out.Versioning = v
	}
	return out
}

// Checksum returns the hex digest of b for md5, sha1, sha256 or sha512.
func Checksum(algo string, b []byte) (string, error) {
	var h hash.Hash
	switch algo {
	case "md5":
		h = md5.New()
	case "sha1":
		h = sha1.New()
	case "sha256":
		h = sha256.New()
	case "sha512":
		h = sha512.New()
	default:
		return "", fmt.Errorf("maven checksum: unknown algorithm %q", algo)
	}
	h.Write(b)
	return hex.EncodeToString(h.Sum(nil)), nil
}
