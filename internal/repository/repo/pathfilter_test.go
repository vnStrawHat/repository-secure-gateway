package repo_test

import (
	"context"
	"errors"
	"testing"

	"rsg/internal/repository/repo"
	"rsg/internal/security/audit"
)

func TestPathFilterMatching(t *testing.T) {
	allow := &repo.PathFilter{Mode: "allow", Patterns: []string{"org/example/**", "*.pom"}}
	block := &repo.PathFilter{Mode: "block", Patterns: []string{"com/internal/**"}}
	cases := []struct {
		f    *repo.PathFilter
		path string
		want bool
	}{
		{allow, "/org/example/a/1.0/a-1.0.jar", true},
		{allow, "x.pom", true},
		{allow, "/dir/x.pom", false}, // * stays inside one segment
		{allow, "/com/other/b.jar", false},
		{block, "/com/internal/secret/1/s.jar", false},
		{block, "/com/public/p.jar", true},
		{nil, "/anything", true},
	}
	for _, c := range cases {
		if got := c.f.Allows(c.path); got != c.want {
			t.Errorf("%v.Allows(%q) = %v", c.f, c.path, got)
		}
	}
}

func TestPathFilterValidationAndStatus(t *testing.T) {
	s, _ := newStore(t)
	ctx := context.Background()
	r := proxy("p1", "maven")
	r.Proxy.PathFilter = &repo.PathFilter{Mode: "deny", Patterns: []string{""}}
	var ve *repo.ValidationError
	if err := s.Create(ctx, r, audit.Entry{Actor: "t"}); !errors.As(err, &ve) ||
		ve.Fields["proxy.path_filter.mode"] == "" || ve.Fields["proxy.path_filter.patterns[0]"] == "" {
		t.Fatalf("validation: %v", err)
	}
	r = proxy("p1", "maven")
	r.Proxy.PathFilter = &repo.PathFilter{Mode: "block", Patterns: []string{"com/internal/**"}}
	mustCreate(t, s, r)
	if got := get(t, s, "p1"); got.Proxy.PathFilter == nil || got.Proxy.PathFilter.Allows("/com/internal/x") {
		t.Fatalf("path filter not stored: %+v", got.Proxy)
	}
	if err := s.SetStatus(ctx, "p1", "circuit_open"); err != nil {
		t.Fatal(err)
	}
	if get(t, s, "p1").Status != "circuit_open" {
		t.Fatal("status not visible after SetStatus (cache)")
	}
	if err := s.SetStatus(ctx, "nope", "active"); !errors.Is(err, repo.ErrNotFound) {
		t.Fatalf("unknown repo: %v", err)
	}
}
