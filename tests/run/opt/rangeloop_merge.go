package main

import (
	"fmt"
	"math"
)

// collect passes the count n back through a merge as n or n + 1, and n + 1 is computed
// where n < len(pc) holds, as in runtime.callers. n stays nonnegative, so the bounds
// check on pc[n] can go.
//
//go:noinline
func collect(src, pc []int, skip int) int {
	n := 0
	for i := 0; i < len(src) && n < len(pc); i++ {
		if skip > 0 {
			skip--
		} else {
			pc[n] = src[i]
			n++
		}
	}
	return n
}

// wrapCount has the same merge, but n + 1 is computed with no bound on n, and n starts at
// math.MaxInt. n wraps to math.MinInt, n < len(pc) holds, and pc[n] must panic.
//
//go:noinline
func wrapCount(src, pc []int) int {
	n := math.MaxInt
	t := 0
	for i := 0; i < len(src); i++ {
		if src[i] > 0 {
			n++
		}
		if n < len(pc) {
			t += pc[n]
		}
	}
	return t
}

func try(f func() int) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println("recovered:", r)
		}
	}()
	fmt.Println("value:", f())
}

func main() {
	src := []int{1, 2, 3, 4, 5}
	pc := make([]int, 3)
	n := collect(src, pc, 1)
	fmt.Println("collect:", n, pc)
	try(func() int { return wrapCount(src, []int{7, 8, 9}) })
}
