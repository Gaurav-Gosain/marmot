// Command rtroots checks where the runtime's C statics live on wasm.
//
// On wasip1 the collector scans only the runtime statics marked RT_ROOT
// (runtime/core/src/internal.h). Every writable runtime static must carry
// RT_ROOT (it holds heap pointers), RT_NOTPTR (a pointer or pointer-sized
// integer type that holds none) or RT_DATA (no pointer at all).
//
// rtroots reads the DWARF of a module linked from the runtime's objects
// (built with -g, linked with --export=__data_end) and the names of its
// data segments; zero data past the last segment is .bss. It prints each static with no marker, and each RT_DATA static
// whose type holds a pointer or a pointer-sized integer, and exits 1 when
// there is one.
//
//	go run ./verify/rtroots MODULE.wasm
package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: rtroots MODULE.wasm")
		os.Exit(2)
	}
	b, err := os.ReadFile(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "rtroots:", err)
		os.Exit(2)
	}
	bad, err := check(b)
	if err != nil {
		fmt.Fprintln(os.Stderr, "rtroots:", err)
		os.Exit(2)
	}
	for _, f := range bad {
		fmt.Fprintln(os.Stderr, f)
	}
	if len(bad) > 0 {
		fmt.Fprintf(os.Stderr, "rtroots: %d runtime statics need a marker (runtime/core/src/internal.h)\n", len(bad))
		os.Exit(1)
	}
}
