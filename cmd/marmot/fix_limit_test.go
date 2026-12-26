package main

import (
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/diag"
)

func TestFixRoundCap(t *testing.T) {
	t.Setenv("GOWORK", "off")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.org/cap\n"), 0644); err != nil {
		t.Fatal(err)
	}
	var paths []string
	for i := range 21 {
		path := filepath.Join(dir, fmt.Sprintf("a%d.go", i))
		if err := os.WriteFile(path, []byte("package p\nvar _ = []int{1\n}\n"), 0644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	// Each build exposes only the first remaining syntax error.
	calls := 0
	done, last, err := fixRounds(&diag.Reporter{Dir: dir}, nil, false, func(record func(string, []byte)) error {
		calls++
		for _, path := range paths {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			record(path, data)
			if _, err := parser.ParseFile(token.NewFileSet(), path, data, 0); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil || calls != 21 || len(done) != 20 || len(last) != 1 || last[0].Span.File != paths[20] {
		t.Fatalf("%d builds, %d fixes, %v remaining, error %v", calls, len(done), last, err)
	}
}
