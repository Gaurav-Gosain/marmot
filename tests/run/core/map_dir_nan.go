package main

// NaN keys across table splits (MARMOT_MAPDIR=1): each insert adds an
// entry, lookups and deletes never find one, a range produces each, and
// clear removes them.

import (
	"fmt"
	"math"
)

func main() {
	m := map[float64]int{}
	nan := math.NaN()
	for i := 0; i < 3000; i++ {
		m[nan] = i
		m[float64(i)] = i
	}
	_, found := m[nan]
	delete(m, nan)
	nans, nums := 0, 0
	for k := range m {
		if k != k {
			nans++
		} else {
			nums++
		}
	}
	fmt.Println("len:", len(m), "nan found:", found, "nans:", nans, "nums:", nums)
	clear(m)
	fmt.Println("after clear:", len(m))
}
