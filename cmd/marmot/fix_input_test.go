package main

import (
	"errors"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/marmot/internal/diag"
)

func TestFixOldDiagnosis(t *testing.T) {
	const old = "package p\nvar _ = []int{1\n}\n"
	const corrected = "package p\nvar _ = []int{12,\n}\n"
	for _, source := range []string{"parser", "timestamp"} {
		t.Run(source, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "a.go")
			if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.org/p\n"), 0644); err != nil {
				t.Fatal(err)
			}
			write := func(s string) {
				if err := os.WriteFile(path, []byte(s), 0644); err != nil {
					t.Fatal(err)
				}
			}
			write(old)
			calls := 0
			build := func(record func(string, []byte)) error {
				calls++
				if calls > 1 {
					return nil
				}
				if source == "parser" {
					record(path, []byte(old))
				}
				_, err := parser.ParseFile(token.NewFileSet(), path, old, 0)
				if err == nil {
					t.Fatal("expected a missing comma")
				}
				write(corrected)
				// Make the fallback independent of the filesystem clock resolution.
				if source == "timestamp" {
					future := time.Now().Add(time.Minute)
					if e := os.Chtimes(path, future, future); e != nil {
						t.Fatal(e)
					}
				}
				return err
			}
			done, _, err := fixRounds(&diag.Reporter{Dir: dir}, nil, false, build)
			data, _ := os.ReadFile(path)
			var rejected *diag.FixError
			if len(done) != 0 || !errors.As(err, &rejected) || rejected.Reason != "stale" || string(data) != corrected {
				t.Fatalf("applied %v, error %v, source %q", done, err, data)
			}
		})
	}
}
