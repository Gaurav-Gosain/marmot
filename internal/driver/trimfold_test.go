package driver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/mlir"
)

// TestTrimFold checks that a dev build calls the overlay's fast path for
// strings and bytes TrimLeft, TrimRight and Trim with a constant ASCII
// cutset (codegen trimFold), and keeps the call for other cutsets.
func TestTrimFold(t *testing.T) {
	if testing.Short() {
		t.Skip("loads a program")
	}
	root := os.Getenv("MARMOT_ROOT")
	if root == "" {
		r, err := filepath.Abs("../..")
		if err != nil {
			t.Fatal(err)
		}
		root = r
	}
	if _, err := os.Stat(filepath.Join(root, "build", "bin", "marmot-backend")); err != nil {
		t.Skip("no installed backend")
	}
	const src = `package main

import (
	"bytes"
	"os"
	"strings"
)

func main() {
	s := os.Args[0]
	println(strings.TrimLeft(s, " \t"), strings.TrimRight(s, "/"), strings.Trim(s, "./"))
	println(string(bytes.TrimRight([]byte(s), "\r\n")), string(bytes.Trim([]byte(s), "x")))
	println(strings.TrimLeft(s, "é"), strings.TrimRight(s, s))
}
`
	dir := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module example.com/trimfold\n\ngo 1.24\n", "main.go": src} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TMPDIR", t.TempDir())
	out := filepath.Join(dir, "main.mlir")
	cfg := Config{Root: root, Dir: dir, Output: out, OptLevel: "0", Emit: "mlir", GC: "precise", Dialect: "llvm",
		Patterns: []string{"."}, Stderr: os.Stderr, NoCache: true}
	if _, err := Build(cfg); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	calls := func(sym string) bool { return strings.Contains(text, "llvm.call "+mlir.Symbol(sym)+"(") }
	for _, want := range []string{"strings.trimLeftASCII", "strings.trimRightByte", "strings.trimRightASCII",
		"bytes.trimRightASCII", "bytes.trimLeftByte", "bytes.trimRightByte"} {
		if !calls(want) {
			t.Errorf("main has no %s", want)
		}
	}
	// The non-ASCII and non-constant cutsets keep their calls.
	for _, want := range []string{"strings.TrimLeft", "strings.TrimRight"} {
		if !calls(want) {
			t.Errorf("main has no %s: a cutset that is not constant ASCII should keep the call", want)
		}
	}
	for _, gone := range []string{"strings.Trim", "bytes.Trim", "bytes.TrimRight"} {
		if calls(gone) {
			t.Errorf("main calls %s; a constant ASCII cutset should call the overlay's helpers", gone)
		}
	}
}
