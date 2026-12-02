package mgo

import (
	"bytes"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// identity is the output a .mgo file without constructs must lower to.
func identity(name string, src []byte) []byte {
	b := filepath.Base(name)
	return append([]byte(Header(b)+"//line "+b+":1:1\n"), src...)
}

// TestSuperset checks the superset property: every .go file of GOROOT/src
// and of the repository's tests that parses as Go, renamed to .mgo, lowers
// to itself plus the header. A marker that fires on valid Go (a contextual
// keyword taken for a construct, a ? found in a string) fails here.
func TestSuperset(t *testing.T) {
	if testing.Short() {
		t.Skip("walks GOROOT/src")
	}
	out, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	roots := []string{filepath.Join(strings.TrimSpace(string(out)), "src"), filepath.Join("..", "..", "tests")}
	if r := os.Getenv("MGO_SUPERSET_DIRS"); r != "" {
		roots = filepath.SplitList(r)
	}
	n := 0
	for _, root := range roots {
		filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() || !strings.HasSuffix(p, ".go") {
				return nil
			}
			src, err := os.ReadFile(p)
			if err != nil {
				return nil
			}
			if _, err := parser.ParseFile(token.NewFileSet(), p, src, parser.ParseComments); err != nil {
				return nil // not Go: the property says nothing about it
			}
			n++
			name := strings.TrimSuffix(p, ".go") + Ext
			outs, err := Gen([]File{{Name: name, Src: src}}, nil)
			if err != nil {
				t.Errorf("%s: %v", p, err)
				return nil
			}
			if len(outs) != 1 || !bytes.Equal(outs[0].Src, identity(name, src)) {
				t.Errorf("%s: does not lower to itself", p)
			}
			return nil
		})
	}
	if n < 100 {
		t.Fatalf("only %d files checked", n)
	}
	t.Logf("%d files lower to themselves", n)
}

// TestSupersetTricky holds the property for Go that looks like the
// constructs: ? in strings, raw strings, runes and comments.
func TestSupersetTricky(t *testing.T) {
	src := []byte("package p\n\n" +
		"// a comment with f()? in it\n" +
		"/* and g()? here */\n" +
		"var s = \"f()?\" + `raw ?\n?` + string('?')\n" +
		"func f() (int, error) { return 0, nil } // f()?\n" +
		// enum and match as names, in every position of design section 2.5.
		"type enum struct{ match int }\n" +
		"var match, enum2 = func(int) int { return 0 }, enum{}\n" +
		"func g(enum enum) (match int) {\n" +
		"\tmatch = 1\n\tmatch := enum.match\n\tmatch++\n\tmatch += 2\n" +
		"\t_ = match\n\tvar m map[int]int\n\t_ = m\n" +
		"\tenum.match = match * 2\n\tenum = enum\n\t_ = []int{match, match * 2}\n" +
		"\tswitch match {\n\tcase 1:\n\t}\n" +
		"\tch := make(chan int)\n\tgo func() { <-ch }()\n\tch <- match\n" +
		"\treturn\n}\n" +
		"func h() {\n\tmatch := func(int) {}\n\tmatch(1)\n\t(match)(2)\nmatch:\n\tgoto match\n}\n" +
		"func k() { var match []int; match[0] = 1; _ = match[1:]; enum := 1; enum--; _ = enum }\n" +
		"func l() (enum, match int) { return }\n")
	outs, err := Gen([]File{{Name: "/x/p.mgo", Src: src}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(outs[0].Src, identity("/x/p.mgo", src)) {
		t.Errorf("got\n%s", outs[0].Src)
	}
}

func TestOutputName(t *testing.T) {
	for in, want := range map[string]string{
		"a/x.mgo":            "a/x.mgo.go",
		"a/x_test.mgo":       "a/x.mgo_test.go",
		"a/x_linux.mgo":      "a/x_linux.mgo.go",
		"a/x_linux_test.mgo": "a/x_linux.mgo_test.go",
	} {
		if got := OutputName(in); got != want {
			t.Errorf("OutputName(%q) = %q, want %q", in, got, want)
		}
		if !IsOutput(want) {
			t.Errorf("IsOutput(%q) = false", want)
		}
	}
}
