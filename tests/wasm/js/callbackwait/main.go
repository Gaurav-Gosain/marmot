//go:build js

// callbackwait: js.FuncOf functions that wait. From an idle Go (a timer)
// and during a call from Go (nested), a function that waits for a
// goroutine or for a timer holds JavaScript until it returns, as in gc.
// Also: three levels of nesting, and a released function.
package main

import (
	"fmt"
	"syscall/js"
	"time"
)

var g = js.Global()

func main() {
	done := make(chan string, 1)
	report := js.FuncOf(func(_ js.Value, args []js.Value) any {
		done <- args[0].String()
		return nil
	})
	g.Set("goReport", report)

	// From idle: a timer calls goAdd, which waits for a goroutine.
	add := js.FuncOf(func(_ js.Value, args []js.Value) any {
		c := make(chan int)
		go func() { c <- args[0].Int() + args[1].Int() }()
		return <-c
	})
	g.Set("goAdd", add)
	g.Call("setTimeout", g.Get("Function").New("goReport('idle ' + goAdd(2, 3))"), 0)
	fmt.Println(<-done)

	// From idle: a function that sleeps holds JavaScript until it returns.
	nap := js.FuncOf(func(_ js.Value, _ []js.Value) any {
		time.Sleep(10 * time.Millisecond)
		return "rested"
	})
	g.Set("goNap", nap)
	g.Call("setTimeout", g.Get("Function").New("const t = Date.now(); const r = goNap(); goReport('idle sleep ' + r + ' ' + (Date.now() - t >= 9))"), 0)
	fmt.Println(<-done)

	// Nested, waiting for a goroutine and for a timer.
	work := make(chan int)
	go func() {
		for v := range work {
			work <- v + 1
		}
	}()
	handoff := js.FuncOf(func(_ js.Value, args []js.Value) any {
		work <- args[0].Int()
		return <-work
	})
	fmt.Println("nested handoff", handoff.Invoke(41).Int())
	t := time.Now()
	fmt.Println("nested sleep", nap.Invoke().String(), time.Since(t) >= 10*time.Millisecond)

	// Nested twice: Go calls JavaScript calls Go calls JavaScript calls Go,
	// and the innermost function waits for a goroutine.
	inner := js.FuncOf(func(_ js.Value, args []js.Value) any { return fmt.Sprint("inner ", handoff.Invoke(args[0]).Int()) })
	outer := js.FuncOf(func(_ js.Value, _ []js.Value) any { return inner.Invoke(1).String() + " outer" })
	fmt.Println(outer.Invoke().String())

	// A released function is not called: gc logs an error and the call
	// returns undefined.
	gone := js.FuncOf(func(_ js.Value, _ []js.Value) any { return 1 })
	gone.Release()
	fmt.Println("released", gone.Invoke().IsUndefined())

	for _, f := range []js.Func{report, add, nap, handoff, inner, outer} {
		f.Release()
	}
}
