//go:build wasip1

// The call cost of a wasm import in a page (tests/wasm/web/run.sh): calls
// of an empty JavaScript function, and of a draw method on an object in a
// handle table, as web/wgpu makes them. callcost_gc is the same with
// syscall/js under gc.
package main

import (
	"fmt"
	"time"

	_ "github.com/Gaurav-Gosain/marmot/web"
)

//go:wasmimport bench noop
func noop(a int32)

//go:wasmimport bench draw
func draw(h int32, v, i, fv, fi uint32)

const n = 2000000

func main() {
	for range 2 { // the first round warms up the engine
		t0 := time.Now()
		for i := range n {
			noop(int32(i))
		}
		t1 := time.Now()
		for i := range n {
			draw(1, uint32(i), 1, 0, 0)
		}
		t2 := time.Now()
		fmt.Printf("import noop: %.1f ns/call\n", float64(t1.Sub(t0).Nanoseconds())/n)
		fmt.Printf("import draw: %.1f ns/call\n", float64(t2.Sub(t1).Nanoseconds())/n)
	}
}
