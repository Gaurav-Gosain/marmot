// Package variables that nothing reads hold objects with finalizers: a
// pointer, a map value, an interface, a slice element, one result of a call
// with two results and a pointer that main stores. The variables keep the
// objects reachable, so no finalizer runs. Dead initializer removal may skip
// a store only together with the call that makes the object (gc prints only
// "done").
package main

import (
	"fmt"
	"runtime"
	"time"
)

type res struct{ buf [64]byte }

//go:noinline
func open(name string) *res {
	r := &res{}
	runtime.SetFinalizer(r, func(*res) { fmt.Println("finalizer ran:", name) })
	return r
}

var held = open("pointer")

var heldMap = map[string]*res{"a": open("map value")}

var heldIface any = open("interface")

var heldSlice = []*res{open("slice element")}

//go:noinline
func openPair(name string) (*res, error) { return open(name), nil }

var heldPair, heldErr = openPair("pair result")

var heldMain *res

func main() {
	heldMain = open("stored by main")
	for i := 0; i < 5; i++ {
		runtime.GC()
		time.Sleep(10 * time.Millisecond)
	}
	fmt.Println("done")
}
