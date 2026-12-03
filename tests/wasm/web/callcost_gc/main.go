//go:build js

// callcost under gc with syscall/js (tests/wasm/web/run.sh): the same
// calls as ../callcost, made the way Go's WebGPU bindings make them.
package main

import (
	"fmt"
	"syscall/js"
	"time"
)

const n = 2000000

func main() {
	bench := js.Global().Get("bench")
	noop := bench.Get("noop")
	obj := bench.Get("obj")
	for range 2 {
		t0 := time.Now()
		for i := range n {
			noop.Invoke(i)
		}
		t1 := time.Now()
		for i := range n {
			obj.Call("draw", i, 1, 0, 0)
		}
		t2 := time.Now()
		fmt.Printf("syscall/js noop (Invoke): %.1f ns/call\n", float64(t1.Sub(t0).Nanoseconds())/n)
		fmt.Printf("syscall/js draw (Call): %.1f ns/call\n", float64(t2.Sub(t1).Nanoseconds())/n)
	}
}
