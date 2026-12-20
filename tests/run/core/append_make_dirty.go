// append(s, make([]T, n)...) extends s by n zero elements without the temporary slice (codegen
// memory.go appendZeros, MARMOT_APPENDMAKE). The spare capacity of s holds old values here, so
// the new elements must be zeroed in place, and growth must keep the old elements. A negative n
// and an n too large to allocate must panic as the make would.
package main

import "fmt"

type P struct {
	p *int
	x int
}

var neg = -1
var huge = 1 << 62

//go:noinline
func dirtyInts(k, n int) []int {
	buf := make([]int, 16)
	for i := range buf {
		buf[i] = 100 + i
	}
	s := buf[:k]
	s = append(s, make([]int, n)...)
	return s
}

//go:noinline
func dirtyPtrs(k, n int) []P {
	buf := make([]P, 8)
	v := 7
	for i := range buf {
		buf[i] = P{&v, i + 1}
	}
	s := buf[:k]
	s = append(s, make([]P, n)...)
	return s
}

//go:noinline
func dirtyArr(k, n int) [][3]byte {
	buf := make([][3]byte, 8)
	for i := range buf {
		buf[i] = [3]byte{'a', byte('a' + i), 'z'}
	}
	s := buf[:k]
	s = append(s, make([][3]byte, n)...)
	return s
}

func try(f func()) (msg string) {
	defer func() {
		if r := recover(); r != nil {
			msg = fmt.Sprint(r)
		}
	}()
	f()
	return "no panic"
}

func main() {
	fmt.Println(dirtyInts(4, 5))
	fmt.Println(dirtyInts(4, 0))
	s := dirtyInts(10, 20)
	fmt.Println(len(s), s[:12], s[29])
	for _, p := range dirtyPtrs(2, 3) {
		fmt.Println(p.p == nil, p.x)
	}
	for _, a := range dirtyArr(1, 3) {
		fmt.Printf("%q ", a[:])
	}
	fmt.Println()
	fmt.Println(try(func() { _ = dirtyInts(4, neg) }))
	fmt.Println(try(func() { _ = dirtyInts(4, huge) }))
	fmt.Println(try(func() { _ = dirtyPtrs(2, neg) }))
	fmt.Println(try(func() { _ = dirtyPtrs(2, huge) }))
}
