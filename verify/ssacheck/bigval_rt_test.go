package ssacheck

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// bigValNotReadOnly lists the runtime entry points that codegen calls with an
// unsafe.Pointer parameter but that are not in readOnlyRuntime, each with the
// reason a big value copy never reaches them, or why it must stay rejected.
var bigValNotReadOnly = map[string]string{
	"chanrecv1":      "writes *elem: a copy as the destination is a bug",
	"chanrecv2":      "writes *elem: a copy as the destination is a bug",
	"growslice":      "a slice's backing array, not a big value",
	"memequal":       "the bytes of two strings, not a big value",
	"slicecopy":      "slice backing arrays, not big values",
	"typedslicecopy": "slice backing arrays, not big values",
	"unsafeslice":    "unsafe.Slice's pointer operand, not a big value",
	"unsafestring":   "unsafe.String's pointer operand, not a big value",
	"printslice":     "a slice's backing array, not a big value",
	"printpointer":   "prints the address, never a big value",
	"rt_wb":          "a slot and a pointer value, never a big value",
}

// TestBigValRuntimeList catches the class of a runtime call that only reads a
// big value argument but is missing from readOnlyRuntime (goroot/bigmap.go
// failed with -release: big map keys passed to runtime.mapassign). Every
// runtime entry point that codegen calls through rtcall and that takes an
// unsafe.Pointer must be in readOnlyRuntime or in bigValNotReadOnly.
func TestBigValRuntimeList(t *testing.T) {
	root := filepath.Join("..", "..")
	files, err := filepath.Glob(filepath.Join(root, "internal", "codegen", "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no codegen sources: %v", err)
	}
	reCall := regexp.MustCompile(`rtcall[A-Za-z]*\("([A-Za-z0-9_]+)"`)
	called := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range reCall.FindAllStringSubmatch(string(b), -1) {
			called[m[1]] = true
		}
	}
	rt, err := filepath.Glob(filepath.Join(root, "lib", "src", "runtime", "*.go"))
	if err != nil || len(rt) == 0 {
		t.Fatalf("no runtime sources: %v", err)
	}
	reFunc := regexp.MustCompile(`(?m)^func ([A-Za-z0-9_]+)\(([^)]*)\)`)
	ptrParam := map[string]bool{}
	for _, f := range rt {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range reFunc.FindAllStringSubmatch(string(b), -1) {
			if called[m[1]] && strings.Contains(m[2], "unsafe.Pointer") {
				ptrParam[m[1]] = true
			}
		}
	}
	// The C barrier calls that codegen declares itself (m.decls["rt_x"] =
	// "llvm.func ...@rt_x(...)") bypass rtcall: rt_card_range took a heap
	// temporary from load (MARMOT_WB=cards) and was in neither list, so every
	// cards build that copied a big value in a loop failed the checker.
	reDecl := regexp.MustCompile(`decls\["(rt_[A-Za-z0-9_]+)"\] = "  llvm\.func [^\n]*?@rt_[A-Za-z0-9_]+\(" \+ ([^\n]*)`)
	ndecl := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range reDecl.FindAllStringSubmatch(string(b), -1) {
			ndecl++
			if strings.Contains(m[2], "tP") {
				ptrParam[m[1]] = true
			}
		}
	}
	if ndecl < 3 {
		t.Fatalf("found only %d C barrier declarations in codegen: the scan is broken", ndecl)
	}
	if len(ptrParam) < 5 {
		t.Fatalf("found only %d runtime calls with pointer parameters: the scan is broken", len(ptrParam))
	}
	for name := range ptrParam {
		key := "runtime." + name
		if strings.HasPrefix(name, "rt_") {
			key = name
		}
		_, ro := readOnlyRuntime[key]
		_, reviewed := bigValNotReadOnly[name]
		if !ro && !reviewed {
			t.Errorf("codegen calls %s, which takes a pointer, but the bigval rule does not know it: add it to readOnlyRuntime with the argument positions it only reads, or to bigValNotReadOnly with the reason", key)
		}
		if ro && reviewed {
			t.Errorf("%s is in readOnlyRuntime and in bigValNotReadOnly", key)
		}
	}
	for name := range bigValNotReadOnly {
		if !ptrParam[name] {
			t.Errorf("bigValNotReadOnly lists %s, which codegen no longer calls with a pointer parameter: remove it", name)
		}
	}
}
