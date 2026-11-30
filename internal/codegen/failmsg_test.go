package codegen

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/diag"
)

// failAllowed lists f.fail format strings that report a real gap in what
// marmot supports, so diag may file them as M0025 (not supported). Every
// other f.fail is a broken invariant of type-checked SSA: an internal error.
// Each entry needs a comment that names the user feature.
var failAllowed = map[string]bool{}

// TestFailMessagesAreNotUnsupported: no f.fail message in this package reads
// as "not supported by marmot" (M0025) to diag.Classify, unless failAllowed
// lists it. Issue 1 was an f.fail that said "not supported yet" for valid Go
// ([128]uint16 ==), which sent a user to the wrong page with no bug bundle.
func TestFailMessagesAreNotUnsupported(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	n := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(x ast.Node) bool {
			call, ok := x.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "fail" || len(call.Args) < 2 {
				return true
			}
			lit, ok := call.Args[1].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				t.Errorf("%s: fail with a format that is not a string literal", fset.Position(call.Pos()))
				return true
			}
			format, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Fatal(err)
			}
			n++
			args := make([]any, len(call.Args)-2)
			for i := range args {
				args[i] = "x"
			}
			// The shape of the message the driver prints: position, the
			// function (funcGen.fail), then the text.
			msg := "p.go:1:1: p.f: " + fmt.Sprintf(format, args...)
			if diag.Classify(msg) == diag.CodeUnsupported && !failAllowed[format] {
				t.Errorf("%s: %q is filed as %s (not supported); say internal error, or list it in failAllowed with the feature it names",
					fset.Position(call.Pos()), format, diag.CodeUnsupported)
			}
			return true
		})
	}
	if n < 20 {
		t.Fatalf("found %d f.fail calls, want at least 20: the walk is broken", n)
	}
}
