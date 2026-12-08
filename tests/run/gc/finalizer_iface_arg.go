package main

import (
	"fmt"
	"runtime"
	"strconv"
	"time"
)

type T struct{ n int }

func (t *T) String() string { return "T" + strconv.Itoa(t.n) }

var done = make(chan string, 16)

//go:noinline
func mk() {
	for i := 0; i < 16; i++ {
		t := &T{n: 7}
		runtime.SetFinalizer(t, func(s fmt.Stringer) { done <- s.String() })
	}
}

// A finalizer whose parameter is a non-empty interface gets its argument
// converted to that interface (an itab), not passed as an empty interface.
func main() {
	mk()
	runtime.GC()
	select {
	case s := <-done:
		fmt.Println(s)
	case <-time.After(3 * time.Second):
		fmt.Println("no finalizer ran")
	}
}
