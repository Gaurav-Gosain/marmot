// Command exact makes a []byte of exactly 4 GiB on wasip1/wasm. The size
// passes makeslice's check (maxAlloc is 1<<32, as in gc) but does not fit in
// the C runtime's 32-bit uintptr_t, so the program must stop with out of
// memory, as gc does. Cut to 32 bits the size was 0 and the slice covered
// memory it did not own.
package main

import "fmt"

var big = 1 << 32

func main() {
	b := make([]byte, big)
	b[1<<20] = 1
	fmt.Println("exact: no stop, len", len(b))
}
