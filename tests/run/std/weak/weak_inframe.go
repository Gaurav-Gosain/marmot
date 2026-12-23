// gc's weak TestPointer, TestPointerEquality and TestPointerFinalizer drop
// the last use of an object in the frame that calls runtime.GC(), and expect
// the collection to free it. gc's stack maps know the pointer is dead.
// marmot scans goroutine stacks conservatively, so the dead pointer, still
// in a register or a frame slot, keeps the object alive: the weak pointer
// stays set and the finalizer does not run (TestPointerFinalizer then waits
// forever). Known until Go frames are scanned from precise stack maps.
package main

import (
	"fmt"
	"runtime"
	"time"
	"weak"
)

type T struct {
	t    *T
	a, b int
}

//go:noinline
func pointer() bool {
	bt := new(T)
	wt := weak.Make(bt)
	if wt.Value() != bt {
		return false
	}
	runtime.GC()
	if wt.Value() != bt {
		return false
	}
	runtime.GC()
	return wt.Value() == nil
}

//go:noinline
func finalizer() bool {
	bt := new(T)
	wt := weak.Make(bt)
	done := make(chan struct{}, 1)
	runtime.SetFinalizer(bt, func(*T) { done <- struct{}{} })
	runtime.GC()
	if wt.Value() == nil {
		return false
	}
	runtime.KeepAlive(bt)
	runtime.GC()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		return false
	}
	return wt.Value() == nil
}

func main() {
	fmt.Println("weak pointer nil after the last use and a GC:", pointer())
	fmt.Println("finalizer ran and weak pointer nil:", finalizer())
}
