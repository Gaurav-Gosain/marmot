// A seeded fuzz of map iteration mixed with delete and insert. It checks the
// order-independent guarantees of the Go spec for each round:
//   - a produced entry has the value stored for its key (never a stale or zero value);
//   - an entry deleted before it was reached is not produced;
//   - no key is produced twice;
//   - an entry present at the start and never deleted is produced exactly once.
// It prints only the violation counts, so the output does not depend on the
// iteration order.
package main

import (
	"fmt"
	"math/rand/v2"
)

type big struct {
	id  int
	pad [20]int
}

func round[K comparable, V any](r *rand.Rand, n int, key func(int) K, val func(int) V, id func(V) int, zero func(V) bool) (bad [4]int) {
	m := map[K]V{}
	for i := range n {
		m[key(i)] = val(i)
	}
	start := map[K]bool{}
	for k := range m {
		start[k] = true
	}
	deleted := map[K]bool{}
	seen := map[K]int{}
	next := n
	for k, v := range m {
		if zero(v) || key(id(v)) != k {
			bad[0]++
		}
		if deleted[k] {
			bad[1]++
		}
		seen[k]++
		if seen[k] == 2 {
			bad[2]++
		}
		for range r.IntN(4) {
			switch r.IntN(3) {
			case 0, 1:
				d := key(r.IntN(next))
				if _, ok := m[d]; ok {
					delete(m, d)
					deleted[d] = true
				}
			case 2:
				if next < 4*n {
					m[key(next)] = val(next)
					next++
				}
			}
		}
		if r.IntN(50) == 0 {
			// Delete the current key, which was already produced.
			delete(m, k)
			deleted[k] = true
		}
	}
	for k := range start {
		if !deleted[k] && seen[k] != 1 {
			bad[3]++
		}
	}
	return
}

func main() {
	r := rand.New(rand.NewPCG(1, 2))
	ik := func(i int) int { return i*2654435761%1000003 + 1 }
	sk := func(i int) string { return fmt.Sprintf("key-%d", i) }
	var tot [4]int
	for _, n := range []int{1, 7, 8, 9, 64, 100, 513, 2000, 9000} {
		for rep := range 6 {
			var b [4]int
			switch rep % 3 {
			case 0:
				b = round(r, n, ik, func(i int) *big { return &big{id: i} }, func(v *big) int { return v.id }, func(v *big) bool { return v == nil })
			case 1:
				b = round(r, n, sk, func(i int) big { return big{id: i} }, func(v big) int { return v.id }, func(v big) bool { return v.id == 0 && v.pad[0] == 0 && false })
			case 2:
				b = round(r, n, ik, func(i int) int { return i + 1 }, func(v int) int { return v - 1 }, func(v int) bool { return v == 0 })
			}
			for i := range b {
				tot[i] += b[i]
			}
		}
		fmt.Printf("n=%d: wrong value %d, deleted produced %d, twice %d, missing %d\n", n, tot[0], tot[1], tot[2], tot[3])
		tot = [4]int{}
	}
}
