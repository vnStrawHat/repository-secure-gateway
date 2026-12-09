package pypi_test

import (
	"context"
	"rsg/internal/repository/cleanup"
	"strings"
	"testing"

	"rsg/internal/repository/format/pypi"
)

// TestReindex: after cleanup removes files, the hosted project page lists
// only what is stored (spec 034).
func TestReindex(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	for _, v := range []string{"0.9", "1.0"} {
		if code, body := upload(e, "pypi-hosted", "demo-lib", v, "demo_lib-"+v+"-py3-none-any.whl", "whl "+v, nil); code != 200 {
			t.Fatalf("upload %s: %d %s", v, code, body)
		}
	}
	reindex := func() {
		t.Helper()
		if err := pypi.Reindex(ctx, e.Svc, "pypi-hosted", cleanup.Removed{Names: [][2]string{{"", "demo-lib"}}}); err != nil {
			t.Fatal(err)
		}
	}
	e.Pool.Exec(ctx, `DELETE FROM component WHERE version = '1.0'`)
	reindex()
	got := e.Want("GET", "/repo/pypi-hosted/simple/demo-lib/", "", 200)
	if strings.Contains(got, "demo_lib-1.0-") || !strings.Contains(got, "demo_lib-0.9-") {
		t.Fatalf("page: %s", got)
	}
	e.Pool.Exec(ctx, `DELETE FROM component`)
	reindex()
	e.Want("GET", "/repo/pypi-hosted/simple/demo-lib/", "", 404)
}
