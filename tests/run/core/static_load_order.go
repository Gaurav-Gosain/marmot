// Loads of package variables in the package initializer (codegen
// staticglobal.go reads some as static values; verify/ssacheck staticload.go
// checks them): a variable that a function literal rewrites after its own
// initializer and before the load, a variable written through its address,
// an alias chain, and a map literal whose values are aliases.
package main

import (
	"fmt"
	"sort"
)

type T struct{ v int }

var A = &T{1}

// w rewrites A after A's initializer; B depends on A and w, so it runs after
// both and must see the new value.
var w = func() int { A = &T{2}; return 0 }()

var B, _ = A, w

var C = &T{3}

var pc = &C // the address of C escapes

var D = func() *T { *pc = &T{4}; return C }()

var E = &T{5}
var F = E
var G = F

var M = map[string]*T{"e": E, "f": F, "g": G, "a": A}

func main() {
	fmt.Println(A.v, B.v, C.v, D.v, E.v, F.v, G.v)
	keys := make([]string, 0, len(M))
	for k := range M {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Print(k, "=", M[k].v, " ")
	}
	fmt.Println()
}
