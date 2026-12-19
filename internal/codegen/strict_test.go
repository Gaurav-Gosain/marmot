package codegen

import (
	"os"
	"testing"
)

// TestMain runs the tests with MARMOT_PASSCHECK_STRICT=1: a checker reject
// fails a build, never falls back (codegen fallback.go). A test of the
// fallback sets it off itself.
func TestMain(m *testing.M) {
	if os.Getenv("MARMOT_PASSCHECK_STRICT") == "" {
		os.Setenv("MARMOT_PASSCHECK_STRICT", "1")
	}
	os.Exit(m.Run())
}
