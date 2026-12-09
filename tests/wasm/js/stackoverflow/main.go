// A goroutine that recurses past its stack stops with gc's stack overflow
// report and exit status 2. marmot's wasm stacks have a fixed size, and
// every function with a frame checks the stack limit (tests/wasm/stack).
package main

import (
	"fmt"
	"runtime/debug"
)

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
	// gc's stacks grow to 1 GB by default: a smaller limit for the page.
	debug.SetMaxStack(1 << 20)
	fmt.Println("start")
	done := make(chan int)
	go func() { done <- deep(0) }()
	fmt.Println(<-done)
}
