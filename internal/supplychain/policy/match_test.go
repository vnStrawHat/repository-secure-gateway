package policy

import "testing"

func TestPackageMatches(t *testing.T) {
	cases := []struct {
		format, pattern, key string
		want                 bool
	}{
		{"maven", "org.springframework.*", "org.springframework.boot:spring-boot", true},
		{"maven", "org.springframework.*", "org.spring:x", false},
		{"maven", "com.acme:lib", "com.acme:lib", true},
		{"maven", "com.acme:lib", "com.acme:lib2", false},
		{"maven", "*:commons-*", "org.apache:commons-io", true},
		{"npm", "@Demo/*", "@demo/lib-a", true},
		{"npm", "lodash", "lodash.merge", false},
		{"pypi", "Requests", "requests", true},
		{"go", "golang.org/x/*", "golang.org/x/text", true},
		{"go", "Golang.org/x/*", "golang.org/x/text", false},
		{"docker", "library/*", "library/alpine", true},
		{"docker", "*", "anything/at/all", true},
	}
	for _, c := range cases {
		if got := PackageMatches(c.format, c.pattern, c.key); got != c.want {
			t.Errorf("%s %q %q: %v", c.format, c.pattern, c.key, got)
		}
	}
}

func TestVersionMatches(t *testing.T) {
	cases := []struct {
		format, rng, v string
		want           bool
	}{
		{"npm", "", "1.0.0", true},
		{"npm", "*", "1.0.0", true},
		{"npm", "1.2.3", "1.2.3", true},
		{"npm", "=1.2.3", "1.2.4", false},
		{"npm", ">=1.2.0, <2.0.0", "1.9.9", true},
		{"npm", ">=1.2.0, <2.0.0", "2.0.0", false},
		{"npm", ">1.0.0", "1.0.0", false},
		{"npm", "<=1.0.0", "1.0.0", true},
		{"maven", ">=2.17.1", "2.17.10", true},
		{"maven", "<2.17.1", "2.17.1-SNAPSHOT", true},
		{"pypi", ">=2.0", "2.0rc1", false},
		{"pypi", "<3", "2.32.4", true},
		{"go", ">=v0.3.8", "v0.21.0", true},
		{"go", ">=0.3.8", "v0.3.7", false},
		{"docker", "3.*", "3.20", true},
		{"docker", "3.*", "latest", false},
		{"docker", "latest", "latest", true},
	}
	for _, c := range cases {
		if got := VersionMatches(c.format, c.rng, c.v); got != c.want {
			t.Errorf("%s %q %q: %v", c.format, c.rng, c.v, got)
		}
	}
	for _, bad := range []string{">=", ">=1.0,", "1.0 2.0", "=>1.0"} {
		if ValidRange("npm", bad) {
			t.Errorf("%q accepted", bad)
		}
	}
	for _, good := range []string{"", "*", "1.0", ">=1.0, <2", " < 2 "} {
		if !ValidRange("npm", good) {
			t.Errorf("%q rejected", good)
		}
	}
}
