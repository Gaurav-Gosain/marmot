// append(s, make([]T, n)...) with a length that make accepts but the
// result cannot hold: gc extends s in place and panics in growslice.
// Needs MARMOT_APPENDMAKE (on by default).
package main

import (
	"fmt"
	"math"
)

//go:noinline
func extend[T any](s []T, n int) []T { return append(s, make([]T, n)...) }

func try(name string, f func()) {
	defer func() { fmt.Println(name, "recovered:", recover()) }()
	f()
}

func main() {
	try("too big", func() { _ = extend([]int64{1}, math.MaxInt/4) })
	try("overflow", func() { _ = extend([]byte{1, 2}, math.MaxInt) })
}
