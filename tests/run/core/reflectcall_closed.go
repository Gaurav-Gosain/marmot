// reflect.Value.Call calls a function's call adapter as a func value. The
// adapter's LLVM type must be the call site's: the whole-program
// devirtualization of -release groups the candidates of an indirect call by
// LLVM type, and a lone closure of the call site's type (three pointer
// parameters and no result) was promoted, with a trap where the adapter
// should have been called.
package main

import (
	"fmt"
	"reflect"
)

var sink func(a, b, c *int)

func main() {
	x := 1
	sink = func(a, b, c *int) { *a += *b + *c + x }
	inc := func(n int) int { return n + 1 }
	r := reflect.ValueOf(inc).Call([]reflect.Value{reflect.ValueOf(41)})
	fmt.Println(r[0].Int())
	show := func(s string, n int) string { return fmt.Sprint(s, n) }
	r = reflect.ValueOf(show).Call([]reflect.Value{reflect.ValueOf("n="), reflect.ValueOf(7)})
	fmt.Println(r[0].String())
	y := 2
	sink(&y, &y, &y)
	fmt.Println(y)
}
