// Package variables without pointers share one data section on wasm
// (marmot_noptrdata). LLVM gives a section the flags of its first global: a
// read-only, unnamed_addr, NUL-terminated byte array makes it a mergeable C
// string section, and wasm-ld then folds equal pieces of every variable in
// it into one. w1 and w2 must keep their own storage.
package main

import (
	"fmt"
	"os"
)

var k = [4]byte{'a', 'b', 'c', 0}
var w1 = [4]byte{'a', 'b', 'c', 0}
var w2 = [4]byte{'a', 'b', 'c', 0}
var k16 = [3]uint16{'d', 'e', 0}
var w3 = [3]uint16{'d', 'e', 0}
var w4 = [3]uint16{'d', 'e', 0}

func main() {
	i := len(os.Args) % 3
	w1[0] = 'x'
	w3[0] = 'y'
	fmt.Println(string(k[:3]), k[i], string(w1[:3]), string(w2[:3]))
	fmt.Println(k16[i], w3[0], w4[0], &w1 != &w2, &w3 != &w4)
}
