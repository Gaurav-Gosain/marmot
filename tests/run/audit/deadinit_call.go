// A dead map whose literal calls a function with a side effect:
// dead initializer removal must keep the call (gc prints "f ran").
package main

func f() int { println("f ran"); return 1 }

func main() { println("main ran") }

var unused = map[string]int{"a": f()}
