package api_test

import (
	"os"
	"testing"

	"rsg/internal/supplychain/scanner/scannertest"
)

// TestMain lets the test binary act as the image scanner (spec 031).
func TestMain(m *testing.M) {
	scannertest.Fake()
	os.Exit(m.Run())
}
