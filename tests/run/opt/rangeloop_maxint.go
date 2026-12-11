package main

import (
	"fmt"
	"math"
)

// The loop counter enters at math.MaxInt, so i = p + 1 wraps to math.MinInt on the first
// iteration. i >= len(s) is false for a negative i, and s[i] must panic.
//
//go:noinline
func walk(s []int) int {
	t := 0
	p := math.MaxInt
	for {
		i := p + 1
		if i >= len(s) {
			break
		}
		t += s[i]
		if t != 0 {
			break
		}
		p = i
	}
	return t
}

//go:noinline
func walkPost(s []int, stop int) int {
	t := 0
	for p := math.MaxInt; ; p++ {
		i := p + 1
		if i >= len(s) {
			break
		}
		t += s[i]
		if t >= stop {
			break
		}
	}
	return t
}

// The inner counter p enters at the outer index i before the outer test i < n. The outer
// counter q starts at math.MaxInt - 1 (in range), so i = math.MaxInt, and the inner
// j = p + 1 wraps to math.MinInt on the first iteration. s[j] must panic.
//
//go:noinline
func nested(s []int, n int) int {
	t := 0
	q := math.MaxInt - 1
	for {
		i := q + 1
		p := i
		for {
			j := p + 1
			if j >= len(s) {
				break
			}
			t += s[j]
			p = j
		}
		if i >= n {
			return t
		}
		q = i
	}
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
	s := []int{7, 8, 9}
	try(func() int { return walk(s) })
	try(func() int { return walkPost(s, 1) })
	try(func() int { return nested(s, math.MaxInt) })
}
