package main

import "fmt"

// A closure called with itself as its argument: the callee keeps the argument in a global,
// so the closure object outlives mk and must not live in mk's frame.

type F func(F)

var keep F

//go:noinline
func mk(k int) {
	n := k
	h := F(func(x F) {
		if x != nil {
			keep = x
		}
		n++
		fmt.Println("n", n)
	})
	h(h)
}

//go:noinline
func scribble(d int) int {
	var buf [64]int
	for i := range buf {
		buf[i] = d * i
	}
	if d > 0 {
		return scribble(d-1) + buf[d%64]
	}
	return buf[3]
}

func main() {
	mk(40)
	fmt.Println("s", scribble(20))
	keep(nil)
	keep(nil)
}
