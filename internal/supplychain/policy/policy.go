// Package policy decides whether a component version may be served
// (allow, warn, block). M4 ships only the seam: AllowAll.
package policy

import (
	"context"

	"rsg/internal/storage/asset"
)

const (
	Allow = "allow"
	Warn  = "warn"
	Block = "block"
)

type Decision struct {
	Action  string   `json:"action"` // Allow | Warn | Block
	Reasons []string `json:"reasons"`
}

// Target is the repository a decision is made for.
type Target struct {
	RepoID           int64
	RepoName, Format string
}

type Evaluator interface {
	Check(ctx context.Context, t Target, c asset.Coord) (Decision, error)
	Filter(ctx context.Context, t Target, namespace, name string, versions []string) (map[string]Decision, error)
	CheckImage(ctx context.Context, t Target, image string, ms []ImageMatch) (Decision, error)
}

// AllowAll allows everything.
type AllowAll struct{}

var _ Evaluator = AllowAll{}

func (AllowAll) Check(context.Context, Target, asset.Coord) (Decision, error) {
	return Decision{Action: Allow}, nil
}

func (AllowAll) CheckImage(context.Context, Target, string, []ImageMatch) (Decision, error) {
	return Decision{Action: Allow}, nil
}

func (AllowAll) Filter(_ context.Context, _ Target, _, _ string, versions []string) (map[string]Decision, error) {
	m := make(map[string]Decision, len(versions))
	for _, v := range versions {
		m[v] = Decision{Action: Allow}
	}
	return m, nil
}
