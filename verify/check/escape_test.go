package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// escapeCase writes before and after MLIR and runs CheckEscape.
func escapeCase(t *testing.T, before, after string) *EscapeResult {
	t.Helper()
	dir := t.TempDir()
	b, a := filepath.Join(dir, "before.mlir"), filepath.Join(dir, "after.mlir")
	if err := os.WriteFile(b, []byte(before), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a, []byte(after), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := CheckEscape(b, a)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// stackOn adds the stack attribute to the go.new that defines name.
func stackOn(src, name string) string {
	old := name + " = go.new @type.int, i64"
	if !strings.Contains(src, old) {
		panic("no go.new " + name)
	}
	return strings.Replace(src, old, old+" stack", 1)
}

const escFuncs = `module {
  llvm.func @sink(!llvm.ptr)
  llvm.func @reader(!llvm.ptr {go.noescape})
  llvm.func @"t.ok"(%a0: i64) -> i64 {
    %v1 = go.new @type.int, i64
    llvm.store %a0, %v1 : i64, !llvm.ptr
    %v2 = llvm.load %v1 : !llvm.ptr -> i64
    llvm.call @reader(%v1) : (!llvm.ptr) -> ()
    llvm.return %v2 : i64
  }
  llvm.func @"t.stored"(%a0: !llvm.ptr) {
    %v1 = go.new @type.int, i64
    llvm.store %v1, %a0 : !llvm.ptr, !llvm.ptr
    llvm.return
  }
  llvm.func @"t.passed"() {
    %v1 = go.new @type.int, i64
    %v2 = llvm.getelementptr %v1[0] : (!llvm.ptr) -> !llvm.ptr, i64
    llvm.call @sink(%v2) : (!llvm.ptr) -> ()
    llvm.return
  }
  llvm.func @"t.returned"() -> !llvm.ptr {
    %v1 = go.new @type.int, i64
    llvm.return %v1 : !llvm.ptr
  }
  llvm.func @"t.loop"(%a0: i1) {
    llvm.br ^bb1
  ^bb1:
    %v1 = go.new @type.int, i64
    llvm.br ^bb2(%v1 : !llvm.ptr)
  ^bb2(%v3: !llvm.ptr):
    %v4 = llvm.load %v3 : !llvm.ptr -> i64
    llvm.cond_br %a0, ^bb1, ^bb3
  ^bb3:
    llvm.return
  }
  llvm.func @"t.keeps"(%a0: !llvm.ptr {go.noescape}, %a1: !llvm.ptr) {
    llvm.store %a0, %a1 : !llvm.ptr, !llvm.ptr
    llvm.return
  }
}
`

func TestEscapeAccepted(t *testing.T) {
	before := strings.Replace(escFuncs, "%a0: !llvm.ptr {go.noescape}, %a1", "%a0: !llvm.ptr, %a1", 1)
	r := escapeCase(t, before, stackOn(before, "%v1"))
	if len(r.Bad) != 0 || r.Stack != 1 || r.Trusted != 1 {
		t.Fatalf("want one accepted stack allocation and one trusted contract, got %+v", r)
	}
}

func TestEscapeRejected(t *testing.T) {
	before := strings.Replace(escFuncs, "%a0: !llvm.ptr {go.noescape}, %a1", "%a0: !llvm.ptr, %a1", 1)
	for _, fn := range []string{"t.stored", "t.passed", "t.returned", "t.loop"} {
		// put only fn's allocation on the stack
		i := strings.Index(before, `@"`+fn+`"`)
		j := i + strings.Index(before[i:], "go.new @type.int, i64") + len("go.new @type.int, i64")
		after := before[:j] + " stack" + before[j:]
		r := escapeCase(t, before, after)
		if r.Stack != 1 || len(r.Bad) != 1 || !strings.Contains(r.Bad[0], fn) {
			t.Errorf("%s: want its stack allocation rejected, got %+v", fn, r)
		}
	}
}

func TestEscapeSummaryRejected(t *testing.T) {
	before := strings.Replace(escFuncs, "%a0: !llvm.ptr {go.noescape}, %a1", "%a0: !llvm.ptr, %a1", 1)
	r := escapeCase(t, before, escFuncs)
	if r.Summaries != 1 || len(r.Bad) != 1 || !strings.Contains(r.Bad[0], "t.keeps") {
		t.Fatalf("want the go.noescape claim on t.keeps rejected, got %+v", r)
	}
}

func TestEscapeLostStack(t *testing.T) {
	before := strings.Replace(escFuncs, "%a0: !llvm.ptr {go.noescape}, %a1", "%a0: !llvm.ptr, %a1", 1)
	r := escapeCase(t, stackOn(before, "%v1"), before)
	if len(r.Bad) != 1 || !strings.Contains(r.Bad[0], "lost") {
		t.Fatalf("want a lost stack attribute reported, got %+v", r)
	}
}

func TestEscapeOpsChanged(t *testing.T) {
	before := strings.Replace(escFuncs, "%a0: !llvm.ptr {go.noescape}, %a1", "%a0: !llvm.ptr, %a1", 1)
	after := strings.Replace(before, "    %v2 = llvm.load %v1 : !llvm.ptr -> i64\n    llvm.call @reader", "    llvm.call @reader", 1)
	dir := t.TempDir()
	b, a := filepath.Join(dir, "b.mlir"), filepath.Join(dir, "a.mlir")
	os.WriteFile(b, []byte(before), 0o644)
	os.WriteFile(a, []byte(after), 0o644)
	if _, err := CheckEscape(b, a); err == nil {
		t.Fatal("want an error for an op the pass removed")
	}
}
