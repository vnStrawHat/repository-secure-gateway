package docker

import (
	"strings"
	"testing"
)

func TestParsePath(t *testing.T) {
	dg := "sha256:" + strings.Repeat("ab", 32)
	good := []struct {
		in                     string
		kind, repo, image, ref string
	}{
		{"/v2/", "ping", "", "", ""},
		{"/v2", "ping", "", "", ""},
		{"/v2/docker-hosted/alpine/manifests/3.20", "manifest", "docker-hosted", "alpine", "3.20"},
		{"/v2/docker-hosted/demo/alpine/manifests/latest", "manifest", "docker-hosted", "demo/alpine", "latest"},
		{"/v2/hub/library/team/app/manifests/" + dg, "manifest", "hub", "library/team/app", dg},
		{"/v2/hub/my_img/manifests/V1_x", "manifest", "hub", "my_img", "V1_x"},
		{"/v2/r/a.b-c/blobs/" + dg, "blob", "r", "a.b-c", dg},
		{"/v2/r/blobs/blobs/" + dg, "blob", "r", "blobs", dg},
		{"/v2/r/blobs/manifests/latest", "manifest", "r", "blobs", "latest"},
		{"/v2/r/x/manifests/blobs/" + dg, "blob", "r", "x/manifests", dg},
		{"/v2/r/x/manifests/manifests/v1", "manifest", "r", "x/manifests", "v1"},
		{"/v2/r/tags/tags/list", "tags", "r", "tags", ""},
		{"/v2/r/img/blobs/uploads/", "uploads", "r", "img", ""},
		{"/v2/r/img/blobs/uploads", "uploads", "r", "img", ""},
		{"/v2/r/blobs/blobs/uploads/", "uploads", "r", "blobs", ""},
		{"/v2/r/img/blobs/uploads/0b1c-4d5e-AF", "upload", "r", "img", "0b1c-4d5e-AF"},
		{"/v2/r/a/b/tags/list", "tags", "r", "a/b", ""},
	}
	for _, c := range good {
		p, err := ParsePath(c.in)
		if err != nil || p != (Path{Kind: c.kind, Repo: c.repo, Image: c.image, Ref: c.ref}) {
			t.Errorf("%s: %+v %v", c.in, p, err)
		}
	}
	bad := []string{
		"", "/", "/v1/r/img/manifests/x", "/v2//img/manifests/x", "/v2/r", "/v2/r/",
		"/v2/r/manifests/latest", "/v2/r/blobs/uploads/", "/v2/r/blobs/" + dg, "/v2/r/tags/list",
		"/v2/R/img/manifests/x", "/v2/r/Img/manifests/x", "/v2/.r/img/manifests/x", "/v2/-r/img/manifests/x",
		"/v2/r/img//manifests/x", "/v2/r/../manifests/x", "/v2/r/img/../manifests/x", "/v2/r/img/manifests/..",
		"/v2/r/a__b/manifests/x", "/v2/r/img-/manifests/x", "/v2/r/img/manifests/x/",
		"/v2/r/img/manifests/.x", "/v2/r/img/manifests/" + strings.Repeat("t", 129), "/v2/r/img/manifests/",
		"/v2/r/img/manifests/sha256:" + strings.Repeat("AB", 32), "/v2/r/img/manifests/sha512:" + strings.Repeat("ab", 64),
		"/v2/r/img/blobs/latest", "/v2/r/img/blobs/sha256:abc", "/v2/r/img/blobs/" + dg + "/",
		"/v2/r/img/blobs/uploads/a_b", "/v2/r/img/blobs/uploads/" + strings.Repeat("a", 65), "/v2/r/img/blobs/uploads//",
		"/v2/r/img/tags/list/", "/v2/r/img/tags/other", "/v2/r/img", "/v2/" + strings.Repeat("r", 65) + "/img/tags/list",
	}
	for _, in := range bad {
		if p, err := ParsePath(in); err == nil {
			t.Errorf("%s: want error, got %+v", in, p)
		}
	}
}

func TestIsDigestIsTag(t *testing.T) {
	if !IsDigest("sha256:"+strings.Repeat("0f", 32)) || IsDigest("sha256:"+strings.Repeat("0F", 32)) ||
		IsDigest("sha256:"+strings.Repeat("0", 63)) || IsDigest(strings.Repeat("0", 64)) {
		t.Error("IsDigest")
	}
	for _, s := range []string{"latest", "3.20", "_x", "A-b.c_d", strings.Repeat("t", 128)} {
		if !IsTag(s) {
			t.Errorf("IsTag(%q) = false", s)
		}
	}
	for _, s := range []string{"", ".x", "-x", "a/b", "a:b", strings.Repeat("t", 129)} {
		if IsTag(s) {
			t.Errorf("IsTag(%q) = true", s)
		}
	}
}
