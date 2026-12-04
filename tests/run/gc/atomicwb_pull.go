// Pointers stored the way bytedance/gopkg stores them: a pull of gc's
// runtime.atomicwb, then an atomic store of the pointer bits with no
// barrier of its own, while collections run. Meant for conform -modes cards
// (MARMOT_WB=cards, MARMOT_GC_CONC=1, MARMOT_GC_VERIFY=1, GOGC=10): if
// atomicwb did not shade the new pointer, gc verify reports reachable
// objects left unmarked, or a freed node is read back with another value.
package main

import (
	"fmt"
	"sync/atomic"
	"unsafe"
)

//go:linkname atomicwb runtime.atomicwb
func atomicwb(ptr *unsafe.Pointer, new unsafe.Pointer)

type node struct {
	v   int
	pad [6]int
}

// A heap array: its elements are reached only while the mark runs beside
// the program.
var slots []unsafe.Pointer

//go:noinline
func store(i, v int) {
	n := &node{v: v}
	p := unsafe.Pointer(n)
	atomicwb(&slots[i], p)
	atomic.StoreUintptr((*uintptr)(unsafe.Pointer(&slots[i])), uintptr(p))
}

func main() {
	const n = 1 << 12
	slots = make([]unsafe.Pointer, n)
	for i := range n {
		store(i, i)
	}
	bad := 0
	for round := 1; round <= 200; round++ {
		for i := range n {
			store(i, round*n+i)
		}
		for i := range n {
			if v := (*node)(atomic.LoadPointer(&slots[i])).v; v != round*n+i {
				bad++
			}
		}
		_ = make([]byte, 64<<10) // allocation that paces the collector
	}
	fmt.Println("atomicwb stores, wrong values:", bad)
}
