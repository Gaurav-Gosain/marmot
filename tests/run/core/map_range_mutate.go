// A range over maps that deletes, inserts and clears while it runs, for every
// key path of the runtime (4 and 8 byte keys, strings, 16 byte keys, generic
// struct keys) and elements stored in the slot or outside it (over 128
// bytes), across growth. The Go spec: an entry deleted before it is reached
// is not produced, no entry is produced twice, and each value produced is
// the entry's current value.
package main

import "fmt"

type big struct {
	id  int
	pad [20]int
}

type sk struct {
	a int32
	b string
}

type k16 [2]int64

// check ranges over m, deleting and inserting entries as it goes, and
// reports the violations it saw.
func check[K comparable](name string, n int, mk func(int) K, insert bool) {
	m := map[K]*big{}
	ids := map[K]int{}
	for i := 0; i < n; i++ {
		m[mk(i)] = &big{id: i}
		ids[mk(i)] = i
	}
	seen := map[K]bool{}
	deleted := map[K]bool{}
	bad := 0
	next := n
	for k, v := range m {
		if v == nil || deleted[k] || seen[k] || v.id != ids[k] {
			bad++
		}
		seen[k] = true
		i := ids[k]
		for _, d := range []int{(i*7 + 3) % n, i + 1, n - 1 - i} {
			dk := mk(d)
			if _, ok := m[dk]; ok && dk != k {
				delete(m, dk)
				deleted[dk] = true
			}
		}
		if insert && next < 3*n {
			nk := mk(next)
			m[nk] = &big{id: next}
			ids[nk] = next
			next++
		}
	}
	fmt.Printf("%s n=%d insert=%v: violations %d\n", name, n, insert, bad)
}

// checkBig is check for elements stored outside the slot.
func checkBig(n int, insert bool) {
	m := map[int]big{}
	for i := 0; i < n; i++ {
		m[i] = big{id: i}
	}
	seen := map[int]bool{}
	deleted := map[int]bool{}
	bad := 0
	next := n
	for k, v := range m {
		if deleted[k] || seen[k] || v.id != k {
			bad++
		}
		seen[k] = true
		for _, d := range []int{(k*7 + 3) % n, k + 1, n - 1 - k} {
			if _, ok := m[d]; ok && d != k {
				delete(m, d)
				deleted[d] = true
			}
		}
		if insert && next < 3*n {
			m[next] = big{id: next}
			next++
		}
	}
	fmt.Printf("indirect n=%d insert=%v: violations %d\n", n, insert, bad)
}

func main() {
	for _, n := range []int{8, 100, 3000} {
		for _, ins := range []bool{false, true} {
			check("int32", n, func(i int) int32 { return int32(i) }, ins)
			check("int", n, func(i int) int { return i }, ins)
			check("string", n, func(i int) string { return fmt.Sprint("k", i) }, ins)
			check("k16", n, func(i int) k16 { return k16{int64(i), -1} }, ins)
			check("struct", n, func(i int) sk { return sk{int32(i), "s"} }, ins)
			checkBig(n, ins)
		}
	}
	// A clear in the body ends the iteration.
	m := map[int]int{1: 1, 2: 2, 3: 3, 4: 4}
	k := 0
	for range m {
		k++
		clear(m)
	}
	fmt.Println("clear: rounds", k)
}
