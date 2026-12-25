// A lookup in a nil or empty map with a key of an unhashable dynamic type: gc does not hash
// the key there, and panics with an error of internal/runtime/maps ("hash of unhashable
// type: T", no "runtime error: " prefix). The two-statement read-modify-write takes this path.
package main

import "fmt"

//go:noinline
func twoKey(m map[any]int, k any) {
	v := m[k]
	m[k] = v + 1
}

//go:noinline
func read(m map[any]int, k any) int { return m[k] }

func try(name string, f func()) {
	defer func() { fmt.Println(name, "recovered:", recover()) }()
	f()
}

func main() {
	var nk map[any]int
	try("two nil", func() { twoKey(nk, []int{1}) })
	mk := map[any]int{}
	try("two empty", func() { twoKey(mk, []int{1}) })
	try("read nil", func() { read(nk, []int{1}) })
	try("read empty", func() { read(mk, []int{1}) })
	fmt.Println("len", len(mk))
}
