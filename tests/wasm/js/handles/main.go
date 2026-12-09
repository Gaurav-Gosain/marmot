//go:build js

// handles: 10,000 frames, each passing a new Uint8Array to JavaScript, as
// tuios does for each output write. The finalizers of the Values free
// their handles (finalizeRef), so the host's table stays far below one
// entry per frame.
package main

import (
	"fmt"
	"runtime"
	"syscall/js"
)

// last keeps each frame's bytes on the heap, as a write's buffer is: the
// frames must allocate for collections to run.
var last []byte

func main() {
	g := js.Global()
	sink := g.Get("Function").New("a", "globalThis.goBytes = (globalThis.goBytes || 0) + a.length")
	values := g.Get("harnessGo").Get("_values")
	u8 := g.Get("Uint8Array")
	most := 0
	for i := range 10000 {
		out := make([]byte, 4096)
		out[0] = byte(i)
		last = out
		arr := u8.New(len(out))
		js.CopyBytesToJS(arr, out)
		sink.Invoke(arr)
		// A frame ends when its goroutine yields, as a write that waits for
		// the next output does. The finalizer goroutine runs only then: wasm
		// has no preemption, in gc either.
		runtime.Gosched()
		if i%100 == 0 {
			most = max(most, values.Length())
		}
	}
	most = max(most, values.Length())
	fmt.Println("bytes", g.Get("goBytes").Int())
	fmt.Println("table flat:", most < 2500)
	if most >= 2500 {
		fmt.Println("table length", most)
	}
}
