//go:build js

// panic: an unrecovered panic prints its value and ends the program with
// exit code 2.
package main

import (
	"errors"
	"fmt"
)

func main() {
	fmt.Println("start")
	func() {
		defer func() { fmt.Println("recovered:", recover()) }()
		var m map[string]int
		m["x"] = 1
	}()
	panic(errors.New("boom"))
}
