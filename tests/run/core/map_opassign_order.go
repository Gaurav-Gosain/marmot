// m[k] op= x and m[k]++ against gc's order: gc evaluates x, then makes one mapassign (a nil map
// panics with the assignment's message, also for a key that does not hash) and applies op to
// the slot, so a shift by a negative count panics after the insertion. For / and % it reads
// m[k], divides, then assigns: a zero divisor panics with no insertion. The right side may
// write, delete or grow the map before the read.
package main

import (
	"fmt"
	"math"
)

//go:noinline
func opKey(m map[any]int, k any) { m[k] += 1 }

//go:noinline
func opDiv(m map[string]int, d int) { m["q"] /= d }

//go:noinline
func twoDiv(m map[string]int, d int) {
	v := m["q"]
	m["q"] = v / d
}

//go:noinline
func incKey(m map[any]int, k any) { m[k]++ }

//go:noinline
func opShift(m map[string]int, s int) { m["s"] <<= s }

//go:noinline
func opFloatDiv(m map[string]float64, d float64) { m["f"] /= d }

//go:noinline
func opRem(m map[string]int, d int) { m["r"] %= d }

//go:noinline
func opUShift(m map[any]uint, s uint) { m[1] >>= s }

//go:noinline
func opWrite(m map[string]int) {
	m["w"] += func() int { m["w"] = 100; return 1 }()
}

//go:noinline
func opDelete(m map[string]int) {
	m["d"] += func() int { delete(m, "d"); return 1 }()
}

//go:noinline
func opGrow(m map[int]int) {
	m[0] += func() int {
		for i := 1; i < 200; i++ {
			m[i] = i
		}
		return 7
	}()
}

//go:noinline
func opStr(m map[string]string, s string) { m["s"] += s }

//go:noinline
func opNaN(m map[float64]int, x float64) { m[x] += 1 }

//go:noinline
func incNaN(m map[float64]int, x float64) { m[x]++ }

//go:noinline
func opCall(m map[string]int, f func() int) { m["c"] += f() }

func try(name string, f func()) {
	defer func() { fmt.Println(name, "recovered:", recover()) }()
	f()
}

func main() {
	var nk map[any]int
	try("op nil unhashable", func() { opKey(nk, []int{1}) })
	try("inc nil unhashable", func() { incKey(nk, []int{1}) })
	mk := map[any]int{}
	try("op unhashable", func() { opKey(mk, []int{1}) })
	fmt.Println("len", len(mk))
	m := map[string]int{}
	try("op div", func() { opDiv(m, 0) })
	fmt.Println("len after op div", len(m))
	try("two div", func() { twoDiv(m, 0) })
	fmt.Println("len after two div", len(m))
	var nm map[string]int
	try("op div nil", func() { opDiv(nm, 0) })
	try("two div nil", func() { twoDiv(nm, 0) })
	try("op call nil", func() { opCall(nm, func() int { panic("f") }) })
	mc := map[string]int{}
	try("op call", func() { opCall(mc, func() int { panic("f") }) })
	fmt.Println("len after op call", len(mc))
	ms := map[string]int{}
	try("op shift", func() { opShift(ms, -1) })
	fmt.Println("len after op shift", len(ms))
	try("op shift nil", func() { opShift(nm, -1) })
	try("op rem", func() { opRem(ms, 0) })
	fmt.Println("len after op rem", len(ms))
	mf := map[string]float64{}
	opFloatDiv(mf, 0)
	fmt.Println("float div", len(mf), mf["f"])
	var nu map[any]uint
	try("op ushift nil", func() { opUShift(nu, 70) })
	mw := map[string]int{"w": 1, "d": 1}
	opWrite(mw)
	opDelete(mw)
	fmt.Println("write", mw["w"], "delete", mw["d"], len(mw))
	mg := map[int]int{0: 1}
	opGrow(mg)
	fmt.Println("grow", mg[0], mg[199], len(mg))
	str := map[string]string{}
	opStr(str, "a")
	opStr(str, "b")
	fmt.Println("str", str["s"], len(str))
	nan := map[float64]int{}
	opNaN(nan, math.NaN())
	incNaN(nan, math.NaN())
	opNaN(nan, 1)
	incNaN(nan, 1)
	fmt.Println("nan", len(nan), nan[1])
	var nn map[float64]int
	try("nil nan", func() { opNaN(nn, math.NaN()) })
	var ns map[string]string
	try("nil str", func() { opStr(ns, "x") })
}
