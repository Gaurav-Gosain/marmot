package main

// A range over a large map while the body deletes, updates and inserts
// keys, so tables grow and split during the iteration (MARMOT_MAPDIR=1:
// lib/src/runtime/map_dir.go). The Go spec: an entry present at the start
// and not deleted is produced exactly once; an entry deleted before it is
// reached is not produced; an element read is the current one. Entries
// added during the range may or may not be produced, at most once each.

import "fmt"

func main() {
	const n = 20000
	m := make(map[int]int)
	for i := 0; i < n; i++ {
		m[i] = i
	}
	seen := map[int]int{}
	deleted := make([]bool, n)
	updated := make([]bool, n)
	dups, resurrected, stale, steps := 0, 0, 0, 0
	next := n
	for k, v := range m {
		seen[k]++
		if seen[k] > 1 {
			dups++
		}
		if k < n {
			if deleted[k] {
				resurrected++
			}
			want := k
			if updated[k] {
				want = -k
			}
			if v != want {
				stale++
			}
		}
		steps++
		j := (k*7919 + 13) % n
		if j >= 0 && seen[j] == 0 && !deleted[j] {
			if steps%2 == 0 {
				delete(m, j)
				deleted[j] = true
			} else {
				m[j] = -j
				updated[j] = true
			}
		}
		if next < 3*n {
			m[next] = next
			next++
		}
	}
	missing := 0
	for i := 0; i < n; i++ {
		if !deleted[i] && seen[i] != 1 {
			missing++
		}
	}
	fmt.Println("dups:", dups, "resurrected:", resurrected, "stale:", stale, "missing:", missing)
	live := 0
	for i := 0; i < n; i++ {
		if !deleted[i] {
			live++
		}
	}
	fmt.Println("len right:", len(m) == live+next-n)
}
