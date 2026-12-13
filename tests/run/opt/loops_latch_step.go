package main

import "fmt"

// Loops whose latch steps by a constant greater than one (jj += 64, i += 3):
// rule V versions them with a derived latch count (-loops-bcv-latch) under
// MARMOT_LOOPS_VERSION=1. n - s is an exact multiple of the step and not,
// the loop runs once, not at all, and up to a bounds panic.

//go:noinline
func blocks(p []float32, n int) int {
	k := 0
	for jj := 0; jj < n; jj += 64 {
		p[jj] += 1
		k++
	}
	return k
}

//go:noinline
func steps(p []int, s, n int) int {
	sum := 0
	for i := s; i < n; i += 3 {
		p[i] += i
		sum += p[i]
	}
	return sum
}

func main() {
	p := make([]float32, 300)
	for _, n := range []int{0, 1, 63, 64, 65, 128, 130, 256, 300} {
		fmt.Println("blocks", n, blocks(p, n))
	}
	fmt.Println(p[0], p[64], p[128], p[256])
	q := make([]int, 100)
	for _, sn := range [][2]int{{0, 0}, {0, 1}, {0, 3}, {0, 99}, {1, 100}, {2, 98}, {5, 6}, {7, 7}, {9, 3}, {3, 100}} {
		fmt.Println("steps", sn[0], sn[1], steps(q, sn[0], sn[1]))
	}
	defer func() { fmt.Println("recovered:", recover()) }()
	fmt.Println(steps(q, 90, 103))
}
