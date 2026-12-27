package check

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/tools/go/analysis"
)

func TestAnalyzerWriter(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.go"), filepath.Join(dir, "b.go")
	for _, p := range []string{a, b} {
		if err := os.WriteFile(p, []byte("original"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	files := []*fileState{
		{path: a, old: []byte("original"), new: []byte("edited")},
		{path: b, old: []byte("stale"), new: []byte("edited")},
	}
	if _, err := writeAndVerify(FixOptions{}, files); err == nil {
		t.Fatal("accepted a stale file")
	}
	for _, path := range []string{a, b} {
		if data, err := os.ReadFile(path); err != nil || string(data) != "original" {
			t.Errorf("partial batch at %s: %q, %v", path, data, err)
		}
	}
}

func TestAnalyzerWriteCount(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can stage files in a read-only directory")
	}
	t.Setenv("GOWORK", "off")
	dir := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module example.org/f\n\ngo 1.26\n", "a.go": "package p\nvar   X=3\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(dir, 0555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0755)
	r, err := Fix(FixOptions{Dir: dir, Only: []string{"fmt"}, CacheDir: t.TempDir()})
	if err == nil || r == nil || len(r.Applied) != 0 {
		t.Fatalf("unexpected result: %+v %v", r, err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "a.go")); string(data) != "package p\nvar   X=3\n" {
		t.Fatalf("source changed: %q", data)
	}
}

func TestPhysicalEditSpan(t *testing.T) {
	set := token.NewFileSet()
	f, err := parser.ParseFile(set, "a.go", "package p\n//line b.go:20:3\nvar a = 1\n", 0)
	if err != nil {
		t.Fatal(err)
	}
	d := f.Decls[0]
	edit := analysis.TextEdit{Pos: d.Pos(), End: d.End()}
	finding := toFinding(set, nil, &analysis.Analyzer{}, analysis.Diagnostic{
		Pos: d.Pos(), End: d.End(),
		SuggestedFixes: []analysis.SuggestedFix{{TextEdits: []analysis.TextEdit{edit}}},
	})
	if finding.Span.File != "b.go" || finding.Span.Line != 20 {
		t.Errorf("unexpected display span %+v", finding.Span)
	}
	s := finding.Fixes[0].Edits[0].Span
	if s.File != "a.go" || s.Line != 3 || s.Col != 1 || s.EndLine != 3 || s.EndCol != 10 {
		t.Fatalf("unexpected physical span %+v", s)
	}
}
