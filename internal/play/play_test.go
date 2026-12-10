package play

import (
	"fmt"
	"strings"
	"testing"
)

func TestFilesAndImports(t *testing.T) {
	const root = "../.." // the repository, as marmot's root
	s := New(Options{})
	if _, err := s.files(&Request{Txtar: "-- ../x.go --\npackage main\n"}); err == nil {
		t.Error("a path outside the workspace was accepted")
	}
	f, err := s.files(&Request{Txtar: "-- go.mod --\nmodule evil\n-- main.go --\npackage main\n-- b.go --\npackage main\n"})
	if err != nil || len(f) != 2 || f["go.mod"] != nil {
		t.Errorf("txtar: %v %v", f, err)
	}
	d := checkImports(map[string][]byte{"main.go": []byte("package main\n\nimport (\n\t\"C\"\n\t\"fmt\"\n\t\"github.com/a/b\"\n)\n")}, root, false, false)
	if len(d) != 2 || d[0].Line != 4 || !strings.Contains(d[1].Message, "github.com/a/b") {
		t.Errorf("imports: %+v", d)
	}
	// Target web: package web and its bindings, and no other module.
	webSrc := []byte("package main\n\nimport (\n\t\"github.com/Gaurav-Gosain/marmot/web\"\n\t\"github.com/Gaurav-Gosain/marmot/web/wgpu\"\n\t\"github.com/Gaurav-Gosain/marmot/webx\"\n\t\"github.com/Gaurav-Gosain/marmot/internal/hostcall\"\n)\n")
	d = checkImports(map[string][]byte{"main.go": webSrc}, root, true, false)
	if len(d) != 2 || d[0].Line != 6 || d[1].Line != 7 {
		t.Errorf("imports for the web: %+v", d)
	}
	if d := checkImports(map[string][]byte{"main.go": webSrc}, root, false, false); len(d) != 4 {
		t.Errorf("web imports without target web: %+v", d)
	}
	// Target wasm or the front end: web/fetch (net/http through the page's fetch), and not package web.
	fetchSrc := map[string][]byte{"main.go": []byte("package main\n\nimport (\n\t\"net/http\"\n\t_ \"github.com/Gaurav-Gosain/marmot/web/fetch\"\n\t\"github.com/Gaurav-Gosain/marmot/web\"\n)\n")}
	if d := checkImports(fetchSrc, root, false, true); len(d) != 1 || d[0].Line != 6 {
		t.Errorf("web/fetch for target wasm: %+v", d)
	}
	if d := checkImports(fetchSrc, root, false, false); len(d) != 2 {
		t.Errorf("web/fetch without target wasm: %+v", d)
	}
	if !importsHost(fetchSrc) || !importsHost(map[string][]byte{"main.go": webSrc}) || importsHost(map[string][]byte{"main.go": []byte("package main\n\nimport \"fmt\"\n")}) {
		t.Error("importsHost")
	}
	// Every target: the host packages that need only the playground's standard packages
	// (playfs.HostPackages): vec, linalg and cpu. workers needs net/http.
	hostSrc := map[string][]byte{"main.go": []byte("package main\n\nimport (\n\t\"github.com/Gaurav-Gosain/marmot/vec\"\n\t\"github.com/Gaurav-Gosain/marmot/linalg\"\n\t\"github.com/Gaurav-Gosain/marmot/cpu\"\n\t\"github.com/Gaurav-Gosain/marmot/workers\"\n)\n")}
	for _, web := range []bool{false, true} {
		if d := checkImports(hostSrc, root, web, false); len(d) != 1 || d[0].Line != 7 {
			t.Errorf("host packages, web %v: %+v", web, d)
		}
	}
}

