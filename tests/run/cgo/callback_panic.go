// A Go panic in a cgo callback, recovered by Go code above the C frames
// (go-sqlite3's pattern): the recovery jumps over the C frames, and the
// callback's bracket must be undone. Before, the goroutine stayed locked to
// its thread as if still in the callback, and its exit threw "goroutine
// exited during a cgo callback". Covers a direct call, a call through a C
// function pointer, a panic recovered between two nested callbacks, a
// recover inside the callback itself, a panic 100 callbacks deep, goroutines that exit afterwards, and
// many rounds (state that leaks would pile up).
package main

/*
extern int goBoom(int);
extern int goNested(int);
extern int goSelf(int);
extern int goDeepBoom(int);
typedef int (*cb)(int);
static int callIt(cb f, int a) { return f(a) + 1; }
static int callBoom(int a) { return goBoom(a) + 1; }
static int callNested(int a) { return goNested(a) + 1; }
static int callSelf(int a) { return goSelf(a) + 1; }
static int deepBoom(int n) { return goDeepBoom(n) + 1; }
*/
import "C"

import (
	"fmt"
	"sync"
)

//export goBoom
func goBoom(a C.int) C.int {
	if a > 0 {
		panic("boom")
	}
	return a
}

// goNested makes a C call that calls back into goBoom, and recovers the
// panic between the two callbacks: the outer one goes on normally.
//
//export goNested
func goNested(a C.int) (r C.int) {
	defer func() {
		if recover() != nil {
			r = 100
		}
	}()
	return C.callBoom(a)
}

// goSelf recovers its own panic: nothing is unwound.
//
//export goSelf
func goSelf(a C.int) (r C.int) {
	defer func() {
		if recover() != nil {
			r = 7
		}
	}()
	panic("self")
}

// goDeepBoom nests n callbacks through C, then panics at the bottom.
//
//export goDeepBoom
func goDeepBoom(n C.int) C.int {
	if n == 0 {
		panic("deep")
	}
	return C.deepBoom(n - 1)
}

func try(f func() C.int) (res string) {
	defer func() {
		if v := recover(); v != nil {
			res = fmt.Sprint("recovered ", v)
		}
	}()
	return fmt.Sprint("returned ", f())
}

func main() {
	fmt.Println("direct:", try(func() C.int { return C.callBoom(1) }))
	fmt.Println("pointer:", try(func() C.int { return C.callIt((C.cb)(C.goBoom), 1) }))
	fmt.Println("nested:", try(func() C.int { return C.callNested(1) }))
	fmt.Println("self:", try(func() C.int { return C.callSelf(1) }))
	fmt.Println("deep:", try(func() C.int { return C.deepBoom(100) }))
	fmt.Println("normal callback after:", C.callBoom(0))

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 1000; j++ {
				try(func() C.int { return C.callBoom(1) })
				try(func() C.int { return C.callNested(1) })
				C.callBoom(0)
			}
		}()
	}
	wg.Wait()
	fmt.Println("goroutines exited normally")
}
