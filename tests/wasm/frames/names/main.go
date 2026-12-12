// Command names prints the function names that runtime.Caller, FuncForPC and
// CallersFrames give for closures, nested closures, method values, a
// generic function's closure, deferred and go closures and a package init
// closure. gc names a closure main.f.func1, a deferred closure in it
// main.f.func1.1, and the main package main whatever its import path. With
// MARMOT_WASM_FRAMES the frame chain must give the same names.
package main

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
)

func here(tag string) {
	pc, _, line, _ := runtime.Caller(1)
	fmt.Println(tag+":", runtime.FuncForPC(pc).Name(), line)
}

// walk prints the functions of the caller's stack up to main.main.
func walk() {
	pcs := make([]uintptr, 32)
	n := runtime.Callers(2, pcs)
	fr := runtime.CallersFrames(pcs[:n])
	var names []string
	for {
		f, more := fr.Next()
		names = append(names, f.Function)
		if f.Function == "main.main" || !more {
			break
		}
	}
	fmt.Println("stack:", strings.Join(names, " < "))
}

// who returns the name FuncForPC gives the pc of its caller's call.
//
//go:noinline
func who() string {
	pc, _, _, _ := runtime.Caller(1)
	return runtime.FuncForPC(pc).Name()
}

// show is inlined: its call of fmt.Println is the next call site after
// a call of who.
func show(s string) { fmt.Println("caller of who:", s) }

type T struct{ n int }

func (t T) Val() { here("method value") }

func (t *T) Ptr() { here("pointer method value") }

func Gen[X any](x X) func() {
	return func() { here("generic closure") }
}

var initClosure = func() { here("init closure") }

func outer() func() {
	return func() {
		here("closure")
		walk()
	}
}

func main() {
	outer()()
	initClosure()
	t := T{1}
	f := t.Val
	f()
	g := (&t).Ptr
	g()
	h := T.Val
	h(t)
	Gen(1)()
	func() {
		defer func() { here("deferred closure") }()
	}()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		here("go closure")
	}()
	wg.Wait()
	fmt.Println("FuncForPC(0) is nil:", runtime.FuncForPC(0) == nil)
	w := who()
	show(w)
	// A -release build of runtime/debug.SetGCPercent once stopped the
	// backend: a split group without a frame kept the frame globals.
	fmt.Println("GC percent:", debug.SetGCPercent(debug.SetGCPercent(100)))
}
