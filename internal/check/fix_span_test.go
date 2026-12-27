package check

import (
	"crypto/sha256"
	"errors"
	"go/token"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/marmot/internal/diag"
)

func TestFixPhysicalReport(t *testing.T) {
	t.Setenv("GOWORK", "off")
	dir := t.TempDir()
	putFixFile(t, dir, "go.mod", "module example.org/p\n\ngo 1.26\n")
	f := putFixFile(t, dir, "a.go", "package p\n//line b.go:20:1\nvar X interface{}\n")
	r, err := Fix(FixOptions{Dir: dir, Only: []string{"modernize"}, CacheDir: t.TempDir()})
	if err != nil || len(r.Applied) != 1 || r.Applied[0].File != f || r.Applied[0].Line != 3 {
		t.Fatalf("wrong edit location: %+v, %v", r, err)
	}
}

func TestFixAnalyzerRanges(t *testing.T) {
	const src = "package p\nvar café = 1\nvar B = 2\n"
	path := putFixFile(t, t.TempDir(), "a.go", src)
	at := func(start, end int) diag.Edit {
		return diag.Edit{File: path, Digest: sha256.Sum256([]byte(src)), Span: diag.Span{File: path, Line: 2, Col: start, EndLine: 2, EndCol: end}, NewText: "X"}
	}
	wrong := at(5, 10)
	wrong.Span.File = "b.go"
	stale := at(5, 10)
	stale.Digest = sha256.Sum256([]byte("older input"))
	set := token.NewFileSet()
	a := set.AddFile(path, -1, len(src))
	b := set.AddFile("b.go", -1, 10)
	other := at(5, 10)
	other.Span = span(set, a.Pos(0), b.Pos(2), false)
	for _, tc := range []struct {
		name, reason string
		edits        []diag.Edit
	}{
		{"another file", "invalid", []diag.Edit{wrong}},
		{"end in another file", "invalid", []diag.Edit{other}},
		{"past line", "invalid", []diag.Edit{at(5, 18)}},
		{"split rune", "invalid", []diag.Edit{at(8, 9)}},
		{"zero column", "invalid", []diag.Edit{at(0, 2)}},
		{"backwards", "invalid", []diag.Edit{at(10, 5)}},
		{"overlap", "overlap", []diag.Edit{at(5, 10), at(6, 8)}},
		{"insert twice", "overlap", []diag.Edit{at(5, 5), at(5, 5)}},
		{"different source", "stale", []diag.Edit{at(13, 14), stale}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files, err := applyEdits([]candidate{{edits: tc.edits}}, time.Now(), nil)
			var rejected *diag.FixError
			if len(files) != 0 || !errors.As(err, &rejected) || rejected.Reason != tc.reason || rejected.File != path {
				t.Fatalf("expected %s, got %v, %v", tc.reason, files, err)
			}
		})
	}
}
