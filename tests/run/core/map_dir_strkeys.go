package main

// String keys across many table splits (MARMOT_MAPDIR=1): insert, look up,
// delete every third key, insert again, and check len, lookups and the
// sum over a range.

import (
	"fmt"
	"strconv"
)

func main() {
	const n = 200000
	m := map[string]int{}
	for i := 0; i < n; i++ {
		m["k"+strconv.Itoa(i)] = i
	}
	bad := 0
	for i := 0; i < n; i++ {
		if v, ok := m["k"+strconv.Itoa(i)]; !ok || v != i {
			bad++
		}
	}
	for i := 0; i < n; i += 3 {
		delete(m, "k"+strconv.Itoa(i))
	}
	for i := n; i < n+n/2; i++ {
		m["k"+strconv.Itoa(i)] = i
	}
	sum := 0
	for _, v := range m {
		sum += v
	}
	want := 0
	for i := 0; i < n+n/2; i++ {
		if i >= n || i%3 != 0 {
			want += i
		}
	}
	_, gone := m["k0"]
	fmt.Println("bad lookups:", bad, "len:", len(m), "sum right:", sum == want, "deleted found:", gone)
}
