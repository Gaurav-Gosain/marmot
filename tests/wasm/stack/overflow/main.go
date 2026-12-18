// The stack limit checks on wasm (the backend's WasmStackCheck.cpp, the
// runtime's arch_wasm32.c): a goroutine that recurses past its stack stops
// with gc's stack overflow report and exit status 2. Before the checks, wasm
// has no guard page, and such a frame overwrote the memory below the stack
// (the heap) with no error.
//
//	PROG goroutine  recurse in another goroutine (the default)
//	PROG main       recurse in the main goroutine (MARMOT_MAINSTACKSIZE=64k:
//	                with its 8 MiB default, the engine's own call stack runs
//	                out first, and the engine traps)
//	PROG bigframe   a goroutine with a 48 KiB local: codegen puts it on the
//	                heap (at most 4 KiB per value and 7 KiB per frame on
//	                wasm), so it runs on the smallest stack (prints 16)
//	PROG ok         goroutines that recurse within their stacks and switch
//	                while deep: no false report (prints "ok")
package main

import (
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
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

//go:noinline
func bounded(n int, yield bool) int {
	var pad [256]byte
	if n == 0 {
		if yield {
			runtime.Gosched()
			runtime.GC()
		}
		return touch(&pad, n)
	}
	return bounded(n-1, yield) + touch(&pad, n)
}

//go:noinline
func big(n int) int {
	var b [48 << 10]byte
	for i := range b {
		b[i] = byte(i + n)
	}
	return int(b[n]) + bounded(1, false)
}

func main() {
	// gc's limit for the same programs, so that gc reports the overflow too
	// (its stacks grow to 1 GB by default).
	debug.SetMaxStack(1 << 20)
	mode := "goroutine"
	if len(os.Args) > 1 {
		mode = os.Args[1]
	}
	fmt.Println("start", mode)
	switch mode {
	case "main":
		fmt.Println(deep(0))
	case "goroutine":
		done := make(chan int)
		go func() { done <- deep(0) }()
		fmt.Println(<-done)
	case "bigframe":
		done := make(chan int)
		go func() { done <- big(7) }()
		fmt.Println(<-done)
	case "ok":
		const n = 64
		done := make(chan int, n)
		for i := 0; i < n; i++ {
			go func() { done <- bounded(40, true) }()
		}
		sum := 0
		for i := 0; i < n; i++ {
			sum += <-done
		}
		fmt.Println("ok", sum)
	}
}
