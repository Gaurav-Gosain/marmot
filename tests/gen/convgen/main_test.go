package main

import (
	"bytes"
	"os"
	"testing"
)

// TestUpToDate: tests/run/std/reflect/conv_matrix.go is what the generator writes.
func TestUpToDate(t *testing.T) {
	const path = "../../run/std/reflect/conv_matrix.go"
	have, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(have, generate()) {
		t.Fatalf("%s is out of date: run go run ./tests/gen/convgen > tests/run/std/reflect/conv_matrix.go and regenerate its golden", path)
	}
}
