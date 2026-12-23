// Weak pointers go nil when a collection finds their object unreachable.
// Each object here is made and dropped in a frame that has returned before
// runtime.GC(), so no dead pointer to it stays on the stack of the caller:
// the weak pointers must be nil after one collection, at every level.
// weak_inframe covers objects whose last use is in the calling frame
// (gc's TestPointer), which marmot's conservative stack scan keeps alive.
package main

import (
	"fmt"
	"runtime"
	"weak"
)

type T struct {
	t    *T
	a, b int
}

//go:noinline
func one() weak.Pointer[T] {
	return weak.Make(new(T))
}

//go:noinline
func many(n int) ([]weak.Pointer[T], []weak.Pointer[int]) {
	wt := make([]weak.Pointer[T], n)
	wo := make([]weak.Pointer[int], n)
	for i := range wt {
		t := new(T)
		wt[i] = weak.Make(t)
		wo[i] = weak.Make(&t.a)
	}
	return wt, wo
}

//go:noinline
func clobber() int {
	// Calls with a deep frame overwrite the stack area the frames above used.
	var buf [256]int
	for i := range buf {
		buf[i] = i
	}
	return buf[17]
}

func main() {
	w := one()
	clobber()
	runtime.GC()
	fmt.Println("one object:", w.Value() == nil)

	wt, wo := many(10)
	clobber()
	runtime.GC()
	nils := 0
	for i := range wt {
		if wt[i].Value() == nil && wo[i].Value() == nil {
			nils++
		}
	}
	fmt.Println("ten objects and their fields:", nils, "of", len(wt), "nil")
	distinct := true
	for i := 1; i < len(wt); i++ {
		if wt[i] == wt[i-1] {
			distinct = false
		}
	}
	fmt.Println("weak pointers stay distinct:", distinct)
}
