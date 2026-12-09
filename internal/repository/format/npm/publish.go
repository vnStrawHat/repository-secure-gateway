package npm

import (
	"bytes"
	"crypto/sha1"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// Publish is the body of a publish request (PUT on the packument path).
type Publish struct {
	Name     string
	Versions map[string]map[string]any // exactly one
	DistTags map[string]string
	// Attachments maps the tarball file name to its content. The key is
	// always "<unscoped name>-<version>.tgz" (the form ParsePath accepts),
	// whatever key the client sent: the npm client sends
	// "<full name>-<version>.tgz", which for a scoped package contains "/".
	Attachments map[string][]byte
}

type attachment struct {
	Data   string `json:"data"`
	Length *int64 `json:"length"`
}

// ParsePublish decodes and validates a publish body: a valid package name,
// exactly one version and one attachment, the attachment length matching
// its data, the version's dist.shasum (sha1 hex, required) and dist.integrity
// ("sha512-<base64>", when present) matching the tarball, and the manifest's
// name and version (when present) matching the package and version key.
// Error messages are meant for the client.
func ParsePublish(b []byte) (*Publish, error) {
	var body struct {
		Name        string                    `json:"name"`
		Versions    map[string]map[string]any `json:"versions"`
		DistTags    map[string]string         `json:"dist-tags"`
		Attachments map[string]attachment     `json:"_attachments"`
	}
	if err := decode(b, &body); err != nil {
		return nil, fmt.Errorf("invalid publish body: %w", err)
	}
	if body.Name == "" {
		return nil, errors.New("publish body has no package name")
	}
	if p, err := ParsePath("/" + body.Name); err != nil || p.Kind != KindPackument || p.Package != body.Name {
		return nil, fmt.Errorf("invalid package name %q", body.Name)
	}
	if len(body.Versions) != 1 {
		return nil, fmt.Errorf("publish body must contain exactly one version, got %d", len(body.Versions))
	}
	if len(body.Attachments) != 1 {
		return nil, fmt.Errorf("publish body must contain exactly one attachment, got %d", len(body.Attachments))
	}
	var v string
	var m map[string]any
	for v, m = range body.Versions {
	}
	var key string
	var att attachment
	for key, att = range body.Attachments {
	}
	unscoped := body.Name[strings.LastIndex(body.Name, "/")+1:]
	file := unscoped + "-" + v + ".tgz"
	if p, err := ParsePath("/" + body.Name + "/-/" + file); err != nil || p.Version != v {
		return nil, fmt.Errorf("invalid version %q", v)
	}
	if m == nil {
		return nil, fmt.Errorf("version %s: manifest is empty", v)
	}
	if n, _ := m["name"].(string); n != body.Name {
		return nil, fmt.Errorf("version %s: manifest name %q does not match package %q", v, n, body.Name)
	}
	if mv, ok := m["version"]; ok && mv != v {
		return nil, fmt.Errorf("version %s: manifest version %v does not match", v, mv)
	}
	data, err := base64.StdEncoding.DecodeString(att.Data)
	if err != nil {
		return nil, fmt.Errorf("attachment %q: data is not valid base64", key)
	}
	if att.Length == nil {
		return nil, fmt.Errorf("attachment %q: length is missing", key)
	}
	if *att.Length != int64(len(data)) {
		return nil, fmt.Errorf("attachment %q: length %d does not match data size %d", key, *att.Length, len(data))
	}
	if err := checkDist(v, m, data); err != nil {
		return nil, err
	}
	return &Publish{
		Name:        body.Name,
		Versions:    body.Versions,
		DistTags:    body.DistTags,
		Attachments: map[string][]byte{file: data},
	}, nil
}

// checkDist verifies the manifest's dist.shasum and dist.integrity against
// the tarball.
func checkDist(v string, m map[string]any, data []byte) error {
	dist, _ := m["dist"].(map[string]any)
	shasum, _ := dist["shasum"].(string)
	if shasum == "" {
		return fmt.Errorf("version %s: dist.shasum is missing", v)
	}
	sum := sha1.Sum(data)
	if !strings.EqualFold(shasum, hex.EncodeToString(sum[:])) {
		return fmt.Errorf("version %s: dist.shasum does not match the tarball", v)
	}
	integrity, ok := dist["integrity"].(string)
	if !ok {
		if _, present := dist["integrity"]; present {
			return fmt.Errorf("version %s: dist.integrity must be a string", v)
		}
		return nil
	}
	enc, ok := strings.CutPrefix(integrity, "sha512-")
	if !ok {
		return fmt.Errorf("version %s: dist.integrity must be sha512-<base64>", v)
	}
	want, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		return fmt.Errorf("version %s: dist.integrity is not valid base64", v)
	}
	got := sha512.Sum512(data)
	if !bytes.Equal(want, got[:]) {
		return fmt.Errorf("version %s: dist.integrity does not match the tarball", v)
	}
	return nil
}
