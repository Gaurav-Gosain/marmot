// A 32 MiB slice that the program no longer reaches must be freed by the
// next runtime.GC. Two shapes: a callee that allocated and dropped it has
// returned, and a frame drops it before it calls inuse. inuse's MemStats is
// a frame object that is written only after its runtime.GC calls; while
// they run it is uninitialized stack that still holds the slice's pointer
// from earlier calls, and a frame object is scanned whole. A stack map that
// leaves out a frame object before its first touch (tier0 maps, rule 1)
// frees it. Counts, not timings: the heap in use after the collection must
// fall by the slice's size.
package main

import (
	"fmt"
	"runtime"
)

const n = 4 << 20 // 32 MiB of int

var sink []*[16]byte

func inuse() uint64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

//go:noinline
func fill() int {
	xs := make([]int, n)
	for i := range xs {
		xs[i] = i
	}
	sum := 0
	for _, x := range xs {
		sum += x
	}
	return sum
}

//go:noinline
func local() bool {
	sum := fill()
	sink = sink[:0]
	for i := 0; i < 1000; i++ {
		sink = append(sink, new([16]byte))
	}
	return sum > 0 && inuse() < n*8/2
}

//go:noinline
func inFrame() bool {
	xs := make([]int, n)
	for i := range xs {
		xs[i] = i
	}
	sum := 0
	for _, x := range xs {
		sum += x
	}
	sink = sink[:0]
	for i := 0; i < 1000; i++ {
		sink = append(sink, new([16]byte))
	}
	return sum > 0 && inuse() < n*8/2
}

func main() {
	fmt.Println("callee freed:", local())
	fmt.Println("frame freed:", inFrame())
}
