package wgpu

import (
	"bytes"
	"flag"
	"os"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/hoststub"
)

var update = flag.Bool("update", false, "rewrite wgpu_other.go from wgpu_web.go")

// TestHostStubs checks that wgpu_other.go has every exported function and
// method of wgpu_web.go, so that the package builds and documents its whole
// API on the host. With -update it writes wgpu_other.go.
func TestHostStubs(t *testing.T) {
	src, err := os.ReadFile("wgpu_web.go")
	if err != nil {
		t.Skipf("no source: %v", err)
	}
	var types [][]byte
	for _, name := range []string{"wgpu.go", "enums.go", "handles.go"} {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		types = append(types, b)
	}
	want, err := hoststub.Generate(src, types, hoststub.Config{
		Package:    "wgpu",
		Constraint: "!(marmot_web && wasip1)",
		From:       "wgpu_web.go",
		Err:        "errNotWeb",
		Panic:      "wgpu: needs marmot build -target web",
		ErrDecl:    `var errNotWeb = errors.New("wgpu: the program does not run in a web page (build with -target web)")`,
		ErrImports: []string{"errors"},
	})
	if err != nil {
		t.Fatal(err)
	}
	// A stub never looks like it worked: it panics or returns errNotWeb.
	if err := hoststub.Verify(want, "errNotWeb"); err != nil {
		t.Error(err)
	}
	if *update {
		if err := os.WriteFile("wgpu_other.go", want, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	got, err := os.ReadFile("wgpu_other.go")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("wgpu_other.go does not match wgpu_web.go: run go generate in package wgpu")
	}
}
