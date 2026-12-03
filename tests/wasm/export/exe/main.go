// A wasip1 program with _start whose main calls an import, from which
// the host calls back into an export (host.mjs exe).
package main

import "fmt"

//go:wasmimport host callback
func callback(x int32) int32

var in, out = make(chan int32), make(chan int32)

//go:wasmexport twice
func twice(x int32) int32 {
	fmt.Println("twice", x)
	in <- x // a switch to the worker inside the call from the host
	return <-out
}

func main() {
	fmt.Println("main start")
	go func() {
		for v := range in {
			out <- 2 * v
		}
	}()
	fmt.Println("callback", callback(21))
	fmt.Println("main end")
}
