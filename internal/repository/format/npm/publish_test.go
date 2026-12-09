package npm

import (
	"bytes"
	"crypto/sha1"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

var tarball = []byte("\x1f\x8b\x08\x00fake tarball bytes")

// body builds the publish body the npm client sends for name@v; edit may
// change it before encoding.
func body(t *testing.T, name, v string, edit func(m map[string]any)) []byte {
	t.Helper()
	sha := sha1.Sum(tarball)
	sri := sha512.Sum512(tarball)
	m := map[string]any{
		"_id": name, "name": name, "readme": "x",
		"dist-tags": map[string]any{"latest": v},
		"versions": map[string]any{v: map[string]any{
			"name": name, "version": v, "custom": 1,
			"dist": map[string]any{
				"shasum":    hex.EncodeToString(sha[:]),
				"integrity": "sha512-" + base64.StdEncoding.EncodeToString(sri[:]),
				"tarball":   "https://gw.example/" + name + "/-/" + name + "-" + v + ".tgz",
			},
		}},
		"_attachments": map[string]any{name + "-" + v + ".tgz": map[string]any{
			"content_type": "application/octet-stream",
			"data":         base64.StdEncoding.EncodeToString(tarball),
			"length":       len(tarball),
		}},
	}
	if edit != nil {
		edit(m)
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParsePublish(t *testing.T) {
	for _, tc := range []struct{ name, file string }{
		{"lib-a", "lib-a-1.0.0-beta.1.tgz"},
		{"@demo/lib-a", "lib-a-1.0.0-beta.1.tgz"},
	} {
		p, err := ParsePublish(body(t, tc.name, "1.0.0-beta.1", nil))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if p.Name != tc.name || p.DistTags["latest"] != "1.0.0-beta.1" || p.Versions["1.0.0-beta.1"]["custom"] != json.Number("1") {
			t.Errorf("%s: %+v", tc.name, p)
		}
		if len(p.Attachments) != 1 || !bytes.Equal(p.Attachments[tc.file], tarball) {
			t.Errorf("%s: attachments = %v, want key %s", tc.name, p.Attachments, tc.file)
		}
	}
}

func TestParsePublishErrors(t *testing.T) {
	ver := func(m map[string]any) map[string]any { return m["versions"].(map[string]any)["1.0.0"].(map[string]any) }
	dist := func(m map[string]any) map[string]any { return ver(m)["dist"].(map[string]any) }
	att := func(m map[string]any) map[string]any {
		return m["_attachments"].(map[string]any)["lib-a-1.0.0.tgz"].(map[string]any)
	}
	for _, tc := range []struct {
		want string
		edit func(m map[string]any)
	}{
		{"no package name", func(m map[string]any) { delete(m, "name") }},
		{"invalid package name", func(m map[string]any) { m["name"] = "a/b" }},
		{"exactly one version, got 0", func(m map[string]any) { m["versions"] = map[string]any{} }},
		{"exactly one version, got 2", func(m map[string]any) { m["versions"].(map[string]any)["2.0.0"] = ver(m) }},
		{"exactly one attachment, got 2", func(m map[string]any) { m["_attachments"].(map[string]any)["extra.bin"] = att(m) }},
		{"manifest name", func(m map[string]any) { ver(m)["name"] = "lib-b" }},
		{"manifest version", func(m map[string]any) { ver(m)["version"] = "1.0.1" }},
		{"not valid base64", func(m map[string]any) { att(m)["data"] = "***" }},
		{"length is missing", func(m map[string]any) { delete(att(m), "length") }},
		{"length 1 does not match", func(m map[string]any) { att(m)["length"] = 1 }},
		{"dist.shasum is missing", func(m map[string]any) { delete(dist(m), "shasum") }},
		{"dist.shasum does not match", func(m map[string]any) { dist(m)["shasum"] = strings.Repeat("0", 40) }},
		{"sha512-<base64>", func(m map[string]any) { dist(m)["integrity"] = "sha1-abc" }},
		{"dist.integrity is not valid base64", func(m map[string]any) { dist(m)["integrity"] = "sha512-***" }},
		{"dist.integrity does not match", func(m map[string]any) {
			dist(m)["integrity"] = "sha512-" + base64.StdEncoding.EncodeToString(make([]byte, 64))
		}},
	} {
		_, err := ParsePublish(body(t, "lib-a", "1.0.0", tc.edit))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v", tc.want, err)
		}
	}
	for _, v := range []string{"1.0.0/../x", "../1"} {
		if _, err := ParsePublish(body(t, "lib-a", v, nil)); err == nil || !strings.Contains(err.Error(), "invalid version") {
			t.Errorf("version %q: err = %v", v, err)
		}
	}
	if _, err := ParsePublish([]byte(`{`)); err == nil {
		t.Error("truncated body accepted")
	}
	// integrity is optional.
	if _, err := ParsePublish(body(t, "lib-a", "1.0.0", func(m map[string]any) { delete(dist(m), "integrity") })); err != nil {
		t.Errorf("without integrity: %v", err)
	}
}
