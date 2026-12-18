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
//	PROG deepgc     a goroutine 5000 calls deep that allocates on every
//	                level and collects at the bottom: the collector unwinds
//	                it to scan it (prints "deepgc 629476")
//	PROG deepblock  a goroutine that blocks on a channel 3000 calls deep
//	                (prints "deepblock 3007")
//	PROG engine     a goroutine that recurses with no shadow frame until the
//	                engine's own call stack ends: the engine stops it, with
//	                its message (not an empty output)
//
// deepgc and deepblock passed 2000 calls and trapped at 3000 with no
// message while each goroutine's Asyncify buffer was half of its 64 KiB
// stack (tests/run/audit/probe_esc_deep_recursion).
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

// sink keeps each level's allocation on the heap.
var sink *[8000]byte

//go:noinline
func deepgc(n int) int {
	p := new([8000]byte)
	p[n%8000] = byte(n)
	sink = p
	if n == 0 {
		runtime.GC()
		return int(p[0])
	}
	return deepgc(n-1) + int(p[n%8000])
}

// deepblock and engine recurse through these variables, set in main:
// -release turned a direct call with an accumulator into a loop (engine
// never ended), and the compiler cannot see through a variable.
var deepblockFn func(int, chan int) int
var engineFn func(int) int

//go:noinline
func deepblock(n int, c chan int) int {
	if n == 0 {
		runtime.GC()
		return <-c
	}
	return deepblockFn(n-1, c) + n%3
}

// engine mixes * and ^ after the call: LLVM turns a recursion whose
// result only feeds one associative operation into a loop, and -release
// saw through engineFn (engine never ended).
//
//go:noinline
func engine(n int) int {
	return engineFn(n+1)*3 ^ n
}

func main() {
	// gc's limit for the same programs, so that gc reports the overflow too
	// (its stacks grow to 1 GB by default).
	debug.SetMaxStack(1 << 20)
	deepblockFn, engineFn = deepblock, engine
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
	case "deepgc":
		done := make(chan int)
		go func() { done <- deepgc(5000) }()
		fmt.Println("deepgc", <-done)
	case "deepblock":
		c, done := make(chan int), make(chan int)
		go func() { done <- deepblock(3000, c) }()
		c <- 7
		fmt.Println("deepblock", <-done)
	case "engine":
		done := make(chan int)
		go func() { done <- engine(0) }()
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
