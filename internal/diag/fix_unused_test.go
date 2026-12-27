package diag

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFixUnusedEvaluation(t *testing.T) {
	for _, tc := range []struct{ stmt, want string }{
		{"for i:=range xs {}", "for range xs {}"},
		{"for i:=/*keep*/range xs {}", "for /*keep*/range xs {}"},
		{"for _,i:=range xs {}", "for range xs {}"},
		{"for i,_:=range xs {}", "for range xs {}"},
		{"for k,i:=range xs {println(k)}", "for k:=range xs {println(k)}"},
		{"var i = sideEffect()", "var _ = sideEffect()"},
		{"i := map[int]int{sideEffect(): 1}", "_ = map[int]int{sideEffect(): 1}"},
		{"i /*keep*/ := sideEffect()", "_ /*keep*/ = sideEffect()"},
		{"i := 1 << len(xs)", "_ = 1 << len(xs)"},
	} {
		t.Run(tc.stmt, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "a.go")
			source := func(stmt string) string {
				return "package p\nfunc sideEffect() int { println(3); return 1 }\nfunc f(xs []int){\n" + stmt + "\n}\n"
			}
			writeFixInput(t, path, source(tc.stmt))
			check := func() error {
				set := token.NewFileSet()
				f, err := parser.ParseFile(set, path, nil, parser.ParseComments)
				if err != nil {
					return err
				}
				_, err = (&types.Config{}).Check("p", set, []*ast.File{f}, nil)
				return err
			}
			err := check()
			if err == nil || !strings.Contains(err.Error(), "declared and not used: i") {
				t.Fatalf("unexpected input: %v", err)
			}
			ds := Process(err.Error(), NewSources(), Options{})
			done, err := ApplyFixes(ds, nil, false)
			got, _ := os.ReadFile(path)
			if err != nil || len(done) != 1 || string(got) != source(tc.want) {
				t.Fatalf("fix %v, error %v, source %s", done, err, got)
			}
			if err := check(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestFixAdviceOnly(t *testing.T) {
	for _, tc := range []struct {
		src, msg  string
		line, col int
	}{
		{"func f(){ i := 1; i = 2 }", "declared and not used: i", 2, 11},
		{"func f(xs []int){ for k, /*keep*/ i := range xs {println(k)} }", "declared and not used: i", 2, 35},
		{"import (\n// keep\n\"os\"\n)", "\"os\" imported and not used", 4, 1},
		{"func f(){ if true {} // keep }\nelse {} }", "expected statement, found 'else'", 3, 1},
		{"var _ = []int{1 // keep\n}", "missing ',' before newline in composite literal", 2, 24},
	} {
		path := filepath.Join(t.TempDir(), "a.go")
		src := "package p\n" + tc.src + "\n"
		writeFixInput(t, path, src)
		ds := Process(fmt.Sprintf("%s:%d:%d: %s", path, tc.line, tc.col, tc.msg), NewSources(), Options{})
		done, err := ApplyFixes(ds, nil, false)
		got, _ := os.ReadFile(path)
		if err != nil || len(done) != 0 || string(got) != src || len(ds) != 1 || len(ds[0].Help) == 0 {
			t.Errorf("expected advice for %q, got %v %v, source %s", tc.src, ds, err, got)
		}
	}
}

func TestFixNestedAssignment(t *testing.T) {
	const src = "package p\nfunc f(){ outer := func(){ x := 1; x := 2; println(x) }; outer() }\n"
	path := filepath.Join(t.TempDir(), "a.go")
	writeFixInput(t, path, src)
	col := strings.LastIndex(strings.Split(src, "\n")[1], ":=") + 1
	ds := Process(fmt.Sprintf("%s:2:%d: no new variables on left side of :=", path, col), NewSources(), Options{})
	done, err := ApplyFixes(ds, nil, false)
	got, _ := os.ReadFile(path)
	if err != nil || len(done) != 1 || string(got) != strings.Replace(src, "x := 2", "x = 2", 1) {
		t.Fatalf("wrong assignment: %v %v, source %s", done, err, got)
	}
}
