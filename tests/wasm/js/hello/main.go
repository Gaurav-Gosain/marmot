//go:build js

// hello: standard output and error, the arguments and environment that the
// page sets on the Go object (go.argv, go.env), and exit code 0 when main
// returns.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Println("hello from", "js")
	fmt.Fprintln(os.Stderr, "to stderr")
	fmt.Print("one line ")
	fmt.Print("in two writes\n")
	fmt.Printf("args %q\n", os.Args[1:])
	fmt.Println("HARNESS", os.Getenv("HARNESS"))
	v, ok := os.LookupEnv("EMPTY")
	fmt.Println("EMPTY", ok, len(v))
	_, ok = os.LookupEnv("UNSET")
	fmt.Println("UNSET", ok)
	fmt.Println("unicode héllo, 世界")
}
