// A range over a big array copies the array (the spec evaluates the range
// expression once), but a copy that nothing reads or writes is not needed.
// marmot copied a 512 KiB global array to the heap on every call for both
// "for i := range a" (which reads only the constant length) and
// "for _, x := range a" (whose body cannot write a). gc copies nothing for
// the first and copies to the stack for the second. The loops here must
// allocate nothing. A body that writes the array still sees the copy.
package main

import (
	"fmt"
	"math"
	"testing"
)

const n = 1 << 16

var a [n]float64

type grid struct {
	rows [16][1024]int64
	tag  string
}

var g grid

//go:noinline
func indexOnly() (s float64) {
	for i := range a {
		s += a[i]
	}
	return
}

//go:noinline
func values() (s float64) {
	for _, x := range a {
		s += math.Floor(x)
	}
	return
}

//go:noinline
func nested() (s int64) {
	for _, r := range g.rows {
		for _, x := range r {
			s += x
		}
	}
	return
}

//go:noinline
func writes() (s float64) {
	for i, x := range a {
		if i+1 < n {
			a[i+1] = -1
		}
		s += x
	}
	return
}

func main() {
	for i := range a {
		a[i] = float64(i%97) * 0.5
	}
	for r := range g.rows {
		for c := range g.rows[r] {
			g.rows[r][c] = int64(r*1024 + c)
		}
	}
	fmt.Println(indexOnly(), values(), nested())
	fmt.Println("allocs indexOnly:", testing.AllocsPerRun(10, func() { indexOnly() }))
	fmt.Println("allocs values:", testing.AllocsPerRun(10, func() { values() }))
	fmt.Println("allocs nested:", testing.AllocsPerRun(10, func() { nested() }))
	fmt.Println("writes sees the copy:", writes() == origSum(), a[1] == -1)
}

// origSum is the sum of the values main stored before writes ran.
func origSum() (s float64) {
	for i := 0; i < n; i++ {
		s += float64(i%97) * 0.5
	}
	return
}
