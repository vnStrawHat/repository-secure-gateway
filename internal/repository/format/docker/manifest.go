package docker

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"mime"
	"slices"
	"strings"
)

// Manifest media types.
const (
	MediaOCIManifest    = "application/vnd.oci.image.manifest.v1+json"
	MediaOCIIndex       = "application/vnd.oci.image.index.v1+json"
	MediaDockerManifest = "application/vnd.docker.distribution.manifest.v2+json"
	MediaDockerList     = "application/vnd.docker.distribution.manifest.list.v2+json"
)

// ManifestMediaTypes are the accepted manifest media types.
var ManifestMediaTypes = []string{MediaOCIManifest, MediaOCIIndex, MediaDockerManifest, MediaDockerList}

// Manifest is what the registry needs from a manifest: its media type and
// the digests it references.
type Manifest struct {
	MediaType string
	Blobs     []string // config + layer digests (image manifests)
	Manifests []string // child manifest digests (index / list)
	// Image manifests: the config media type and the stored layers in
	// order, bottom first (image scans, spec 030).
	ConfigMediaType string
	Layers          []manifestDescriptor
}

// manifestDescriptor is a content descriptor inside a manifest.
type manifestDescriptor struct {
	MediaType string `json:"mediaType"`
	Digest    string `json:"digest"`
}

// Layer media types that are never stored (their bytes live elsewhere).
const (
	mediaForeignLayer         = "application/vnd.docker.image.rootfs.foreign.diff.tar.gzip"
	mediaNondistributablePref = "application/vnd.oci.image.layer.nondistributable."
)

// ParseManifest parses a manifest body. The media type is the body's
// mediaType field when present, else contentType (parameters stripped);
// when both are set they must agree.
func ParseManifest(contentType string, body []byte) (*Manifest, error) {
	var doc struct {
		SchemaVersion int                  `json:"schemaVersion"`
		MediaType     string               `json:"mediaType"`
		Config        *manifestDescriptor  `json:"config"`
		Layers        []manifestDescriptor `json:"layers"`
		Manifests     []manifestDescriptor `json:"manifests"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("manifest: %w", err)
	}
	header, _, err := mime.ParseMediaType(contentType)
	if err != nil { // empty or invalid: no header
		header = ""
	}
	mt := doc.MediaType
	switch {
	case mt == "":
		mt = header
	case header != "" && header != mt:
		return nil, fmt.Errorf("manifest: media type %q does not match content type %q", mt, header)
	}
	if !slices.Contains(ManifestMediaTypes, mt) {
		return nil, fmt.Errorf("manifest: unsupported media type %q", mt)
	}
	if doc.SchemaVersion != 2 {
		return nil, fmt.Errorf("manifest: unsupported schema version %d", doc.SchemaVersion)
	}
	m := &Manifest{MediaType: mt}
	if mt == MediaOCIIndex || mt == MediaDockerList {
		for _, d := range doc.Manifests {
			if !IsDigest(d.Digest) {
				return nil, fmt.Errorf("manifest: invalid child digest %q", d.Digest)
			}
			m.Manifests = append(m.Manifests, d.Digest)
		}
		return m, nil
	}
	if doc.Config == nil || !IsDigest(doc.Config.Digest) {
		return nil, fmt.Errorf("manifest: missing or invalid config descriptor")
	}
	m.Blobs = append(m.Blobs, doc.Config.Digest)
	m.ConfigMediaType = doc.Config.MediaType
	for _, l := range doc.Layers {
		if l.MediaType == mediaForeignLayer || strings.HasPrefix(l.MediaType, mediaNondistributablePref) {
			continue
		}
		if !IsDigest(l.Digest) {
			return nil, fmt.Errorf("manifest: invalid layer digest %q", l.Digest)
		}
		m.Blobs = append(m.Blobs, l.Digest)
		m.Layers = append(m.Layers, l)
	}
	return m, nil
}

// Digest returns the sha256 digest of b ("sha256:<hex>").
func Digest(b []byte) string {
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}
