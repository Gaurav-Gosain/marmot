package mgo

import (
	"go/format"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func gofmt(b []byte) ([]byte, error) { return format.Source(b) }

// TestFormat formats .mgo constructs as gofmt formats Go: spacing of an
// enum on one line, a multi-line enum with comments, match and ?.
func TestFormat(t *testing.T) {
	in := "package p\n\nenum   Color {Red,Green,  Blue}\n\nenum Shape {\n  Circle{R float64}\n  Seg{A Point;B   Point}\n  // a rectangle\n  Rect{W,H float64}   // two sides\n  Empty\n}\n\nfunc f(s Shape)(float64,error){\n  match s {\n  case Circle{R: r}: return r,nil\n  default: return 0,nil\n  }\n}\n\nfunc g() error {\n  x:=f(Empty{})?\n  _ = x\n  return nil\n}\n"
	want := "package p\n\nenum Color { Red, Green, Blue }\n\nenum Shape {\n\tCircle{R float64}\n\tSeg{A Point; B Point}\n\t// a rectangle\n\tRect{W, H float64} // two sides\n\tEmpty\n}\n\nfunc f(s Shape) (float64, error) {\n\tmatch s {\n\tcase Circle{R: r}:\n\t\treturn r, nil\n\tdefault:\n\t\treturn 0, nil\n\t}\n}\n\nfunc g() error {\n\tx := f(Empty{})?\n\t_ = x\n\treturn nil\n}\n"
	got, err := Format("a.mgo", []byte(in), gofmt)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	again, err := Format("a.mgo", got, gofmt)
	if err != nil || string(again) != string(got) {
		t.Fatalf("not idempotent: %v\n%s", err, again)
	}
	if _, err := Gen([]File{{Name: "a.mgo", Src: got}}, nil); err != nil {
		t.Fatalf("the formatted file does not lower: %v", err)
	}
	// A comment inside an enum that no variant owns is refused, not lost.
	if _, err := Format("b.mgo", []byte("package p\n\nenum E {\n\tA\n\n\t// alone\n\n\tB\n}\n"), gofmt); err == nil {
		t.Error("a free comment in an enum was accepted")
	}
}

// TestFormatCanonical checks that the .mgo files of tests/mgo/run and
// examples/mgo are formatted, so marmot fmt leaves them alone.
func TestFormatCanonical(t *testing.T) {
	files, _ := filepath.Glob("../../tests/mgo/run/*/main.mgo")
	ex, _ := filepath.Glob("../../examples/mgo/*/main.mgo")
	files = append(files, ex...)
	if len(files) == 0 {
		t.Fatal("no tests/mgo/run files")
	}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		got, err := Format(f, src, gofmt)
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		if string(got) != string(src) {
			gl, sl := strings.Split(string(got), "\n"), strings.Split(string(src), "\n")
			for i := range min(len(gl), len(sl)) {
				if gl[i] != sl[i] {
					t.Errorf("%s:%d changes under Format:\n got: %q\nwant: %q", f, i+1, gl[i], sl[i])
					break
				}
			}
		}
	}
}

// TestFormatGoFor checks that marmot fmt keeps go for, with any spacing
// and at any depth.
func TestFormatGoFor(t *testing.T) {
	in := "package p\n\nfunc f(x []int) {\n  go   for i := range x {\n  if i > 0 {\n  go for j := range i { _ = j }\n  }\n  }\n}\n"
	want := "package p\n\nfunc f(x []int) {\n\tgo for i := range x {\n\t\tif i > 0 {\n\t\t\tgo for j := range i {\n\t\t\t\t_ = j\n\t\t\t}\n\t\t}\n\t}\n}\n"
	got, err := Format("a.mgo", []byte(in), gofmt)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// TestFormatKernel checks that marmot fmt keeps kernel and shared var.
func TestFormatKernel(t *testing.T) {
	in := "package p\n\nimport \"github.com/Gaurav-Gosain/marmot/gpu\"\n\nfunc plain() {}\n\nkernel   func k(t gpu.Thread, x []float32) {\n  shared   var a [4]float32\n  a[t.Local.X] = x[t.Global.X]\n}\n\nkernel func k2(t gpu.Thread) {}\n"
	want := "package p\n\nimport \"github.com/Gaurav-Gosain/marmot/gpu\"\n\nfunc plain() {}\n\nkernel func k(t gpu.Thread, x []float32) {\n\tshared var a [4]float32\n\ta[t.Local.X] = x[t.Global.X]\n}\n\nkernel func k2(t gpu.Thread) {}\n"
	got, err := Format("a.mgo", []byte(in), gofmt)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
