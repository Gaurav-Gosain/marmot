// Defer record elision on cases that differ by target. Each case has one
// panic source inside a frame whose deferred call cannot panic, and the
// deferred call must run while the panic unwinds (marks=1). The expected
// output is gc's: deferelide_arch.out (native) and .out.wasm (wasip1).
//
// On wasm, maxAlloc is 1<<32, so a constant make of 1<<33 bytes panics
// with "makeslice: len out of range". The may-panic analysis only flagged
// constant allocations of 1<<40 bytes or more. On native targets, a load
// through a small non-nil address made with unsafe faults, and gc turns
// the fault into a nil dereference panic. On wasm that address is valid
// memory, so the case does not run there. The case prints the loaded value:
// a release build may drop a load whose value nothing uses.
package main

import (
	"fmt"
	"runtime"
	"unsafe"
)

var marks int

func mark() { marks++ }

func try(name string, f func()) {
	defer func() {
		r := recover()
		fmt.Printf("%-16s marks=%d recovered=%v\n", name, marks, r != nil)
	}()
	marks = 0
	f()
}

var sink []byte

//go:noinline
func makeHuge() { defer mark(); sink = make([]byte, 1<<33) }

//go:noinline
func badLoad(p *int) int { defer mark(); return *p }

func main() {
	if runtime.GOARCH == "wasm" {
		try("wasm make 8 GiB", makeHuge)
	} else {
		try("bad pointer", func() { fmt.Println(badLoad((*int)(unsafe.Pointer(uintptr(16))))) })
	}
}
