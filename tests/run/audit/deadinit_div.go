// A dead map whose value divides by zero: dead initializer removal
// must keep the panic (gc panics during init).
package main

var zero = 0

func main() { println("main ran") }

var unused = map[int]int{1: 10 / zero}
