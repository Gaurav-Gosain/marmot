//go:build js

// exit: os.Exit hands its code to go.exit, and deferred calls do not run.
package main

import (
	"fmt"
	"os"
)

func main() {
	defer fmt.Println("deferred: must not print")
	fmt.Println("before exit")
	os.Exit(3)
}
