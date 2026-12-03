// //go:wasmexport on a method: gc reports it before any type check.
package main

type T int32

func main() {}

//go:wasmexport m
func (T) m() {}
