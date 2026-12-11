package play

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLowerMgo lowers ? statements: a bare call? statement needs the type pass to know that
// os.ReadFile returns two results, and the lowered Go points into the .mgo lines.
func TestLowerMgo(t *testing.T) {
	if testing.Short() {
		t.Skip("loads the standard library")
	}
	root, _ := filepath.Abs("../..")
	src := `package main

import (
	"fmt"
	"os"
	"strconv"
)

func port(s string) (int, error) {
	n := strconv.Atoi(s)?
	return n, nil
}

func load(p string) ([]byte, error) {
	os.ReadFile(p)?
	data := os.ReadFile(p)?
	return data, nil
}

func main() {
	fmt.Println(port("80"))
	fmt.Println(load("/nope"))
}
`
	code, plain, diags := lowerMgo(root, []byte(src), false, false, "")
	if diags != nil {
		t.Fatalf("diagnostics: %+v", diags)
	}
	if os.Getenv("MGO_SHOW") != "" {
		t.Logf("code:\n%s\nplain:\n%s", code, plain)
	}
	for _, want := range []string{"n, _mgoErr1 := strconv.Atoi(s);", "_, _mgoErr2 := os.ReadFile(p);"} {
		if !strings.Contains(strings.Join(strings.Fields(string(plain)), " "), want) {
			t.Errorf("plain Go has no %q:\n%s", want, plain)
		}
	}
	if strings.Contains(string(plain), "line ") {
		t.Errorf("plain Go keeps //line comments:\n%s", plain)
	}
	if !strings.Contains(string(code), "//line main.go:10") && !strings.Contains(string(code), "/*line main.go:10") {
		t.Errorf("lowered Go does not point at main.go line 10:\n%s", code)
	}
	if _, _, d := lowerMgo(root, []byte("package main\n\nfunc f() int {\n\treturn g()?\n}\n"), false, false, ""); d == nil {
		t.Errorf("a misused ? gave no diagnostic")
	}
}

// TestLowerMgoArrays lowers array operators and swizzles with the play type pass, which type checks
// with go/types and the loader's imports instead of the go command.
func TestLowerMgoArrays(t *testing.T) {
	if testing.Short() {
		t.Skip("loads the standard library")
	}
	root, _ := filepath.Abs("../..")
	src := `package main

import "fmt"

func main() {
	a := [3]float32{1, 2, 3}
	b := a*2 + 1
	fmt.Println(b, b.zyx)
}
`
	_, plain, diags := lowerMgo(root, []byte(src), false, false, "")
	if diags != nil {
		t.Fatalf("diagnostics: %+v", diags)
	}
	for _, want := range []string{"b := [3]float32{a[0]*2 + 1,", "[3]float32{b[2], b[1], b[0]}"} {
		if !strings.Contains(strings.ReplaceAll(string(plain), " * ", "*"), want) {
			t.Errorf("plain Go has no %q:\n%s", want, plain)
		}
	}
	_, _, d := lowerMgo(root, []byte("package main\n\nfunc main() {\n\ta := [2]int{}\n\t_ = a < a\n}\n"), false, false, "")
	if len(d) != 1 || d[0].Code != "M0417" {
		t.Errorf("< on arrays: diagnostics %+v, want one M0417", d)
	}
}

// TestLowerMgoNotLoaded: an import that the type pass cannot load stops the lowering with
// M0423 at the import, naming the package. Before, the lowering went on without its types:
// the operators and swizzles on them stayed as written, and a ? guessed one result.
func TestLowerMgoNotLoaded(t *testing.T) {
	if testing.Short() {
		t.Skip("loads the standard library")
	}
	root, _ := filepath.Abs("../..")
	src := "package main\n\nimport \"example.com/nowhere/vecs\"\n\nfunc f() error {\n\tvecs.Load()?\n\treturn nil\n}\n"
	_, _, d := lowerMgo(root, []byte(src), false, false, "")
	if len(d) != 1 || d[0].Code != "M0423" || d[0].Line != 3 || !strings.Contains(d[0].Message, "example.com/nowhere/vecs") {
		t.Fatalf("diagnostics %+v, want one M0423 at line 3 that names example.com/nowhere/vecs", d)
	}
}
