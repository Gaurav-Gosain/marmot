// Package variables that the program reads only through another
// initializer: a stored field address, a stored element address, a field
// read and a stored variable address. Each map gets its value at run time
// (static data would hide a dropped initializer). Dead initializer removal
// must keep all four initializers (gc prints 5, 6, 8 and 9).
package main

import "fmt"

//go:noinline
func val(n int) int { return n }

var five, six, eight, nine = val(5), val(6), val(8), val(9)

var g = struct {
	n int
	m map[string]int
}{1, map[string]int{"a": five}}

var p = &g.m

var arr = [2]map[string]int{nil, {"a": six}}

var q = &arr[1]

var g2 = struct{ m map[string]int }{map[string]int{"a": eight}}

var y = g2.m["a"]

var g3 = map[string]int{"a": nine}

var p3 = &g3

func main() {
	fmt.Println((*p)["a"])
	fmt.Println((*q)["a"])
	fmt.Println(y)
	fmt.Println((*p3)["a"])
}
