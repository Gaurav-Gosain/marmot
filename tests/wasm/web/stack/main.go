//go:build marmot_web

// The stack limit checks under -target web (tests/wasm/web/run.sh, harness.mjs
// run): a goroutine that recurses past its stack stops with gc's report
// ("runtime: goroutine stack exceeds", "fatal error: stack overflow") and
// exit status 2, as tests/wasm/stack does under WASI. Before the checks, wasm
// has no guard page, and the frames overwrote the heap below the stack with
// no error.
package main

import (
	"fmt"
	"runtime/debug"

	"github.com/Gaurav-Gosain/marmot/web"
)

// touch keeps pad in the frame of deep, and the call after the recursive
// one keeps the compiler from turning the recursion into a loop.
//
//go:noinline
func touch(p *[256]byte, n int) int {
	p[n%256]++
	return int(p[n%256])
}

//go:noinline
func deep(n int) int {
	var pad [256]byte
	return deep(n+1) + touch(&pad, n)
}

func main() {
	debug.SetMaxStack(1 << 20)
	web.OnFrame(func(float64) {})
	fmt.Println("start")
	done := make(chan int)
	go func() { done <- deep(0) }()
	fmt.Println(<-done)
}
