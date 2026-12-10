// Command outptr calls C runtime functions that return a count through a Go
// *int, with the slot set to -1 before the call. The C side must write the
// whole Go int: a C write of 4 bytes into the 8-byte Go int on wasm leaves
// the high half at -1, and the count differs from a call made with a zeroed
// slot. tests/wasm/outptr/run.sh runs it.
package main

import (
	"fmt"
	"os"
	"unsafe"
)

//go:linkname rtTypelinks rt_typelinks
//go:noescape
func rtTypelinks(n *int) unsafe.Pointer

//go:linkname rtPcln rt_pcln
//go:noescape
func rtPcln(table *unsafe.Pointer, n *int, base *uintptr) int32

func main() {
	fail := false
	check := func(name string, zero, dirty int) {
		if zero != dirty {
			fmt.Printf("FAIL %s: %d with a zeroed slot, %d with a slot of -1\n", name, zero, dirty)
			fail = true
		} else {
			fmt.Printf("ok   %s: %d\n", name, zero)
		}
	}
	// A type in the table: reflect's links hold the program's descriptors.
	_ = fmt.Sprint(map[string]int{"a": 1})

	n0, n1 := 0, -1
	rtTypelinks(&n0)
	rtTypelinks(&n1)
	check("rt_typelinks", n0, n1)

	var t unsafe.Pointer
	var b uintptr
	l0, l1 := 0, -1
	ok0 := rtPcln(&t, &l0, &b)
	ok1 := rtPcln(&t, &l1, &b)
	switch {
	case ok0 != ok1:
		fmt.Println("FAIL rt_pcln: the two calls disagree on the table")
		fail = true
	case ok0 == 0:
		// No table: a host without marmot.pcln (Node's WASI). rt_pcln
		// writes nothing then; internal/target TestRuntimePointerParams
		// checks its declaration.
		fmt.Println("skip rt_pcln: this host gives no table")
	default:
		check("rt_pcln", l0, l1)
	}
	if fail {
		os.Exit(1)
	}
}
