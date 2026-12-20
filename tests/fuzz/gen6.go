package main

import "fmt"

// Sixth generator (with -ext3): shapes for the switches that the coverage table found in no
// program (tests/fuzz/coverage_allow.txt lists those still open).
//
// MARMOT_DEFERELIDE: open-coded defers in a function where nothing can panic need no _defer
// record. elideDefers is such a function (only adds, xors, shifts and masks). deferPanics has
// open-coded defers and an index that can panic, and its caller recovers: the defers must run
// on the panic, so its record must stay.

// shapeDecls emits the declarations and returns the statements of main that use them.
func (g *gen) shapeDecls() []string {
	g.emit("var sdCount int")
	g.emit("")
	g.emit("func elideDefers(x int) (r int) {")
	g.emit("	defer func() { r = r*2 + 1 }()")
	g.emit("	if x&1 == 0 {")
	g.emit("		defer func() { r -= 7 }()")
	g.emit("	}")
	g.emit("	defer func() { r ^= r >> 3 }()")
	g.emit("	r = x & 1023")
	g.emit("	return r")
	g.emit("}")
	g.emit("")
	g.emit("func deferPanics(s []int, i int) int {")
	g.emit("	defer func() { sdCount = sdCount*3 + 1 }()")
	g.emit("	if i&1 == 0 {")
	g.emit("		defer func() { sdCount += 5 }()")
	g.emit("	}")
	g.emit("	return s[i]")
	g.emit("}")
	g.emit("")
	g.emit("func sdTry(s []int, i int) (p int) {")
	g.emit("	defer func() {")
	g.emit("		if recover() != nil {")
	g.emit("			p = -1")
	g.emit("		}")
	g.emit("	}()")
	g.emit("	return deferPanics(s, i)")
	g.emit("}")
	g.emit("")
	k := 1 + g.r.Intn(4)
	a, b := g.r.Intn(1<<20), g.r.Intn(1<<20)
	return []string{
		fmt.Sprintf("println(\"sd\", elideDefers(%d), elideDefers(%d))", a, b),
		fmt.Sprintf("println(\"sd\", sdTry(make([]int, %d), %d), sdTry(make([]int, %d), %d), sdCount)", k, g.r.Intn(k), k, k+g.r.Intn(3)),
	}
}
