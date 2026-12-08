package main

import (
	"fmt"
	"runtime"
)

// A panic raised by a deferred call while Goexit runs, and recovered by an
// earlier defer, must not resume the function: the Goexit still ends the
// goroutine.
func f() int {
	defer func() { recover() }()
	defer func() { panic("boom") }()
	runtime.Goexit()
	return 1
}

func main() {
	done := make(chan bool)
	resumed := false
	go func() {
		defer close(done)
		f()
		resumed = true
	}()
	<-done
	fmt.Println("resumed after Goexit:", resumed)
}
