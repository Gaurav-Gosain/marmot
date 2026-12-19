// Package variables built from struct literals whose fields have a named
// function type (codegen staticinit.go: scan: scanA is a ChangeType of the
// function, a static value): a keyed array of such structs, a struct with a
// pointer to another package variable, a named pointer type, and a table
// that init changes later.
package main

import "fmt"

type scanFunc func(s string) int

type spec struct{ words []string }

type ptrSpec *spec

type def struct {
	name string
	scan scanFunc
	next scanFunc
	sp   *spec
	ps   ptrSpec
	n    uint8
}

func scanA(s string) int { return len(s) }
func scanB(s string) int { return 2 * len(s) }
func scanC(s string) int { return 3*len(s) + 1 }

var specA = spec{words: []string{"a", "b"}}
var specB = spec{words: []string{"c"}}

const (
	k0 = iota
	k1
	k2
	k3
	kN
)

var table = [kN]def{
	k1: {name: "one", scan: scanA, sp: &specA, n: 1},
	k2: {name: "two", scan: scanB, next: scanC, sp: &specB, ps: ptrSpec(&specA), n: 2},
	k3: {name: "three", scan: scanC, ps: &specB},
}

var single = def{name: "single", scan: scanB, sp: &specB}

var later = [2]def{{name: "x", scan: scanA}, {name: "y", scan: scanB}}

func init() { later[1].scan = scanC }

var tp = &table

func main() {
	for i, d := range tp {
		if d.scan == nil {
			fmt.Println(i, "empty")
			continue
		}
		r := d.scan("abcd")
		if d.next != nil {
			r += 100 * d.next("ab")
		}
		w := 0
		if d.sp != nil {
			w = len(d.sp.words)
		}
		if d.ps != nil {
			w += 10 * len((*spec)(d.ps).words)
		}
		fmt.Println(i, d.name, r, w, d.n)
	}
	fmt.Println(single.name, single.scan("xyz"), len(single.sp.words))
	for _, d := range later {
		fmt.Println(d.name, d.scan("xy"))
	}
	specA.words[0] = "z"
	fmt.Println(table[1].sp.words[0], (*spec)(table[2].ps).words[0])
}
