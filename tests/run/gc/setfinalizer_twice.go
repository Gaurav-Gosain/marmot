package main

import "runtime"

type T struct{ n [4]int }

// gc: "fatal error: runtime.SetFinalizer: finalizer already set".
func main() {
	p := &T{}
	runtime.SetFinalizer(p, func(*T) {})
	runtime.SetFinalizer(p, func(*T) {})
	println("set twice")
	runtime.KeepAlive(p)
}
