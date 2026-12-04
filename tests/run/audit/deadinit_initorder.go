// A map read only by another package variable's initializer: init
// order depends on it, so its initializer must stay.
package main

var tab = map[string]int{"a": 1, "b": 2, "c": 3}
var n = len(tab)

func main() { println(n) }
