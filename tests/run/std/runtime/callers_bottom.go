// The frames of runtime.Callers below main.main: gc has runtime.main and
// runtime.goexit (zap's tests look for a frame in src/runtime).
package main

import (
	"fmt"
	"runtime"
)

//go:noinline
func frames() {
	pcs := make([]uintptr, 16)
	n := runtime.Callers(1, pcs)
	fs := runtime.CallersFrames(pcs[:n])
	for {
		f, more := fs.Next()
		fmt.Println(f.Function)
		if !more {
			break
		}
	}
}

func main() {
	frames()
}
