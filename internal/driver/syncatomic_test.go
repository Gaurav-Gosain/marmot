package driver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSyncAtomicIntrinsics checks that calls of sync/atomic's exported
// functions and of the methods of its integer and Pointer types become
// atomic instructions at the call in a dev build, as gc's compiler makes
// them: they were calls across packages, which a dev build does not inline
// (the dev profile of a server showed them). Bool's methods stay calls.
func TestSyncAtomicIntrinsics(t *testing.T) {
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
	"sync/atomic"
	"unsafe"
)

type node struct{ v int }

var (
	n   int64
	u   uint32
	p   unsafe.Pointer
	i64 atomic.Int64
	u32 atomic.Uint32
	up  atomic.Uintptr
	pt  atomic.Pointer[node]
	b   atomic.Bool
)

func main() {
	atomic.AddInt64(&n, 1)
	atomic.StoreUint32(&u, atomic.LoadUint32(&u)+1)
	atomic.CompareAndSwapPointer(&p, nil, unsafe.Pointer(&node{}))
	_ = atomic.SwapInt64(&n, 3)
	_ = atomic.OrUint32(&u, 4)
	i64.Add(2)
	u32.Store(u32.Load() + 1)
	_ = up.CompareAndSwap(0, 1)
	pt.Store(&node{v: 1})
	_ = pt.Load()
	b.Store(true)
	println(n, u, i64.Load(), u32.Load(), up.Load(), pt.Load().v, b.Load())
}
`
	dir := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module example.com/atomics\n\ngo 1.24\n", "main.go": src} {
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
	for _, callee := range []string{"sync/atomic.AddInt64", "sync/atomic.LoadUint32", "sync/atomic.StoreUint32",
		"sync/atomic.CompareAndSwapPointer", "sync/atomic.SwapInt64", "sync/atomic.OrUint32",
		"sync/atomic.(*Int64).Add", "sync/atomic.(*Int64).Load", "sync/atomic.(*Uint32).Store", "sync/atomic.(*Uint32).Load",
		"sync/atomic.(*Uintptr).CompareAndSwap", "sync/atomic.(*Uintptr).Load", "sync/atomic.(*Pointer["} {
		if strings.Contains(text, "@\""+callee) {
			t.Errorf("main calls %s; want the atomic instruction inline", callee)
		}
	}
	for _, op := range []string{"llvm.atomicrmw add", "llvm.atomicrmw xchg", "llvm.atomicrmw _or", "llvm.cmpxchg", "atomic seq_cst"} {
		if !strings.Contains(text, op) {
			t.Errorf("main has no %s", op)
		}
	}
	if !strings.Contains(text, "@\"sync/atomic.(*Bool).Load") {
		t.Errorf("(*atomic.Bool).Load is not a call; Bool's methods should stay calls")
	}
}
