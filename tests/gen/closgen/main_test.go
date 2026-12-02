package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// TestUpToDate checks tests/run/core/closure_nest_matrix.go against the generator.
func TestUpToDate(t *testing.T) {
	got, err := os.ReadFile(filepath.Join("..", "..", "..", path))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, program()) {
		t.Errorf("%s is stale: run go run ./tests/gen/closgen", path)
	}
}
