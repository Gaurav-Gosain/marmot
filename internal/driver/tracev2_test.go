package driver

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// TestTraceStubs checks that lib/src/runtime/trace_off.go (a build without
// the tracer) and trace_marmot.go (a build with MARMOT_TRACE_V2=1) declare
// the same functions with the same signatures and go:linkname names, so
// both builds give runtime/trace and testing the same API. profile.go has
// no build tag: both builds share it.
func TestTraceStubs(t *testing.T) {
	dir := filepath.Join("..", "..", "lib", "src", "runtime")
	off := traceFuncs(t, filepath.Join(dir, "trace_off.go"))
	on := traceFuncs(t, filepath.Join(dir, "trace_marmot.go"))
	if len(off) == 0 {
		t.Fatal("trace_off.go declares no functions")
	}
	for name, sig := range off {
		if other, ok := on[name]; !ok {
			t.Errorf("trace_off.go declares %s, trace_marmot.go does not", name)
		} else if other != sig {
			t.Errorf("%s differs:\ntrace_off.go:     %s\ntrace_marmot.go:  %s", name, sig, other)
		}
	}
	for _, name := range []string{"StartTrace", "StopTrace", "ReadTrace"} {
		if _, ok := off[name]; !ok {
			t.Errorf("trace_off.go has no %s", name)
		}
	}
	f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, "profile.go"), nil, parser.ParseComments|parser.PackageClauseOnly)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range f.Comments {
		for _, c := range g.List {
			if strings.HasPrefix(c.Text, "//go:build") {
				t.Errorf("profile.go has a build line (%s): both builds share it", c.Text)
			}
		}
	}
}

// traceFuncs returns the top-level functions of a file by name, each as its
// printed signature and its go:linkname directive.
func traceFuncs(t *testing.T, path string) map[string]string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Recv != nil {
			continue
		}
		var b bytes.Buffer
		if err := printer.Fprint(&b, fset, fd.Type); err != nil {
			t.Fatal(err)
		}
		if fd.Doc != nil {
			for _, c := range fd.Doc.List {
				if strings.HasPrefix(c.Text, "//go:linkname ") {
					b.WriteString(" " + c.Text)
				}
			}
		}
		out[fd.Name.Name] = b.String()
	}
	return out
}
