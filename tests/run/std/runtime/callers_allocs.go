// runtime.Callers does not allocate on a shallow stack, as in gc, also
// when pc is larger than the walk's own array. tests/wasm/deepcallers runs
// it on wasm with the host stack imports.
package main

import (
	"fmt"
	"runtime"
)

// mallocs counts the heap allocations of 100 calls of f, after one call
// that may set up state on first use.
func mallocs(f func()) uint64 {
	f()
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	for range 100 {
		f()
	}
	runtime.ReadMemStats(&b)
	return b.Mallocs - a.Mallocs
}

func main() {
	pc := make([]uintptr, 1024)
	fmt.Println("Callers with 1024 entries allocates:", mallocs(func() { runtime.Callers(0, pc) }) != 0)
	fmt.Println("Callers with 32 entries allocates:", mallocs(func() { runtime.Callers(0, pc[:32]) }) != 0)
	fmt.Println("Callers with skip 3 allocates:", mallocs(func() { runtime.Callers(3, pc[:32]) }) != 0)
}
