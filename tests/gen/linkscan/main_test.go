package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestPullsMethodTarget checks that the scan keeps a pull of a standard
// library method (goccy/go-json pulls reflect.(*rtype).ptrTo and about 30
// others) and still skips C symbols and packages outside the standard
// library. The package of a symbol ends at the first dot after the last
// slash; splitting at the last dot made "reflect.(*rtype)" the package,
// which has a dot, so every method target was taken for a module path.
func TestPullsMethodTarget(t *testing.T) {
	src := `package p

import (
	"reflect"
	"unsafe"
)

//go:linkname ptrTo reflect.(*rtype).ptrTo
func ptrTo(unsafe.Pointer) unsafe.Pointer

//go:linkname rtypeOff reflect.rtypeOff
func rtypeOff(unsafe.Pointer, int32) unsafe.Pointer

//go:linkname nested internal/abi.(*Type).Size
func nested(unsafe.Pointer) uintptr

//go:linkname outside example.com/m/pkg.(*T).M
func outside()

//go:linkname cfunc malloc
func cfunc(uintptr) unsafe.Pointer

var _ = reflect.TypeOf
`
	path := filepath.Join(t.TempDir(), "p.go")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	got := pulls(path)
	slices.Sort(got)
	want := []string{"internal/abi.(*Type).Size", "reflect.(*rtype).ptrTo", "reflect.rtypeOff"}
	if !slices.Equal(got, want) {
		t.Errorf("pulls = %q, want %q", got, want)
	}
	for sym, pkg := range map[string]string{
		"reflect.(*rtype).ptrTo":      "reflect",
		"internal/abi.(*Type).Size":   "internal/abi",
		"example.com/m/pkg.(*T).M":    "example.com/m/pkg",
		"runtime.growslice":           "runtime",
		"golang.org/x/sys/unix.Fcntl": "golang.org/x/sys/unix",
	} {
		if got, ok := symbolPkg(sym); !ok || got != pkg {
			t.Errorf("symbolPkg(%q) = %q, %v; want %q", sym, got, ok, pkg)
		}
	}
}
