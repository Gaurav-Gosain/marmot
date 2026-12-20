// Four 8 MiB slices that the program no longer reaches must be freed by the
// next runtime.GC. A local array holds them, and the function reads it for
// the last time before it calls inuse. The array is a frame object whose
// address does not escape (every use is a load or store address). A frame
// object is scanned whole, so its stale slice headers keep the slices
// alive. A stack map that leaves out such an object after its last touch
// (tier0 maps, rule 2) frees them. Counts, not timings: the heap in use
// after the collection must fall by the slices' size.
package main

import (
	"fmt"
	"runtime"
)

const n = 1 << 20 // 8 MiB of int per slice, 32 MiB in all

var sink []*[16]byte

func inuse() uint64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

//go:noinline
func inArray() bool {
	var a [4][]int
	for i := range a {
		a[i] = make([]int, n)
		for j := range a[i] {
			a[i][j] = j
		}
	}
	sum := 0
	for i := range a {
		for _, x := range a[i] {
			sum += x
		}
	}
	sink = sink[:0]
	for i := 0; i < 1000; i++ {
		sink = append(sink, new([16]byte))
	}
	return sum > 0 && inuse() < 4*n*8/2
}

func main() {
	fmt.Println("array freed:", inArray())
}
