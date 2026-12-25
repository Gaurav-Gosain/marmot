// MARMOT_MAPFUSE turns v := m[k]; ...; m[k] = w into one mapassign at the lookup. Only work
// that cannot panic may run between the two. A comparison of interfaces (or of arrays and
// structs that hold them) can panic: fused, the key is then in the map already, or a nil map
// panics with the message of the update. A lookup with an interface key hashes it, and the
// order of the nil map check and that hash differs between a lookup and an assignment.
package main

import (
	"fmt"
	"math"
)

//go:noinline
func bump(m map[string]int, x, y any) bool {
	n := m["k"]
	eq := x == y
	m["k"] = n + 1
	return eq
}

type pair struct {
	a int
	b any
}

//go:noinline
func bumpArr(m map[string]int, x, y [1]any) bool {
	n := m["a"]
	eq := x == y
	m["a"] = n + 1
	return eq
}

//go:noinline
func bumpStruct(m map[string]int, x, y pair) bool {
	n := m["s"]
	eq := x != y
	m["s"] = n + 1
	return eq
}

//go:noinline
func bumpKey(m map[any]int, k any) { m[k] += 1 }

//go:noinline
func bumpNaN(m map[float64]int) { m[math.NaN()] += 1 }

//go:noinline
func bumpPlain(m map[string]int, x, y int) {
	n := m["p"]
	d := x*y + 3
	m["p"] = n + d
}

func try(name string, f func()) {
	defer func() { fmt.Println(name, "recovered:", recover()) }()
	f()
}

func main() {
	m := map[string]int{}
	try("iface", func() { bump(m, []int{1}, []int{2}) })
	try("array", func() { bumpArr(m, [1]any{[]int{1}}, [1]any{[]int{2}}) })
	try("struct", func() { bumpStruct(m, pair{1, map[int]int{}}, pair{1, map[int]int{}}) })
	fmt.Println("len after panics", len(m))
	var nm map[string]int
	try("nil iface", func() { bump(nm, []int{1}, []int{2}) })
	try("nil plain", func() { bumpPlain(nm, 2, 3) })
	var nk map[any]int
	try("nil key", func() { bumpKey(nk, []int{1}) })
	mk := map[any]int{}
	try("key", func() { bumpKey(mk, []int{1}) })
	fmt.Println("len after key", len(mk))
	fmt.Println(bump(m, 1, 1), bump(m, 1, 2), m["k"])
	bumpPlain(m, 2, 3)
	bumpPlain(m, 2, 3)
	fmt.Println("p", m["p"])
	bumpKey(mk, "x")
	bumpKey(mk, "x")
	fmt.Println("x", mk["x"])
	nan := map[float64]int{}
	bumpNaN(nan)
	bumpNaN(nan)
	fmt.Println("nan entries", len(nan))
}
