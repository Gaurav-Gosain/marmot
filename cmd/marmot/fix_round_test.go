package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/diag"
)

// The real missing-import suggestions all insert at the same position.
// Substitute the Go type checker for the build and run the command's loop.
func TestFixImportRounds(t *testing.T) {
	uses := []string{"fmt.Print", "strings.Trim", "bytes.Equal", "strconv.Itoa", "sort.Ints"}
	for _, n := range []int{2, 5} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.org/p\n"), 0644); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "a.go")
			src := "package p\nvar _ = " + strings.Join(uses[:n], "\nvar _ = ") + "\n"
			if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
			imp := importer.Default()
			calls := 0
			build := func(_ func(string, []byte)) error {
				calls++
				fset := token.NewFileSet()
				file, err := parser.ParseFile(fset, path, nil, 0)
				if err != nil {
					t.Fatal(err)
				}
				var msgs []string
				cfg := types.Config{Importer: imp, Error: func(err error) { msgs = append(msgs, err.Error()) }}
				if _, err := cfg.Check("p", fset, []*ast.File{file}, nil); err != nil {
					return errors.New(strings.Join(msgs, "\n"))
				}
				return nil
			}
			done, last, err := fixRounds(&diag.Reporter{Dir: dir}, nil, false, build)
			if err != nil || len(done) != min(n, 4) || calls != len(done)+1 || len(last) != n-len(done) {
				t.Fatalf("%d builds, applied %v, remaining %v, error %v", calls, done, last, err)
			}
			if n == 5 && last[0].Message != "undefined: sort" {
				t.Fatalf("unexpected remaining diagnosis: %v", last)
			}
		})
	}
}
