//go:build js

// Package example has an Example and a test that use temporary files. run.sh
// runs them with marmot test -target js/wasm under Node, and with gc's
// go_js_wasm_exec. Package testing writes the output of each Example to a
// temporary file, so before wasm_exec_node.js passed file calls to Node's
// WASI, the first Example stopped the run.
package example

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func ExampleCreateTemp() {
	f, err := os.CreateTemp("", "example-*")
	if err != nil {
		fmt.Println(err)
		return
	}
	f.WriteString("x")
	f.Close()
	b, _ := os.ReadFile(f.Name())
	os.Remove(f.Name())
	fmt.Printf("%q\n", b)
	// Output: "x"
}

func TestTempDir(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(p, []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(p); err != nil || string(b) != "y" {
		t.Fatalf("read %q, %v", b, err)
	}
}
