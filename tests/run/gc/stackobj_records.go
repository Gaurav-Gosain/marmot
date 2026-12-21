// Heap objects that only a defer or a panic record reaches stay alive across
// collections. A deferred closure that stays in its frame is a stack object;
// the defer record points at it, and the frame does not use it again. With
// LLVM stack maps (MARMOT_STACKMAPS_LLVM=1) the frame scan scans such an
// object only when a word it keeps points into it, so it scans every stack
// object of a goroutine that has a defer or a panic record.
package main

import (
	"fmt"
	"runtime"
)

var sink [][]byte

func churn() {
	runtime.GC()
	for i := 0; i < 64; i++ {
		sink = append(sink, make([]byte, 4096))
	}
	sink = sink[:0]
	runtime.GC()
}

func filled(k int) *[256]int {
	p := new([256]int)
	for i := range p {
		p[i] = i + k
	}
	return p
}

func intact(p *[256]int, k int) bool {
	for i, v := range p {
		if v != i+k {
			return false
		}
	}
	return true
}

//go:noinline
func deferred() (ok bool) {
	p := filled(1)
	defer func() { ok = intact(p, 1) }()
	churn()
	return false
}

//go:noinline
func panicked() (ok bool) {
	defer func() {
		churn()
		r := recover()
		ok = intact(r.(*[256]int), 2)
	}()
	panic(filled(2))
}

func main() {
	fmt.Println("defer record:", deferred())
	fmt.Println("panic record:", panicked())
}
