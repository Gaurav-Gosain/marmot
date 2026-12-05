package codegen

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"regexp"
	"strings"
	"testing"
)

// TestProgramKeys checks programKeys: every field of Program has an entry
// for both caches, no entry names a field that is gone, every entry is
// "key: WHERE" or "neutral: REASON", and every key entry's code names the
// field: hr, ke and rc are in the driver's program flags (progFlags), and a
// usedMethodsHash or PackageKey entry is read by the code that computes it.
// A new whole-program fact must say how the caches stay right before it
// lands (bug class: whole-program facts missing from a cache key, bd41e1aa
// and the hr program flag).
func TestProgramKeys(t *testing.T) {
	fset := token.NewFileSet()
	parse := func(name string) *ast.File {
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	var fields []string
	for _, d := range parse("codegen.go").Decls {
		if g, ok := d.(*ast.GenDecl); ok {
			for _, s := range g.Specs {
				if ts, ok := s.(*ast.TypeSpec); ok && ts.Name.Name == "Program" {
					for _, f := range ts.Type.(*ast.StructType).Fields.List {
						for _, n := range f.Names {
							fields = append(fields, n.Name)
						}
					}
				}
			}
		}
	}
	if len(fields) == 0 {
		t.Fatal("no fields of Program found in codegen.go")
	}
	// The code that computes each key.
	funcText := func(file string, want func(*ast.FuncDecl) bool) string {
		var b bytes.Buffer
		for _, d := range parse(file).Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && want(fd) {
				printer.Fprint(&b, fset, fd)
				b.WriteByte('\n')
			}
		}
		return b.String()
	}
	hashCode := funcText("methods.go", func(fd *ast.FuncDecl) bool {
		var b bytes.Buffer
		printer.Fprint(&b, fset, fd.Body)
		return strings.Contains(b.String(), "p.usedMethodsHash =")
	})
	pkgKeyCode := funcText("methods.go", func(fd *ast.FuncDecl) bool {
		return fd.Name.Name == "PackageKey" || fd.Name.Name == "globalDead"
	})
	flags, err := os.ReadFile("../driver/incremental.go")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`Sprintf\("(ke=[^"]*)"`).FindSubmatch(flags)
	if m == nil {
		t.Fatal("no program flags format in ../driver/incremental.go (progFlags)")
	}
	progFlags := string(m[1])
	seen := map[string]bool{}
	for _, f := range fields {
		seen[f] = true
		e, ok := programKeys[f]
		if !ok {
			t.Errorf("Program.%s has no programKeys entry: say how a cached module stays right when it differs between programs (key: WHERE, or neutral: REASON) for separate and whole-program builds", f)
			continue
		}
		for i, v := range e {
			cache := [2]string{"separate", "whole"}[i]
			switch {
			case strings.HasPrefix(v, "neutral: ") && len(v) > len("neutral: "):
			case strings.HasPrefix(v, "key: "):
				where := strings.TrimPrefix(v, "key: ")
				var code, word string
				switch where {
				case "hr", "ke", "rc":
					if !strings.Contains(progFlags, where+"=") {
						t.Errorf("Program.%s: %s key %q is not in the program flags %q", f, cache, where, progFlags)
					}
					continue
				case "usedMethodsHash":
					code, word = hashCode, f
				case "PackageKey":
					code, word = pkgKeyCode, f
				default:
					t.Errorf("Program.%s: %s key %q is not a key this test knows (hr, ke, rc, usedMethodsHash, PackageKey)", f, cache, where)
					continue
				}
				if !regexp.MustCompile(`\b`+word+`\b`).MatchString(code) {
					t.Errorf("Program.%s: %s entry says key: %s, but that code does not read it", f, cache, where)
				}
			default:
				t.Errorf("Program.%s: %s entry %q is neither \"key: WHERE\" nor \"neutral: REASON\"", f, cache, v)
			}
		}
	}
	for f := range programKeys {
		if !seen[f] {
			t.Errorf("programKeys names %s, which is not a field of Program", f)
		}
	}
}
