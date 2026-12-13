// Rule V's min/max bound (MARMOT_LOOPS_VERSION=1 with -loops-bcv-minmax): the
// inner loop of a blocked loop runs to min(jj+B, n), a count that changes with
// jj. The blocked loop is versioned on min(64*blocks - 1, n - 1) < len. The
// results must not change, and a short slice must panic at the same index as
// the unversioned loop: the slow copy runs when the guard fails.
package main

import "fmt"

func blk(c []int, n, B int) {
	for jj := 0; jj < n; jj += B {
		e := min(jj+B, n)
		for j := jj; j < e; j++ {
			c[j] += j
		}
	}
}

// The inner loop steps down from the end of the block.
func blkDown(c []int, n, B int) {
	for jj := 0; jj < n; jj += B {
		e := min(jj+B, n)
		for j := e - 1; j >= jj; j-- {
			c[j] += 2 * j
		}
	}
}

// With m < n the blocks past m are empty: the guard fails and the slow copy runs.
func blkShort(c []int, n, m, B int) {
	for jj := 0; jj < n; jj += B {
		e := min(jj+B, m)
		for j := jj; j < e; j++ {
			c[j]++
		}
	}
}

func run(name string, f func()) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println(name, "panic:", r)
		}
	}()
	f()
}

func sum(c []int) int {
	s := 0
	for i, v := range c {
		s += (i + 1) * v
	}
	return s
}

func main() {
	for _, B := range []int{64, 3} {
		for _, n := range []int{1, 63, 64, 65, 127, 128, 200} {
			for _, l := range []int{n, n - 1} {
				c := make([]int, l)
				what := fmt.Sprint("B=", B, " n=", n, " len=", l)
				run("blk "+what, func() { blk(c, n, B) })
				run("blkDown "+what, func() { blkDown(c, n, B) })
				run("blkShort "+what, func() { blkShort(c, n, n/2, B) })
				fmt.Println(what, sum(c))
			}
		}
	}
}
