// Directory maps (MARMOT_MAPDIR=1) reuse or free a retired table array
// only while no range loop over the map is running. Range loops that end,
// break, nest and insert while an outer loop runs must all see every entry
// exactly once and never an entry from a reused array.
package main

import "fmt"

func check(m map[int]int, n int) string {
	seen := make([]bool, n)
	bad := 0
	for k, v := range m {
		if k < 0 || k >= n || seen[k] || v != k*3 {
			bad++
			continue
		}
		seen[k] = true
	}
	missing := 0
	for _, s := range seen {
		if !s {
			missing++
		}
	}
	return fmt.Sprint("bad ", bad, " missing ", missing)
}

func main() {
	const n = 200000
	// A range that ends, then growth: the map may reuse arrays again.
	m := map[int]int{}
	for i := 0; i < n/8; i++ {
		m[i] = i * 3
	}
	c := 0
	for range m {
		c++
	}
	for i := n / 8; i < n; i++ {
		m[i] = i * 3
	}
	fmt.Println("ended then grown:", c, len(m), check(m, n))

	// A range that breaks: the map keeps its retired arrays.
	b := map[int]int{}
	for i := 0; i < n/8; i++ {
		b[i] = i * 3
	}
	for range b {
		break
	}
	for i := n / 8; i < n; i++ {
		b[i] = i * 3
	}
	fmt.Println("broken then grown:", len(b), check(b, n))

	// An inner range ends while an outer one runs, and the outer body
	// grows the map: the outer iterator still walks retired tables.
	o := map[int]int{}
	for i := 0; i < 1000; i++ {
		o[i] = i * 3
	}
	outer, wrong, inner := 0, 0, 0
	next := 1000
	for k, v := range o {
		if k < 1000 {
			outer++
			if v != k*3 {
				wrong++
			}
		}
		if outer == 10 {
			for range o {
				inner++
			}
			for ; next < n; next++ {
				o[next] = next * 3
			}
		}
	}
	fmt.Println("nested:", outer, wrong, inner > 0, len(o), check(o, n))
}
