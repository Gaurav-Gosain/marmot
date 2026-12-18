package main

// A collection frees an object the program dropped, whatever numbers the
// runtime keeps. With MemProfileRate 1 the heap profile samples every
// allocation of the slow path, and the runtime keeps the next sample point
// as a count of bytes allocated: after the 4 MiB slice it equals about the
// bytes allocated so far, which on wasip1 (a heap at a low address) is an
// address inside the slice. A collector that reads the runtime's counters
// as pointers keeps the slice.
//
// A conservative collector can also keep the slice by a random word, such
// as a hash seed in a heap object, that happens to point into it: on wasip1
// each such word hits a 4 MiB slice with odds of about 1 in 1024. A counter
// follows the newest allocation, so it keeps every slice. A random word
// keeps one fixed range. So the test drops up to three slices, each at a
// new address while the ones before it stay kept, and passes when one of
// them is freed.

import (
	"fmt"
	"runtime"
)

func init() { runtime.MemProfileRate = 1 }

var sink int

//go:noinline
func drop() {
	b := make([]byte, 4<<20)
	b[len(b)-1] = 1
	sink += int(b[0])
}

//go:noinline
func other() [64]uintptr {
	var a [64]uintptr // overwrite the stack drop used
	return a
}

// attempt drops one slice and reports whether a collection frees it.
func attempt() bool {
	var m runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m)
	before := m.HeapAlloc
	drop()
	_ = other()
	runtime.GC()
	runtime.ReadMemStats(&m)
	return m.HeapAlloc < before+2<<20
}

func main() {
	freed := false
	for i := 0; i < 3 && !freed; i++ {
		freed = attempt()
	}
	fmt.Println("the dropped slice is freed:", freed)
}
