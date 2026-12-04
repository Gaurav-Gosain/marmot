// A map whose address is taken: the pointer reads it, so its
// initializer must stay.
package main

var tab = map[string]int{"a": 1, "b": 2}
var ptr = &tab

func main() { println((*ptr)["b"]) }
