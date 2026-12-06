// A constant map literal folds into a loop over static key and value arrays
// (codegen maplit.go), which runs at the place of the last folded update.
// Updates right after the literal look like its entries, so every other use
// of the map in between must end the fold: each function reads the map, or
// lets something else read it, between the literal and a later constant
// update, and the read must see every entry of the literal.
package main

import (
	"fmt"
	"sort"
)

var sinkMap map[string]int

//go:noinline
func readA(m map[string]int) int { return m["a"] }

//go:noinline
func readSink() int { return sinkMap["a"] + len(sinkMap) }

//go:noinline
func lookup() (int, int) {
	m := map[string]int{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6, "g": 7, "h": 8}
	x := m["a"]
	m["z"] = 26
	return x, len(m)
}

//go:noinline
func commaOK() (int, bool) {
	m := map[string]int{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6, "g": 7, "h": 8}
	x, ok := m["h"]
	m["z"] = 26
	return x, ok
}

//go:noinline
func length() int {
	m := map[string]int{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6, "g": 7, "h": 8}
	n := len(m)
	m["z"] = 26
	return n
}

//go:noinline
func call() int {
	m := map[string]int{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6, "g": 7, "h": 8}
	x := readA(m)
	m["z"] = 26
	return x
}

//go:noinline
func stored() int {
	m := map[string]int{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6, "g": 7, "h": 8}
	sinkMap = m
	x := readSink()
	m["z"] = 26
	return x
}

//go:noinline
func addressTaken() int {
	m := map[string]int{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6, "g": 7, "h": 8}
	p := &m
	x := (*p)["a"]
	m["z"] = 26
	return x + len(*p)
}

//go:noinline
func closure() int {
	m := map[string]int{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6, "g": 7, "h": 8}
	f := func() int { return m["a"] }
	x := f()
	m["z"] = 26
	return x
}

//go:noinline
func alias() int {
	m := map[string]int{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6, "g": 7, "h": 8}
	m2 := m
	x := m2["a"]
	m["z"] = 26
	return x + len(m2)
}

//go:noinline
func deleted() map[string]int {
	m := map[string]int{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6, "g": 7, "h": 8}
	delete(m, "a")
	m["z"] = 26
	return m
}

//go:noinline
func cleared() map[string]int {
	m := map[string]int{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6, "g": 7, "h": 8}
	clear(m)
	m["z"] = 26
	return m
}

//go:noinline
func ranged() int {
	m := map[string]int{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6, "g": 7, "h": 8}
	s := 0
	for _, v := range m {
		s += v
	}
	m["z"] = 26
	return s
}

//go:noinline
func sent() int {
	m := map[string]int{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6, "g": 7, "h": 8}
	ch := make(chan map[string]int, 1)
	ch <- m
	x := len(<-ch)
	m["z"] = 26
	return x
}

//go:noinline
func boxed() int {
	m := map[string]int{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6, "g": 7, "h": 8}
	var a any = m
	x := len(a.(map[string]int))
	m["z"] = 26
	return x
}

//go:noinline
func sameKey() map[string]int {
	m := map[string]int{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6, "g": 7, "h": 8}
	m["a"] = 100 // a later update of a literal key wins
	return m
}

func show(m map[string]int) string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	s := ""
	for _, k := range ks {
		s += fmt.Sprintf("%s=%d ", k, m[k])
	}
	return s
}

func main() {
	fmt.Println(lookup())
	fmt.Println(commaOK())
	fmt.Println(length(), call(), stored(), addressTaken(), closure(), alias())
	fmt.Println(show(deleted()))
	fmt.Println(show(cleared()))
	fmt.Println(ranged(), sent(), boxed())
	fmt.Println(show(sameKey()))
}
