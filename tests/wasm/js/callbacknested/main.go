//go:build js

// callbacknested: a js.FuncOf function that JavaScript calls during a call
// from Go, and that waits for something only a later event could bring.
// gc stops with a deadlock. marmot stops the same way, with a hint.
package main

import (
	"fmt"
	"syscall/js"
)

func main() {
	block := js.FuncOf(func(_ js.Value, _ []js.Value) any {
		<-make(chan int)
		return nil
	})
	fmt.Println("before")
	block.Invoke()
	fmt.Println("not reached")
}
