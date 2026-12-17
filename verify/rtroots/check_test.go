package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// TestCheck builds testdata/statics.c for wasm32 with DWARF and checks
// that rtroots reports the statics named bad_ and no others. It needs
// clang and wasm-ld from LLVM_BIN.
func TestCheck(t *testing.T) {
	bin := os.Getenv("LLVM_BIN")
	if bin == "" {
		t.Skip("LLVM_BIN is not set")
	}
	dir := t.TempDir()
	obj, mod := filepath.Join(dir, "s.o"), filepath.Join(dir, "s.wasm")
	run := func(name string, args ...string) {
		if out, err := exec.Command(filepath.Join(bin, name), args...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", name, err, out)
		}
	}
	run("clang", "--target=wasm32-unknown-wasip1", "-ffreestanding", "-nostdlibinc", "-O0", "-g", "-gdwarf-4",
		"-fdata-sections", "-c", "testdata/statics.c", "-o", obj)
	run("wasm-ld", "--no-entry", "--no-gc-sections", "--unresolved-symbols=ignore-all", "--export=__data_end", "-o", mod, obj)
	b, err := os.ReadFile(mod)
	if err != nil {
		t.Fatal(err)
	}
	bad, err := check(b)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range bad {
		n := f.name
		if f.scope != "" {
			n = f.scope + "." + n
		}
		got = append(got, n+": "+f.why)
	}
	sort.Strings(got)
	want := []string{
		"bad_addr: unmarked (pointer-sized integer)",
		"bad_counter: unmarked (no pointer)",
		"bad_data_addr: pointer-sized integer",
		"bad_data_node: pointer",
		"bad_ptr: unmarked (pointer)",
		"bad_root_int: RT_ROOT or RT_NOTPTR on a static with no pointer",
		"use.bad_local: unmarked (pointer)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
