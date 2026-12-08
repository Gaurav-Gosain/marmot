package main

import (
	"fmt"
	"runtime"
	"sync/atomic"
	"time"
)

type node struct {
	next *node
	pad  [48]byte
}

type res struct{ n int }

var cyc, resC atomic.Int32
var saved atomic.Pointer[res]

//go:noinline
func mk() {
	for i := 0; i < 32; i++ {
		a := &node{}
		b := &node{next: a}
		a.next = b
		runtime.AddCleanup(a, func(int) { cyc.Add(1) }, 0)
	}
	r := &res{1}
	runtime.AddCleanup(r, func(int) { resC.Add(1) }, 0)
	runtime.SetFinalizer(r, func(r *res) { saved.Store(r) })
}

// AddCleanup runs for objects in a cycle, and a cleanup does not run while
// a finalizer has made its object reachable again.
func main() {
	mk()
	for i := 0; i < 50 && (cyc.Load() == 0 || saved.Load() == nil); i++ {
		runtime.GC()
		time.Sleep(10 * time.Millisecond)
	}
	fmt.Println("cycle cleanups ran:", cyc.Load() > 0)
	fmt.Println("revived object cleaned:", saved.Load() != nil && resC.Load() != 0)
}
