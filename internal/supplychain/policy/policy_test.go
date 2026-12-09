package policy

import (
	"context"
	"testing"

	"rsg/internal/storage/asset"
)

func TestAllowAll(t *testing.T) {
	ctx := context.Background()
	if d, err := (AllowAll{}).Check(ctx, Target{}, asset.Coord{Name: "x"}); err != nil || d.Action != Allow {
		t.Fatalf("Check: %v %v", d, err)
	}
	m, err := AllowAll{}.Filter(ctx, Target{}, "", "x", []string{"1", "2"})
	if err != nil || len(m) != 2 || m["1"].Action != Allow || m["2"].Action != Allow {
		t.Fatalf("Filter: %v %v", m, err)
	}
}
