package maven

import (
	"fmt"
	"path"
	"strings"

	"rsg/internal/storage/asset"
)

// Path kinds.
const (
	KindArtifact  = "artifact"
	KindMetadata  = "metadata"
	KindChecksum  = "checksum"
	KindSignature = "signature"
)

const metadataFile = "maven-metadata.xml"

// Path is a parsed repository path.
type Path struct {
	Kind string // artifact | metadata | checksum | signature
	// Coord: Namespace = groupId (dots), Name = artifactId, Version. For
	// metadata the version is set only at version level; group-level
	// metadata has no Coord. Checksums and signatures carry their target's.
	Coord    *asset.Coord
	Target   string // checksum/signature: the path it covers
	Algo     string // checksum: md5 | sha1 | sha256 | sha512
	Payload  bool   // artifact content other than pom, module, xml
	Snapshot bool   // version ends with -SNAPSHOT
}

// StorageKind is the asset kind for storage: "metadata" for metadata and
// for checksums and signatures of metadata, "artifact" otherwise.
func (p Path) StorageKind() string {
	if p.Kind == KindMetadata || strings.HasPrefix(path.Base(p.Target), metadataFile) {
		return KindMetadata
	}
	return KindArtifact
}

var checksumAlgos = map[string]string{".md5": "md5", ".sha1": "sha1", ".sha256": "sha256", ".sha512": "sha512"}

// ParsePath parses p, which starts with "/".
//
// Checksums (.md5, .sha1, .sha256, .sha512) and signatures (.asc) are
// recognized by suffix; the rest of the path (Target) must parse too.
//
// maven-metadata.xml has no fixed depth, so its level is guessed from the
// directories above it: version level when the parent directory ends with
// -SNAPSHOT and there are at least three directories (g/a/v); artifact level
// when there are at least two (g/a); group level (Coord nil) with one.
//
// Artifacts need g/a/v/file with at least one group directory, and the file
// name must start with "<artifactId>-<version>" followed by "." or "-", or,
// for a timestamped snapshot, "<artifactId>-<version without -SNAPSHOT>-".
func ParsePath(p string) (Path, error) {
	if !strings.HasPrefix(p, "/") {
		return Path{}, fmt.Errorf("maven path %q: must start with /", p)
	}
	segs := strings.Split(p[1:], "/")
	for _, s := range segs {
		if s == "" || s == "." || s == ".." {
			return Path{}, fmt.Errorf("maven path %q: empty, . or .. segment", p)
		}
	}
	file := segs[len(segs)-1]
	if algo, ok := checksumAlgos[path.Ext(file)]; ok {
		return covering(p, KindChecksum, algo)
	}
	if path.Ext(file) == ".asc" {
		return covering(p, KindSignature, "")
	}
	dirs := segs[:len(segs)-1]
	n := len(dirs)
	if file == metadataFile {
		// ponytail: path-only guess; plugin-group metadata under two or more
		// directories (org/plugins/) reads as artifact level. Parse the
		// document if a caller needs the exact level.
		switch {
		case n >= 3 && strings.HasSuffix(dirs[n-1], "-SNAPSHOT"):
			return Path{Kind: KindMetadata, Snapshot: true, Coord: &asset.Coord{
				Namespace: strings.Join(dirs[:n-2], "."), Name: dirs[n-2], Version: dirs[n-1]}}, nil
		case n >= 2:
			return Path{Kind: KindMetadata, Coord: &asset.Coord{
				Namespace: strings.Join(dirs[:n-1], "."), Name: dirs[n-1]}}, nil
		case n == 1:
			return Path{Kind: KindMetadata}, nil
		}
		return Path{}, fmt.Errorf("maven path %q: metadata needs a directory", p)
	}
	if n < 3 {
		return Path{}, fmt.Errorf("maven path %q: need group/artifact/version/file", p)
	}
	a, v := dirs[n-2], dirs[n-1]
	snapshot := strings.HasSuffix(v, "-SNAPSHOT")
	rest, ok := strings.CutPrefix(file, a+"-"+v)
	ok = ok && (strings.HasPrefix(rest, ".") || strings.HasPrefix(rest, "-"))
	if !ok && snapshot {
		_, ok = strings.CutPrefix(file, a+"-"+strings.TrimSuffix(v, "-SNAPSHOT")+"-")
	}
	if !ok {
		return Path{}, fmt.Errorf("maven path %q: file name does not match %s-%s", p, a, v)
	}
	ext := path.Ext(file)
	return Path{
		Kind:     KindArtifact,
		Coord:    &asset.Coord{Namespace: strings.Join(dirs[:n-2], "."), Name: a, Version: v},
		Payload:  ext != ".pom" && ext != ".module" && ext != ".xml",
		Snapshot: snapshot,
	}, nil
}

// covering parses a checksum or signature path: p minus its last suffix is
// the target, whose coordinates it shares.
func covering(p, kind, algo string) (Path, error) {
	target := strings.TrimSuffix(p, path.Ext(p))
	t, err := ParsePath(target)
	if err != nil {
		return Path{}, err
	}
	return Path{Kind: kind, Coord: t.Coord, Target: target, Algo: algo, Snapshot: t.Snapshot}, nil
}
