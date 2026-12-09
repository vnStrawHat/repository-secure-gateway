package docker

import (
	"errors"
	"regexp"
	"strings"
)

// Path is a parsed registry request path.
type Path struct {
	Kind  string // "ping" | "manifest" | "blob" | "uploads" (POST start) | "upload" (session) | "tags"
	Repo  string
	Image string // one or more segments
	Ref   string // tag or digest (manifest), digest (blob), uuid (upload)
}

var (
	errRegistryPath = errors.New("not a registry path")
	reRepoName      = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
	reImageSegment  = regexp.MustCompile(`^[a-z0-9]+([._-][a-z0-9]+)*$`)
	reTag           = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9._-]{0,127}$`)
	reDigest        = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
	reUploadUUID    = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)
)

// IsDigest reports whether s is a sha256 digest ("sha256:" + 64 lowercase hex).
func IsDigest(s string) bool { return reDigest.MatchString(s) }

// IsTag reports whether s is a valid tag.
func IsTag(s string) bool { return reTag.MatchString(s) }

// ParsePath parses p, the URL path starting with "/v2/". The suffix is
// matched from the right, so image segments may themselves be named
// "manifests", "blobs" or "tags".
func ParsePath(p string) (Path, error) {
	if p == "/v2/" || p == "/v2" {
		return Path{Kind: "ping"}, nil
	}
	rest, ok := strings.CutPrefix(p, "/v2/")
	if !ok {
		return Path{}, errRegistryPath
	}
	// A trailing slash is allowed only on the upload start path.
	if strings.HasSuffix(rest, "/blobs/uploads/") {
		rest = strings.TrimSuffix(rest, "/")
	}
	segs := strings.Split(rest, "/")
	n := len(segs) // repo, at least one image segment, two or three suffix segments
	if n < 4 || !reRepoName.MatchString(segs[0]) {
		return Path{}, errRegistryPath
	}
	last := segs[n-1]
	// Suffix candidates; one whose ref does not validate falls through.
	for _, c := range []struct {
		kind string
		size int // suffix segments, ref included
		ok   bool
	}{
		{"upload", 3, segs[n-3] == "blobs" && segs[n-2] == "uploads" && reUploadUUID.MatchString(last)},
		{"uploads", 2, segs[n-2] == "blobs" && last == "uploads"},
		{"tags", 2, segs[n-2] == "tags" && last == "list"},
		{"manifest", 2, segs[n-2] == "manifests" && (IsTag(last) || IsDigest(last))},
		{"blob", 2, segs[n-2] == "blobs" && IsDigest(last)},
	} {
		image := segs[1 : n-c.size]
		if !c.ok || !validImage(image) {
			continue
		}
		out := Path{Kind: c.kind, Repo: segs[0], Image: strings.Join(image, "/")}
		if c.kind != "uploads" && c.kind != "tags" {
			out.Ref = last
		}
		return out, nil
	}
	return Path{}, errRegistryPath
}

// validImage reports whether segs is a non-empty list of image name segments.
func validImage(segs []string) bool {
	for _, s := range segs {
		if !reImageSegment.MatchString(s) {
			return false
		}
	}
	return len(segs) > 0
}