func TestMLIRLines(t *testing.T) {
	text := "module {\n  %0 = go.index %a[%b] loc(#loc1)\n  %1 = llvm.add %x, %y loc(#loc3)\n  llvm.return loc(\"/w/main.go\":9:2)\n}\n#loc0 = loc(\"/w/main.go\":7:3)\n#loc1 = loc(\"/w/main.go\":8:5)\n#loc2 = loc(\"/lib/fmt/print.go\":1:1)\n#loc3 = loc(callsite(#loc2 at #loc0))\n"
	out, lines := mlirLines(text, requestFiles("/w"))
	if strings.Contains(out, "loc(") || strings.Contains(out, "#loc") {
		t.Errorf("locations left:\n%s", out)
	}
	want := []int{0, 8, 7, 9, 0}
	for i, w := range want {
		if lines[i].Line != w || (w > 0) != (lines[i].File == "main.go") {
			t.Errorf("line %d: %v, want main.go:%d (%v)", i, lines[i], w, lines)
		}
	}
}

func TestMLIRFuncLine(t *testing.T) {
	// A function's location follows its body's closing brace.
	text := "  llvm.func @main.F() {\n    llvm.return loc(\"/w/util.go\":5:2)\n  } loc(\"/w/util.go\":4:1)\n"
	_, lines := mlirLines(text, requestFiles("/w"))
	if got, want := fmt.Sprint(lines), "[{util.go 4} {util.go 5} {util.go 4}]"; got != want {
		t.Errorf("lines %s, want %s", got, want)
	}
}

func TestLLVMLines(t *testing.T) {
	text := `define i32 @main.Sum(ptr %0) !dbg !5 {
  %2 = add i32 %1, 1, !dbg !10
  %3 = call i32 @f(), !dbg !12
  ret i32 %3, !dbg !11
}
!1 = !DIFile(filename: "main.go", directory: "/w")
!2 = !DIFile(filename: "print.go", directory: "/lib/fmt")
!5 = distinct !DISubprogram(name: "Sum", scope: !1, file: !1, line: 6)
!6 = distinct !DISubprogram(name: "f", scope: !2, file: !2, line: 3)
!10 = !DILocation(line: 9, column: 5, scope: !5)
!11 = !DILocation(line: 11, column: 2, scope: !5)
!12 = !DILocation(line: 4, column: 1, scope: !6, inlinedAt: !10)
`
	out, lines := llvmLines(text, requestFiles("/w"))
	if strings.Contains(out, "!dbg") || strings.Contains(out, "DILocation") {
		t.Errorf("metadata left:\n%s", out)
	}
	want := []int{6, 9, 9, 11, 0}
	for i, w := range want {
		if lines[i].Line != w || (w > 0) != (lines[i].File == "main.go") {
			t.Errorf("line %d: %v, want main.go:%d (%v)", i, lines[i], w, lines)
		}
	}
}

func TestFinishMap(t *testing.T) {
	m := func(l int) srcLoc { return srcLoc{"main.go", l} }
	u := func(l int) srcLoc { return srcLoc{"util.go", l} }
	locs := []srcLoc{{}, m(7), m(7), m(8), u(3), m(7), {}, u(3)}
	var st Stage
	finish(&st, "a\nb\nc\nd\ne\nf\ng\nh", locs, 1<<20)
	if got, want := fmt.Sprint(st.Lines), "[0 7 7 8 0 7 0 0]"; got != want {
		t.Errorf("Lines %s, want %s", got, want)
	}
	if got, want := fmt.Sprint(st.Map), "[{main.go 7 [[2 3] [6 6]]} {main.go 8 [[4 4]]} {util.go 3 [[5 5] [8 8]]}]"; got != want {
		t.Errorf("Map %s, want %s", got, want)
	}
	// Cut: the map keeps only the lines left, plus the cut marker's.
	finish(&st, "a\nb\nc\nd\ne\nf\ng\nh", locs, 8)
	if got, want := fmt.Sprint(st.Map), "[{main.go 7 [[2 3]]} {main.go 8 [[4 4]]}]"; got != want || len(st.Lines) != 5 {
		t.Errorf("cut Map %s (%d lines), want %s", got, len(st.Lines), want)
	}
}
