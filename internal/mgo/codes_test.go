package mgo

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/diag"
)

// TestMessagesClassify finds every error message that the lowering
// reports with a code (errAt, errorf and fail calls, Error literals) and
// checks that the diag code table gives the message the same code. A
// message that no pattern matches shows as uncoded in marmot build output.
func TestMessagesClassify(t *testing.T) {
	names, _ := filepath.Glob("*.go")
	fset := token.NewFileSet()
	var files []*ast.File
	consts := map[string]string{}
	for _, n := range names {
		if strings.HasSuffix(n, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, n, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
		ast.Inspect(f, func(nd ast.Node) bool {
			if vs, ok := nd.(*ast.ValueSpec); ok {
				for i, id := range vs.Names {
					if i < len(vs.Values) {
						if l, ok := vs.Values[i].(*ast.BasicLit); ok && l.Kind == token.STRING {
							consts[id.Name], _ = strconv.Unquote(l.Value)
						}
					}
				}
			}
			return true
		})
	}
	verb := regexp.MustCompile(`%[-+# 0-9.]*[a-zA-Z]`)
	text := func(e ast.Expr) (string, bool) {
		if c, ok := e.(*ast.CallExpr); ok {
			if sel, ok := c.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Sprintf" && len(c.Args) > 0 {
				e = c.Args[0]
			}
		}
		l, ok := e.(*ast.BasicLit)
		if !ok || l.Kind != token.STRING {
			return "", false
		}
		s, _ := strconv.Unquote(l.Value)
		return verb.ReplaceAllString(s, "x"), true
	}
	checked := 0
	check := func(at token.Pos, code ast.Expr, msg ast.Expr) {
		var want string
		switch c := code.(type) {
		case *ast.Ident:
			want = consts[c.Name]
		case *ast.BasicLit:
			want, _ = strconv.Unquote(c.Value)
		}
		m, ok := text(msg)
		if want == "" || !ok || m == "x" {
			return // a message made elsewhere, as in errorf(n, "%s", msg)
		}
		checked++
		if got := diag.Classify(m); got != want {
			t.Errorf("%s: %q is %s in the lowering, but the code table gives %s", fset.Position(at), m, want, got)
		}
	}
	for _, f := range files {
		ast.Inspect(f, func(nd ast.Node) bool {
			switch x := nd.(type) {
			case *ast.CallExpr:
				switch fn := x.Fun.(type) {
				case *ast.SelectorExpr:
					switch {
					case fn.Sel.Name == "errAt" && len(x.Args) == 3:
						check(x.Pos(), x.Args[1], x.Args[2])
					case fn.Sel.Name == "errorf" && len(x.Args) >= 2:
						check(x.Pos(), ast.NewIdent("CodeKernel"), x.Args[1])
					}
				case *ast.Ident:
					if fn.Name == "fail" && len(x.Args) == 1 {
						check(x.Pos(), ast.NewIdent("CodeKernel"), x.Args[0])
					}
				}
			case *ast.CompositeLit:
				var code, msg ast.Expr
				for _, el := range x.Elts {
					if kv, ok := el.(*ast.KeyValueExpr); ok {
						switch k, _ := kv.Key.(*ast.Ident); {
						case k != nil && k.Name == "Code":
							code = kv.Value
						case k != nil && k.Name == "Msg":
							msg = kv.Value
						}
					}
				}
				if code != nil && msg != nil {
					check(x.Pos(), code, msg)
				}
			}
			return true
		})
	}
	if checked < 50 {
		t.Errorf("checked %d messages: the walk misses the error calls", checked)
	}
	t.Logf("checked %d messages", checked)
}
