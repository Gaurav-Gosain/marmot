package main

import "fmt"

// Sixth generator (with -ext3): shapes for the switches that the coverage table found in no
// program (tests/fuzz/coverage_allow.txt lists those still open).
//
// MARMOT_DEFERELIDE: open-coded defers in a function where nothing can panic need no _defer
// record. elideDefers is such a function (only adds, xors, shifts and masks). deferPanics has
// open-coded defers and an index that can panic, and its caller recovers: the defers must run
// on the panic, so its record must stay.
//
// MARMOT_CTORSLOT: a constructor that returns one fresh pointer-free object (or nil) builds it in
// a slot of a caller that keeps the result in its frame. newCt and newCt2 (which calls newCt)
// are such constructors. ctLoop calls newCtPart in a loop and changes a field that the
// constructor leaves zero, so a slot that is not zeroed before each call shows.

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
	g.emit("type ctPoint struct{ x, y, z int }")
	g.emit("")
	g.emit("func newCt(a, b int) *ctPoint {")
	g.emit("\tif a < 0 {")
	g.emit("\t\treturn nil")
	g.emit("\t}")
	g.emit("\tp := &ctPoint{a, b, a ^ b}")
	g.emit("\tp.z += p.x * 3")
	g.emit("\treturn p")
	g.emit("}")
	g.emit("")
	g.emit("func newCt2(a int) *ctPoint { return newCt(a, a+1) }")
	g.emit("")
	g.emit("func newCtPart(a int) *ctPoint { return &ctPoint{x: a} }")
	g.emit("")
	g.emit("func ctUse(a, b int) int {")
	g.emit("\tp := newCt(a, b)")
	g.emit("\tif p == nil {")
	g.emit("\t\treturn -1")
	g.emit("\t}")
	g.emit("\tq := newCt2(b)")
	g.emit("\treturn p.x + p.y*7 + p.z + q.z")
	g.emit("}")
	g.emit("")
	g.emit("func ctLoop(n int) int {")
	g.emit("\tt := 0")
	g.emit("\tfor i := 0; i < n; i++ {")
	g.emit("\t\tp := newCtPart(i)")
	g.emit("\t\tp.y += i + 1")
	g.emit("\t\tp.z += p.y * 2")
	g.emit("\t\tt = t*3 + p.x + p.y + p.z")
	g.emit("\t}")
	g.emit("\treturn t")
	g.emit("}")
	g.emit("")
	k := 1 + g.r.Intn(4)
	a, b := g.r.Intn(1<<20), g.r.Intn(1<<20)
	return []string{
		fmt.Sprintf("println(\"sd\", elideDefers(%d), elideDefers(%d))", a, b),
		fmt.Sprintf("println(\"sd\", sdTry(make([]int, %d), %d), sdTry(make([]int, %d), %d), sdCount)", k, g.r.Intn(k), k, k+g.r.Intn(3)),
		fmt.Sprintf("println(\"ct\", ctUse(%d, %d), ctUse(%d, %d), ctLoop(%d))", g.r.Intn(200)-20, g.r.Intn(200), g.r.Intn(200), g.r.Intn(200), 2+g.r.Intn(6)),
	}
}
