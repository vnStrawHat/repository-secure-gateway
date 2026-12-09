// Package helm serves Helm chart repositories (spec 040): an index of chart
// versions and the chart archives it points to.
package helm

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"time"

	"go.yaml.in/yaml/v3"

	"rsg/internal/supplychain/version"
)

// Entry is one chart version of an index. Fields keeps every field as read,
// scalars as their exact text (an unquoted appVersion 1.10 stays "1.10").
type Entry struct {
	Name, Version string
	URLs          []string
	Digest        string
	Fields        map[string]any
}

// Index maps chart names to their versions.
type Index map[string][]*Entry

// maxNodes bounds the work of one index; maxDepth bounds nesting.
const (
	maxNodes = 50_000_000
	maxDepth = 64
)

// ParseIndex reads an index in YAML or JSON. Entries without a URL or with
// a version that is not SemVer are dropped.
func ParseIndex(b []byte) (Index, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return nil, err
	}
	budget := maxNodes
	v, err := value(&doc, &budget, 0)
	if err != nil {
		return nil, err
	}
	top, _ := v.(map[string]any)
	entries, _ := top["entries"].(map[string]any)
	idx := Index{}
	for name, list := range entries {
		items, _ := list.([]any)
		for _, it := range items {
			f, ok := it.(map[string]any)
			if !ok {
				continue
			}
			e := entryOf(name, f)
			if e != nil {
				idx[name] = append(idx[name], e)
			}
		}
	}
	return idx, nil
}

func entryOf(name string, f map[string]any) *Entry {
	ver, _ := f["version"].(string)
	if !version.IsSemver(ver) {
		return nil
	}
	e := &Entry{Name: name, Version: ver, Fields: f}
	e.Digest, _ = f["digest"].(string)
	urls, _ := f["urls"].([]any)
	for _, u := range urls {
		if s, ok := u.(string); ok && s != "" {
			e.URLs = append(e.URLs, s)
		}
	}
	if len(e.URLs) == 0 {
		return nil
	}
	return e
}

// value converts a node: mappings and sequences recursively, booleans and
// nulls as such, every other scalar as its text.
func value(n *yaml.Node, budget *int, depth int) (any, error) {
	if *budget--; *budget < 0 || depth > maxDepth {
		return nil, errors.New("index too complex")
	}
	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) == 0 {
			return nil, nil
		}
		return value(n.Content[0], budget, depth)
	case yaml.AliasNode:
		// Generated indexes have none, and expanding them can multiply the work.
		return nil, errors.New("YAML aliases are not supported")
	case yaml.MappingNode:
		m := make(map[string]any, len(n.Content)/2)
		for i := 0; i+1 < len(n.Content); i += 2 {
			v, err := value(n.Content[i+1], budget, depth+1)
			if err != nil {
				return nil, err
			}
			m[n.Content[i].Value] = v
		}
		return m, nil
	case yaml.SequenceNode:
		s := make([]any, 0, len(n.Content))
		for _, c := range n.Content {
			v, err := value(c, budget, depth+1)
			if err != nil {
				return nil, err
			}
			s = append(s, v)
		}
		return s, nil
	}
	switch n.Tag {
	case "!!bool":
		b, err := strconv.ParseBool(n.Value)
		if err != nil {
			return n.Value, nil
		}
		return b, nil
	case "!!null":
		return nil, nil
	}
	return n.Value, nil
}

// chartPath is where the gateway serves a chart archive.
func chartPath(name, ver string) string {
	return "/charts/" + name + "/" + name + "-" + ver + ".tgz"
}

// Render writes idx as JSON (valid YAML), newest version first, with
// relative URLs to the gateway's chart paths.
func Render(idx Index, generated time.Time) ([]byte, error) {
	out := make(map[string][]map[string]any, len(idx))
	for name, list := range idx {
		list = slices.Clone(list)
		slices.SortFunc(list, func(a, b *Entry) int { return version.CompareSemver(b.Version, a.Version) })
		for _, e := range list {
			f := make(map[string]any, len(e.Fields)+2)
			for k, v := range e.Fields {
				f[k] = v
			}
			f["name"], f["version"], f["urls"] = name, e.Version, []string{chartPath(name, e.Version)[1:]}
			if e.Digest != "" {
				f["digest"] = e.Digest
			}
			out[name] = append(out[name], f)
		}
	}
	return json.Marshal(map[string]any{"apiVersion": "v1", "entries": out, "generated": generated.UTC().Format(time.RFC3339)})
}

// find returns the entry of a version.
func (idx Index) find(name, ver string) *Entry {
	for _, e := range idx[name] {
		if e.Version == ver {
			return e
		}
	}
	return nil
}
