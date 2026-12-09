//go:build js

// callbacks: JavaScript calls into Go through js.FuncOf: synchronous calls
// (also nested), this, return values, timers, promises, events, a promise
// that a goroutine resolves, and an event that wakes Go after it went idle.
package main

import (
	"fmt"
	"strconv"
	"syscall/js"
	"time"
)

func main() {
	g := js.Global()
	double := js.FuncOf(func(this js.Value, args []js.Value) any { return args[0].Int() * 2 })
	fmt.Println("map", js.ValueOf([]any{1, 2, 3}).Call("map", double).Call("join", ",").String())
	double.Release()

	obj := g.Get("Object").New()
	obj.Set("k", 7)
	obj.Set("getK", js.FuncOf(func(this js.Value, args []js.Value) any { return this.Get("k") }))
	fmt.Println("this", obj.Call("getK").Int())

	var depth js.Func
	depth = js.FuncOf(func(this js.Value, args []js.Value) any {
		n := args[0].Int()
		if n == 0 {
			return "bottom"
		}
		return "d" + strconv.Itoa(n) + "," + depth.Invoke(n-1).String()
	})
	fmt.Println("nested", depth.Invoke(3).String())

	ret := js.FuncOf(func(this js.Value, args []js.Value) any {
		return map[string]any{"x": 1, "y": []any{"a", nil, false}, "z": js.Null()}
	})
	r := ret.Invoke()
	fmt.Println("return", r.Get("x").Int(), g.Get("JSON").Call("stringify", r.Get("y")).String(), r.Get("z").IsNull())
	fmt.Println("no return", js.FuncOf(func(js.Value, []js.Value) any { return nil }).Invoke().IsNull())

	done := make(chan string)
	cb := js.FuncOf(func(this js.Value, args []js.Value) any {
		done <- "timeout " + args[0].String()
		return nil
	})
	g.Call("setTimeout", cb, 10, "fired")
	fmt.Println(<-done)
	cb.Release()

	g.Get("Promise").Call("resolve", 41).Call("then", js.FuncOf(func(this js.Value, args []js.Value) any {
		done <- "promise " + strconv.Itoa(args[0].Int()+1)
		return nil
	}))
	fmt.Println(<-done)

	executor := js.FuncOf(func(this js.Value, args []js.Value) any {
		resolve := args[0]
		go func() {
			time.Sleep(5 * time.Millisecond)
			resolve.Invoke("from a goroutine")
		}()
		return nil
	})
	g.Get("Promise").New(executor).Call("then", js.FuncOf(func(this js.Value, args []js.Value) any {
		done <- "resolved " + args[0].String()
		return nil
	}))
	fmt.Println(<-done)

	et := g.Get("EventTarget").New()
	et.Call("addEventListener", "ping", js.FuncOf(func(this js.Value, args []js.Value) any {
		fmt.Println("event", args[0].Get("type").String(), args[0].Get("detail").Int())
		return nil
	}))
	et.Call("dispatchEvent", g.Get("CustomEvent").New("ping", map[string]any{"detail": 9}))

	ticks := 0
	var iv js.Value
	tick := js.FuncOf(func(this js.Value, args []js.Value) any {
		ticks++
		if ticks == 5 {
			g.Call("clearInterval", iv)
			done <- "interval " + strconv.Itoa(ticks)
		}
		return nil
	})
	iv = g.Call("setInterval", tick, 2)
	fmt.Println(<-done)

	// Go waits with nothing to run and no timer: only a JavaScript event can
	// wake it. A setTimeout with a string runs harnessFinish from the page.
	g.Set("harnessFinish", js.FuncOf(func(this js.Value, args []js.Value) any {
		go func() { done <- "woken by " + args[0].String() }()
		return nil
	}))
	g.Call("setTimeout", "harnessFinish('the page')", 30)
	fmt.Println(<-done)
}
