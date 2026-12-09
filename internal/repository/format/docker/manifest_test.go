package docker

import (
	"reflect"
	"strings"
	"testing"
)

// manifestTestDigest returns a valid digest made of one repeated hex digit.
func manifestTestDigest(c string) string { return "sha256:" + strings.Repeat(c, 64) }

func TestParseManifest(t *testing.T) {
	d1, d2, d3, d4 := manifestTestDigest("1"), manifestTestDigest("2"), manifestTestDigest("3"), manifestTestDigest("4")
	ociImage := `{
  "schemaVersion": 2,
  "mediaType": "application/vnd.oci.image.manifest.v1+json",
  "config": {"mediaType": "application/vnd.oci.image.config.v1+json", "digest": "` + d1 + `", "size": 581},
  "layers": [
    {"mediaType": "application/vnd.oci.image.layer.v1.tar+gzip", "digest": "` + d2 + `", "size": 3623807},
    {"mediaType": "application/vnd.oci.image.layer.v1.tar+gzip", "digest": "` + d3 + `", "size": 120}
  ],
  "annotations": {"org.opencontainers.image.created": "2026-11-30T00:00:00Z"}
}`
	ociImageNoType := `{"schemaVersion": 2,
  "config": {"mediaType": "application/vnd.oci.image.config.v1+json", "digest": "` + d1 + `", "size": 2},
  "layers": []}`
	dockerImage := `{
  "schemaVersion": 2,
  "mediaType": "application/vnd.docker.distribution.manifest.v2+json",
  "config": {"mediaType": "application/vnd.docker.container.image.v1+json", "size": 1472, "digest": "` + d1 + `"},
  "layers": [
    {"mediaType": "application/vnd.docker.image.rootfs.diff.tar.gzip", "size": 3401613, "digest": "` + d2 + `"},
    {"mediaType": "application/vnd.docker.image.rootfs.foreign.diff.tar.gzip", "size": 9, "digest": "` + d3 + `",
     "urls": ["https://files.example/layer.tar.gz"]},
    {"mediaType": "application/vnd.oci.image.layer.nondistributable.v1.tar+gzip", "size": 9, "digest": "sha256:skipped"}
  ]
}`
	ociIndex := `{
  "schemaVersion": 2,
  "mediaType": "application/vnd.oci.image.index.v1+json",
  "manifests": [
    {"mediaType": "application/vnd.oci.image.manifest.v1+json", "size": 1024, "digest": "` + d1 + `",
     "platform": {"architecture": "amd64", "os": "linux"}},
    {"mediaType": "application/vnd.oci.image.manifest.v1+json", "size": 1024, "digest": "` + d4 + `",
     "platform": {"architecture": "arm64", "os": "linux", "variant": "v8"}}
  ]
}`
	dockerList := `{
  "schemaVersion": 2,
  "mediaType": "application/vnd.docker.distribution.manifest.list.v2+json",
  "manifests": [
    {"mediaType": "application/vnd.docker.distribution.manifest.v2+json", "size": 528, "digest": "` + d2 + `",
     "platform": {"architecture": "amd64", "os": "linux"}}
  ]
}`
	good := []struct {
		name, ct, body string
		want           Manifest
	}{
		{"oci image", MediaOCIManifest, ociImage, Manifest{MediaType: MediaOCIManifest, Blobs: []string{d1, d2, d3}}},
		{"oci image, no header", "", ociImage, Manifest{MediaType: MediaOCIManifest, Blobs: []string{d1, d2, d3}}},
		{"type from header with params", MediaOCIManifest + "; charset=utf-8", ociImageNoType, Manifest{MediaType: MediaOCIManifest, Blobs: []string{d1}}},
		{"docker image, foreign layers skipped", MediaDockerManifest, dockerImage, Manifest{MediaType: MediaDockerManifest, Blobs: []string{d1, d2}}},
		{"oci index", MediaOCIIndex, ociIndex, Manifest{MediaType: MediaOCIIndex, Manifests: []string{d1, d4}}},
		{"docker list", "invalid;;", dockerList, Manifest{MediaType: MediaDockerList, Manifests: []string{d2}}},
	}
	for _, c := range good {
		m, err := ParseManifest(c.ct, []byte(c.body))
		if err != nil || m.MediaType != c.want.MediaType || !reflect.DeepEqual(m.Blobs, c.want.Blobs) || !reflect.DeepEqual(m.Manifests, c.want.Manifests) {
			t.Errorf("%s: %+v %v", c.name, m, err)
		}
	}
	if m, _ := ParseManifest(MediaDockerManifest, []byte(dockerImage)); m.ConfigMediaType != "application/vnd.docker.container.image.v1+json" ||
		len(m.Layers) != 1 || m.Layers[0].Digest != d2 {
		t.Errorf("config and layers for image scans: %+v", m)
	}
	bad := []struct{ name, ct, body string }{
		{"not json", MediaOCIManifest, `{`},
		{"no media type", "", ociImageNoType},
		{"generic header only", "application/json", ociImageNoType},
		{"schema 1", "", `{"schemaVersion": 1, "mediaType": "` + MediaDockerManifest + `", "config": {"digest": "` + d1 + `"}}`},
		{"schema 1 signed", "application/vnd.docker.distribution.manifest.v1+prettyjws", `{"schemaVersion": 1, "name": "x", "tag": "y", "fsLayers": []}`},
		{"header disagrees", MediaDockerManifest, ociImage},
		{"list under image header", MediaDockerManifest, dockerList},
		{"unknown body type", "", `{"schemaVersion": 2, "mediaType": "application/vnd.example.thing+json"}`},
		{"missing config", MediaOCIManifest, `{"schemaVersion": 2, "layers": []}`},
		{"invalid config digest", MediaOCIManifest, `{"schemaVersion": 2, "config": {"digest": "sha256:abc"}}`},
		{"invalid layer digest", MediaOCIManifest, strings.Replace(ociImage, d3, "sha512:"+strings.Repeat("3", 128), 1)},
		{"uppercase layer digest", MediaOCIManifest, strings.Replace(ociImage, d2, "sha256:"+strings.Repeat("A", 64), 1)},
		{"invalid child digest", MediaOCIIndex, strings.Replace(ociIndex, d4, "sha256:zz", 1)},
	}
	for _, c := range bad {
		if m, err := ParseManifest(c.ct, []byte(c.body)); err == nil {
			t.Errorf("%s: want error, got %+v", c.name, m)
		}
	}
}

func TestDigest(t *testing.T) {
	if got := Digest(nil); got != "sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" {
		t.Errorf("Digest(nil) = %s", got)
	}
	if got := Digest([]byte("abc")); got != "sha256:ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" || !IsDigest(got) {
		t.Errorf("Digest(abc) = %s", got)
	}
}
