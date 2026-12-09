package npm

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

const doc = `{
  "_id": "@demo/lib-a", "name": "@demo/lib-a", "readme": "hi", "custom": {"x": [1, 2]},
  "dist-tags": {"latest": "2.0.0", "next": "3.0.0-rc.1"},
  "versions": {
    "1.0.0": {"name": "@demo/lib-a", "version": "1.0.0", "big": 12345678901234567890,
      "dist": {"tarball": "https://registry.example/@demo/lib-a/-/lib-a-1.0.0.tgz"}},
    "1.1.0": {"name": "@demo/lib-a", "version": "1.1.0"},
    "2.0.0": {"name": "@demo/lib-a", "version": "2.0.0"},
    "3.0.0-rc.1": {"name": "@demo/lib-a", "version": "3.0.0-rc.1"}
  },
  "time": {"created": "2026-01-01T00:00:00.000Z", "1.0.0": "2026-01-01T00:00:00.000Z",
    "2.0.0": "2026-02-01T00:00:00.000Z", "unpublished": {"time": "x"}}
}`

func parse(t *testing.T, s string) *Packument {
	t.Helper()
	p, err := ParsePackument([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPackumentRoundTrip(t *testing.T) {
	p := parse(t, doc)
	if _, ok := p.Time["unpublished"]; ok {
		t.Error("non-string time entry kept")
	}
	var got map[string]any
	if err := json.Unmarshal(parse(t, string(p.Bytes())).Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["readme"] != "hi" || !reflect.DeepEqual(got["custom"], map[string]any{"x": []any{1.0, 2.0}}) {
		t.Errorf("top-level unknown fields lost: %v", got)
	}
	if b := string(p.Bytes()); !strings.Contains(b, `"big":12345678901234567890`) {
		t.Errorf("version unknown field not kept exactly: %s", b)
	}
	if p.Name() != "@demo/lib-a" {
		t.Errorf("Name() = %q", p.Name())
	}
}

func TestParsePackumentNulls(t *testing.T) {
	p := parse(t, `{"name": "a", "versions": null, "dist-tags": null}`)
	p.DistTags["latest"] = "1.0.0" // maps are writable
	if _, err := ParsePackument([]byte(`[1]`)); err == nil {
		t.Error("array accepted")
	}
	if _, err := ParsePackument([]byte(`null`)); err == nil {
		t.Error("null accepted")
	}
}

func TestAddVersion(t *testing.T) {
	p := NewPackument("@demo/lib-a")
	now := time.Date(2026, 12, 2, 17, 15, 0, 0, time.FixedZone("x", 7*3600))
	p.AddVersion("1.0.0", map[string]any{"version": "1.0.0"}, now)
	later := now.Add(time.Hour)
	p.AddVersion("1.1.0", map[string]any{"version": "1.1.0"}, later)
	want := map[string]string{
		"created":  "2026-12-02T10:15:00.000Z",
		"1.0.0":    "2026-12-02T10:15:00.000Z",
		"1.1.0":    "2026-12-02T11:15:00.000Z",
		"modified": "2026-12-02T11:15:00.000Z",
	}
	if !reflect.DeepEqual(p.Time, want) {
		t.Errorf("Time = %v, want %v", p.Time, want)
	}
	m := p.Versions["1.0.0"]
	if m["name"] != "@demo/lib-a" || m["_id"] != "@demo/lib-a@1.0.0" {
		t.Errorf("manifest = %v", m)
	}
	q := &Packument{}
	q.AddVersion("1.0.0", map[string]any{"name": "lib-b"}, now)
	if q.Name() != "lib-b" || string(q.Raw["_id"]) != `"lib-b"` {
		t.Errorf("top-level name not filled: %v", q.Raw)
	}
}

func TestFilter(t *testing.T) {
	p := parse(t, doc)
	if !p.Filter(func(v string) bool { return v != "2.0.0" }) {
		t.Error("Filter reported no change")
	}
	if _, ok := p.Versions["2.0.0"]; ok {
		t.Error("2.0.0 kept")
	}
	if _, ok := p.Time["2.0.0"]; ok {
		t.Error("time of 2.0.0 kept")
	}
	want := map[string]string{"latest": "1.1.0", "next": "3.0.0-rc.1"}
	if !reflect.DeepEqual(p.DistTags, want) {
		t.Errorf("DistTags = %v, want %v", p.DistTags, want)
	}
	if p.Filter(func(string) bool { return true }) {
		t.Error("no-op Filter reported a change")
	}

	p = parse(t, doc)
	p.Filter(func(v string) bool { return v == "3.0.0-rc.1" })
	want = map[string]string{"next": "3.0.0-rc.1"}
	if !reflect.DeepEqual(p.DistTags, want) {
		t.Errorf("only prereleases left: DistTags = %v, want %v", p.DistTags, want)
	}
}

func TestMerge(t *testing.T) {
	a := parse(t, `{"name": "lib-a", "readme": "a", "dist-tags": {"latest": "1.0.0"},
		"versions": {"1.0.0": {"from": "a"}}, "time": {"1.0.0": "ta"}}`)
	b := parse(t, `{"name": "lib-a", "readme": "b", "dist-tags": {"latest": "2.0.0", "beta": "3.0.0-beta.1", "gone": "9.0.0"},
		"versions": {"1.0.0": {"from": "b"}, "2.0.0": {"from": "b"}, "3.0.0-beta.1": {}}, "time": {"1.0.0": "tb", "2.0.0": "tb2"}}`)
	r := Merge([]*Packument{nil, a, b})
	if r.Versions["1.0.0"]["from"] != "a" || r.Versions["2.0.0"]["from"] != "b" {
		t.Errorf("versions = %v", r.Versions)
	}
	if want := map[string]string{"1.0.0": "ta", "2.0.0": "tb2"}; !reflect.DeepEqual(r.Time, want) {
		t.Errorf("Time = %v, want %v", r.Time, want)
	}
	if want := map[string]string{"latest": "1.0.0", "beta": "3.0.0-beta.1", "gone": "2.0.0"}; !reflect.DeepEqual(r.DistTags, want) {
		t.Errorf("DistTags = %v, want %v", r.DistTags, want)
	}
	if string(r.Raw["readme"]) != `"a"` {
		t.Errorf("readme = %s", r.Raw["readme"])
	}
	if len(a.Versions) != 1 || len(a.DistTags) != 1 {
		t.Error("Merge modified the first member")
	}
	if Merge(nil) != nil {
		t.Error("Merge(nil) != nil")
	}
}

func TestRewriteTarballs(t *testing.T) {
	url := func(file string) string { return "https://gw.example/repo/npm/x/-/" + file }
	p := parse(t, doc)
	p.RewriteTarballs(url)
	for v, want := range map[string]string{
		"1.0.0": "https://gw.example/repo/npm/x/-/lib-a-1.0.0.tgz",
		"1.1.0": "https://gw.example/repo/npm/x/-/lib-a-1.1.0.tgz",
	} {
		if got := p.Versions[v]["dist"].(map[string]any)["tarball"]; got != want {
			t.Errorf("%s tarball = %v, want %s", v, got, want)
		}
	}
	u := parse(t, `{"name": "lib-b", "versions": {"1.0.0": {"dist": {"tarball": "lib-b-1.0.0.tgz"}}, "2.0.0": {}}}`)
	u.RewriteTarballs(url)
	for v, want := range map[string]string{
		"1.0.0": "https://gw.example/repo/npm/x/-/lib-b-1.0.0.tgz",
		"2.0.0": "https://gw.example/repo/npm/x/-/lib-b-2.0.0.tgz",
	} {
		if got := u.Versions[v]["dist"].(map[string]any)["tarball"]; got != want {
			t.Errorf("%s tarball = %v, want %s", v, got, want)
		}
	}
}
