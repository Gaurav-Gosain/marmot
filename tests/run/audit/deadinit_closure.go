// A map read only inside a closure stored in a package variable.
package main

var tab = map[string]int{"a": 1, "b": 2}
var get = func(k string) int { return tab[k] }

func main() { println(get("b")) }
