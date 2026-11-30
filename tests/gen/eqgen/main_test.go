package main

import (
	"bytes"
	"os"
	"testing"
)

// TestUpToDate: tests/run/core/eq_matrix.go is what the generator writes.
func TestUpToDate(t *testing.T) {
	const path = "../../run/core/eq_matrix.go"
	have, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(have, generate()) {
		t.Fatalf("%s is out of date: run go run ./tests/gen/eqgen > tests/run/core/eq_matrix.go and regenerate its golden", path)
	}
}
