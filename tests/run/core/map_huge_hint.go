package main

import "fmt"

// A size hint too large to allocate is ignored (gc: the map starts empty),
// never a size computation that wraps.
func main() {
	h := 1 << 60
	m := make(map[[7]byte]struct{}, h)
	m[[7]byte{1}] = struct{}{}
	n := make(map[int]int, h)
	n[3] = 4
	s := make(map[string]int, 1<<62)
	s["x"] = 1
	fmt.Println(len(n), len(m), len(s), n[3])
}
