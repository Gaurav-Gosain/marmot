//go:build js

// callbackidle: a js.FuncOf function that a timer calls from an idle Go,
// and that waits for something only a later event could bring. gc stops
// with a deadlock, and marmot does the same.
package main

import (
	"fmt"
	"syscall/js"
)

func main() {
	block := js.FuncOf(func(_ js.Value, _ []js.Value) any {
		fmt.Println("called")
		<-make(chan int)
		return nil
	})
	js.Global().Call("setTimeout", block, 0)
	fmt.Println("main waits")
	select {}
}
