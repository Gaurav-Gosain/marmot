// Map literals whose constant entries are not all before the run-time ones
// (codegen maplit.go: with MARMOT_MAPLIT_ALL, on by default the constant entries of a
// literal whose keys are all constants fold wherever they are), a literal
// with a run-time key (only the constant prefix folds), and a literal whose
// values are package variables set at init (static loads, staticglobal.go),
// one of which another initializer rewrites before the literal is built.
package main

import (
	"fmt"
	"sort"
)

type key struct {
	Code rune
	Mod  int
}

//go:noinline
func table(ctrlAt, ctrlI bool) map[string]key {
	nul := key{' ', 1}
	if ctrlAt {
		nul = key{'@', 1}
	}
	tab := key{'\t', 0}
	if ctrlI {
		tab = key{'i', 1}
	}
	return map[string]key{
		"\x00": nul,
		"\x01": {'a', 1},
		"\x02": {'b', 1},
		"\x03": {'c', 1},
		"\x04": {'d', 1},
		"\x05": {'e', 1},
		"\x06": {'f', 1},
		"\x07": {'g', 1},
		"\x08": {'h', 1},
		"\x09": tab,
		"\x0a": {'j', 1},
		"\x0b": {'k', 1},
		"\x0c": {'l', 1},
		"\x0d": {'m', 1},
	}
}

//go:noinline
func withKey(k string, v int) map[string]int {
	return map[string]int{
		"a": 1, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6, "g": 7, "h": 8,
		k:   v,
		"i": 9, "j": 10, "k": 11, "l": 12, "m": 13, "n": 14, "o": 15, "p": 16,
	}
}

// readBetween reads the map between the literal and a later update: the
// folded entries must be in the map at the read.
//
//go:noinline
func readBetween(f func(map[string]int) int) (int, int, int, int) {
	m := map[string]int{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6, "g": 7, "h": 8}
	x := m["a"]
	n := len(m)
	y := f(m)
	m["z"] = 26
	return x, n, y, len(m)
}

// sameKeyAfter updates a key of the literal right after it, with a run-time
// value in the literal: the later update must win.
//
//go:noinline
func sameKeyAfter(v int) map[string]int {
	m := map[string]int{"a": v, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6, "g": 7, "h": 8, "i": 9}
	m["b"] = v * 10
	return m
}

var (
	tA = &[2]int{1, 2}
	tB = &[2]int{3, 4}
	tC = &[2]int{5, 6}

	A, B, C    = tA, tB, tC
	D, E, F, G = tC, tB, tA, tB

	rewritten = tB
	_         = rewrite() // runs before cats: declared first, no dependency
	cats      = map[string]*[2]int{"A": A, "B": B, "C": C, "D": D, "E": E, "F": F, "G": G, "H": A, "I": C, "R": rewritten}
)

//go:noinline
func rewrite() int {
	rewritten = tC
	return 0
}

func show[V any](m map[string]V) {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	for _, k := range ks {
		fmt.Printf("%q=%v ", k, m[k])
	}
	fmt.Println(len(m))
}

func main() {
	show(table(false, false))
	show(table(true, true))
	t := table(false, true)
	t["\x01"] = key{'z', 9} // a fresh map each call
	show(t)
	show(table(false, false))
	show(withKey("x", 99))
	show(withKey("a", 100))
	fmt.Println(readBetween(func(m map[string]int) int { return m["h"] }))
	show(sameKeyAfter(7))
	for _, k := range []string{"A", "B", "C", "D", "E", "F", "G", "H", "I", "R"} {
		fmt.Print(k, *cats[k], " ")
	}
	fmt.Println(len(cats), cats["R"] == tC)
}
