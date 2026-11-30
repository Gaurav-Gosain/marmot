// A range over a map that deletes and inserts entries while it runs (bbolt
// Bucket.rebalance): a deleted entry must not be produced, and no key twice.
package main

import "fmt"

type node struct{ id int }

func main() {
	for _, n := range []int{8, 100, 1000, 5000} {
		for _, insert := range []bool{false, true} {
			m := map[int]*node{}
			for i := 0; i < n; i++ {
				m[i] = &node{i}
			}
			seen := map[int]bool{}
			deleted := map[int]bool{}
			nilv, gone, twice, wrong := 0, 0, 0, 0
			next := n
			for k, v := range m {
				if v == nil {
					nilv++
				} else if v.id != k {
					wrong++
				}
				if deleted[k] {
					gone++
				}
				if seen[k] {
					twice++
				}
				seen[k] = true
				for _, d := range []int{(k*7 + 3) % n, k + 1, n - 1 - k} {
					if _, ok := m[d]; ok && d != k {
						delete(m, d)
						deleted[d] = true
					}
				}
				if insert && next < 3*n {
					m[next] = &node{next}
					next++
				}
			}
			fmt.Printf("n=%d insert=%v: nil %d, deleted produced %d, twice %d, wrong %d\n", n, insert, nilv, gone, twice, wrong)
		}
	}
}
