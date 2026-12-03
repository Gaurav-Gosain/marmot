// Finalizers of objects that a runtime.GC() found dead have run when a
// second runtime.GC() returns, as in gc (its caller parks during the mark
// and the finalizer goroutine runs meanwhile). Test suites rely on this:
// they call GC() twice and then check that finalizers released resources.
// Before, marmot returned from both collections without running the
// finalizer goroutine (0 of 2 had run).
package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sync/atomic"
)

type state struct{ buf []byte }

var n atomic.Int32

const N = 20

//go:noinline
func scope() {
	for i := 0; i < N; i++ {
		s := &state{buf: make([]byte, 64)}
		runtime.SetFinalizer(s, func(*state) { n.Add(1) })
	}
}

func run() {
	func() {
		s := &state{buf: make([]byte, 64)}
		runtime.SetFinalizer(s, func(*state) { n.Add(1) })
	}()
	scope()
	runtime.GC()
	runtime.GC()
	fmt.Println("finalizers run after GC(); GC():", n.Load(), "of", N+1)
}

func main() {
	if os.Getenv("FIN_CHILD") == "1" {
		run()
		return
	}
	run()
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "FIN_CHILD=1", "GOMAXPROCS=1")
	out, err := cmd.CombinedOutput()
	fmt.Printf("GOMAXPROCS=1: %s", out)
	if err != nil {
		fmt.Println(err)
	}
}
