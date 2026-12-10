// Garbage large objects are freed. Each 1 MiB buffer is dropped right
// after use, so after a collection almost nothing is live. A word of static
// data that the collector scans as a root and whose value falls in a
// buffer (a string tail, a small integer) keeps that buffer: with a low
// heap, as on wasm, that held most of them. On wasm the collector skips
// pointer-free package variables and constant data (.rodata, whose bounds
// the link writes into the runtime).
package main

import (
	"fmt"
	"runtime"
)

var sink []byte

func main() {
	for i := 0; i < 600; i++ {
		b := make([]byte, 1<<20)
		b[i] = 1
		sink = b[:1]
	}
	sink = nil
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	if ms.HeapAlloc > 32<<20 {
		fmt.Printf("live after collection: %d MiB of 600 MiB garbage\n", ms.HeapAlloc>>20)
		return
	}
	fmt.Println("ok")
}
