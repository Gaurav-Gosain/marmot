// Command trap compares two strings of 4 GiB + 16 bytes on wasip1/wasm,
// made with unsafe.String over 16-byte arrays. The compare passes the
// length to the C runtime (rt_mem_equal), whose int is 32 bits there: the
// program must stop with "does not fit in 32 bits". Cut to 32 bits the
// length was 16, and the compare said equal after reading 16 bytes.
package main

import (
	"fmt"
	"unsafe"
)

var big = 1<<32 + 16

func main() {
	var a, b [16]byte
	x := unsafe.String(&a[0], big)
	y := unsafe.String(&b[0], big)
	fmt.Println("trap: no stop, equal", x == y)
}
