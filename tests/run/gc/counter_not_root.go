package main

// A collection frees an object the program dropped, whatever numbers the
// runtime keeps. With MemProfileRate 1 the heap profile samples every
// allocation of the slow path, and the runtime keeps the next sample point
// as a count of bytes allocated: after the 4 MiB slice it equals about the
// bytes allocated so far, which on wasip1 (a heap at a low address) is an
// address inside the slice. A collector that reads the runtime's counters
// as pointers keeps the slice.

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

func main() {
	drop()
	_ = other()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	fmt.Println("the dropped slice is freed:", m.HeapAlloc < 2<<20)
}
