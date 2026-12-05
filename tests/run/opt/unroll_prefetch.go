// Loops under //marmot:unroll (range over int, three-clause, condition
// only, nested, trip counts that the count does not divide) and
// cpu.Prefetch calls (addresses past the end of a slice, address 0)
// compute what gc computes.
package main

import (
	"fmt"
	"unsafe"

	"github.com/Gaurav-Gosain/marmot/cpu"
)

func weighted(x []int) (s int) {
	base := uintptr(unsafe.Pointer(unsafe.SliceData(x)))
	//marmot:unroll 4
	for i := range x {
		cpu.Prefetch(base+uintptr(i+64)*8, cpu.Read, 3)
		s += x[i] * (i + 1)
	}
	return
}

func threeClause(x []int) (s int) {
	//marmot:unroll 3
	for i := 1; i < len(x); i += 2 {
		s = s*31 + x[i]
	}
	return
}

func condOnly(x []int) (s int) {
	//marmot:unroll 8
	for len(x) > 0 {
		s ^= x[0] << (len(x) % 7)
		x = x[1:]
	}
	return
}

func nested(a [][]int) (s int) {
	//marmot:unroll 2
	for r, row := range a {
		//marmot:unroll 1
		for j := 0; j < len(row); j++ {
			cpu.Prefetch(uintptr(unsafe.Pointer(&row[j]))+256, cpu.Write, 1)
			s += (r + 1) * row[j]
		}
	}
	return
}

func main() {
	cpu.Prefetch(0, cpu.Read, 0)
	for n := range 14 {
		x := make([]int, n)
		for i := range x {
			x[i] = i*i - 3*i + 7
		}
		a := make([][]int, n%5)
		for r := range a {
			a[r] = x[:n-r%(n+1)]
		}
		fmt.Println(n, weighted(x), threeClause(x), condOnly(x), nested(a))
	}
}
