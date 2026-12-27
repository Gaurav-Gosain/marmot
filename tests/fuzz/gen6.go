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
// constructor leaves zero, so a slot that is not zeroed before each call shows. newCtChain
// allocates in a loop and reads the last object when it builds the next one, so it must not be
// a slot constructor: one slot would hold both objects. newCtTwo builds a second object from
// the first one, so the two allocations must not share a slot either.
//
// MARMOT_APPENDMAKE: append(s, make([]T, n)...) extends s by n zeroed elements without the
// temporary. amGrow appends into spare capacity that holds old values, so the new elements must
// be zeroed there.
//
// MARMOT_BIGREAD: a load of a big array that nothing writes while it is live reads in place.
// brPlain ranges over the global brA with no write. brWrite writes brA inside its range loop,
// so the range must see the copy made before the loop.
//
// MARMOT_DEVIRT1: an invoke on an interface value with one dynamic type uses that method's
// escape summaries. dvOne calls Put of *dvT, which does not keep its argument, so the buffer can
// stay on the stack. dvTwo1 and dvTwo2 merge *dvT with dvR, whose Put keeps the buffer in dvKeep,
// so the buffer must go to the heap; dvJunk then writes the stack before main reads dvKeep.
//
// MARMOT_STACKCONV: string(b), []byte(s) and small makes whose result does not escape use a
// frame buffer. scString changes b after string(b), so the string must be a copy. scBytes
// changes []byte(s), so s must stay. scMake writes only some elements of a small make, so the
// buffer must be zeroed.
//
// MARMOT_TIER0_RANGES (dev): an unsigned compare that the value's range decides needs no
// branch. rgIdx indexes a [16]int with i&15 and a byte table with byte(i) (no bounds check
// needed), and with i&16, which can be 16: that bounds check must stay, and its panic is
// recovered.
//
// MARMOT_TIER0_PIECES64 (dev): a function with an aggregate of 33 to 64 pieces builds in MIR.
// pcMix takes and returns a struct of 40 int32 pieces.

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
	g.emit("func newCtChain(n int) *ctPoint {")
	g.emit("\tvar last *ctPoint")
	g.emit("\tfor i := 0; i < n; i++ {")
	g.emit("\t\tq := &ctPoint{x: i + 1}")
	g.emit("\t\tif last != nil {")
	g.emit("\t\t\tq.y = last.x + last.y")
	g.emit("\t\t\tq.z = last.z*2 + 1")
	g.emit("\t\t}")
	g.emit("\t\tlast = q")
	g.emit("\t}")
	g.emit("\treturn last")
	g.emit("}")
	g.emit("")
	g.emit("func newCtTwo(a int) *ctPoint {")
	g.emit("\tp := &ctPoint{x: a, y: a + 1}")
	g.emit("\tif a > 50 {")
	g.emit("\t\tq := &ctPoint{x: p.x * 2, y: p.y + 3, z: p.x}")
	g.emit("\t\treturn q")
	g.emit("\t}")
	g.emit("\treturn p")
	g.emit("}")
	g.emit("")
	g.emit("func ctTwo(a int) int {")
	g.emit("\tp := newCtTwo(a)")
	g.emit("\treturn p.x*10000 + p.y*100 + p.z")
	g.emit("}")
	g.emit("")
	g.emit("func ctChain(n int) int {")
	g.emit("\tp := newCtChain(n)")
	g.emit("\tif p == nil {")
	g.emit("\t\treturn -1")
	g.emit("\t}")
	g.emit("\treturn p.x*10000 + p.y*100 + p.z")
	g.emit("}")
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
	g.emit("var amBuf = make([]int, 16)")
	g.emit("")
	g.emit("func amGrow(k, n int) int {")
	g.emit("\tfor i := range amBuf {")
	g.emit("\t\tamBuf[i] = i*5 + 7")
	g.emit("\t}")
	g.emit("\ts := amBuf[:k]")
	g.emit("\ts = append(s, make([]int, n)...)")
	if *flLang {
		g.emit("\tt := len(s)")
	} else {
		g.emit("\tt := len(s)*1000 + cap(s)")
	}
	g.emit("\tfor _, x := range s {")
	g.emit("\t\tt = t*3 + x")
	g.emit("\t}")
	g.emit("\treturn t")
	g.emit("}")
	g.emit("")
	g.emit("var brA [40]int")
	g.emit("")
	g.emit("func brPlain() int {")
	g.emit("\tt := 0")
	g.emit("\tfor _, x := range brA {")
	g.emit("\t\tt = t*3 + x")
	g.emit("\t}")
	g.emit("\treturn t")
	g.emit("}")
	g.emit("")
	g.emit("func brWrite(k, j int) int {")
	g.emit("\tt := 0")
	g.emit("\tfor i, x := range brA {")
	g.emit("\t\tif i == k {")
	g.emit("\t\t\tbrA[j] += 100")
	g.emit("\t\t}")
	g.emit("\t\tt = t*3 + x")
	g.emit("\t}")
	g.emit("\treturn t")
	g.emit("}")
	g.emit("")
	g.emit("type dvPutter interface{ Put(b []byte) int }")
	g.emit("")
	g.emit("type dvT struct{ n int }")
	g.emit("")
	g.emit("func (d *dvT) Put(b []byte) int { return len(b) + d.n + int(b[0]) }")
	g.emit("")
	g.emit("type dvR struct{}")
	g.emit("")
	g.emit("var dvKeep []byte")
	g.emit("")
	g.emit("func (dvR) Put(b []byte) int { dvKeep = b; return len(b) }")
	g.emit("")
	g.emit("func newDv(n int) dvPutter { return &dvT{n} }")
	g.emit("")
	g.emit("func dvOne(n int) int {")
	g.emit("\tb := make([]byte, 32)")
	g.emit("\tb[0] = byte(n)")
	g.emit("\treturn newDv(n).Put(b)")
	g.emit("}")
	g.emit("")
	g.emit("func dvTwo1(n int) int {")
	g.emit("\tvar p dvPutter = dvR{}")
	g.emit("\tif n&1 == 0 {")
	g.emit("\t\tp = &dvT{n}")
	g.emit("\t}")
	g.emit("\tb := make([]byte, 32)")
	g.emit("\tfor i := range b {")
	g.emit("\t\tb[i] = byte(n + i)")
	g.emit("\t}")
	g.emit("\treturn p.Put(b)")
	g.emit("}")
	g.emit("")
	g.emit("func dvTwo2(n int) int {")
	g.emit("\tvar p dvPutter = &dvT{n}")
	g.emit("\tif n&1 == 0 {")
	g.emit("\t\tp = dvR{}")
	g.emit("\t}")
	g.emit("\tb := make([]byte, 32)")
	g.emit("\tfor i := range b {")
	g.emit("\t\tb[i] = byte(n + i)")
	g.emit("\t}")
	g.emit("\treturn p.Put(b)")
	g.emit("}")
	g.emit("")
	g.emit("//go:noinline")
	g.emit("func dvJunk(n int) int {")
	g.emit("\tvar a [64]byte")
	g.emit("\tfor i := range a {")
	g.emit("\t\ta[i] = byte(n * i)")
	g.emit("\t}")
	g.emit("\treturn int(a[n&63])")
	g.emit("}")
	g.emit("")
	g.emit("func dvSum() int {")
	g.emit("\tt := 0")
	g.emit("\tfor _, x := range dvKeep {")
	g.emit("\t\tt = t*3 + int(x)")
	g.emit("\t}")
	g.emit("\treturn t")
	g.emit("}")
	g.emit("")
	g.emit("func scString(b []byte) int {")
	g.emit("\ts := string(b)")
	g.emit("\tb[0] = 'Z'")
	g.emit("\treturn len(s)*1000 + int(s[0])*10 + int(b[0]&7)")
	g.emit("}")
	g.emit("")
	g.emit("func scBytes(s string, k int) int {")
	g.emit("\tb := []byte(s)")
	g.emit("\tb[k%%len(b)] ^= 0x20")
	g.emit("\tt := 0")
	g.emit("\tfor _, c := range b {")
	g.emit("\t\tt = t*31 + int(c)")
	g.emit("\t}")
	g.emit("\treturn t*7 + int(s[k%%len(s)])")
	g.emit("}")
	g.emit("")
	g.emit("func scMake(n int) int {")
	g.emit("\tx := make([]int, n)")
	g.emit("\tfor i := 0; i < n; i += 2 {")
	g.emit("\t\tx[i] = i + 1")
	g.emit("\t}")
	g.emit("\tt := 0")
	g.emit("\tfor _, v := range x {")
	g.emit("\t\tt = t*5 + v")
	g.emit("\t}")
	g.emit("\treturn t")
	g.emit("}")
	g.emit("")
	g.emit("var rgT [256]int")
	g.emit("")
	g.emit("func rgIdx(a *[16]int, i int) (r int) {")
	g.emit("\tdefer func() {")
	g.emit("\t\tif recover() != nil {")
	g.emit("\t\t\tr = -1")
	g.emit("\t\t}")
	g.emit("\t}()")
	g.emit("\tr = a[i&15] + rgT[byte(i)]")
	g.emit("\treturn r + a[i&16]")
	g.emit("}")
	g.emit("")
	g.emit("type pcS struct{ a [40]int32 }")
	g.emit("")
	g.emit("func pcMix(s pcS, k int) pcS {")
	g.emit("\tfor i := range s.a {")
	g.emit("\t\ts.a[i] = s.a[i]*3 + int32(i^k)")
	g.emit("\t}")
	g.emit("\treturn s")
	g.emit("}")
	g.emit("")
	g.emit("func pcSum(s pcS) int {")
	g.emit("\tt := 0")
	g.emit("\tfor i, x := range s.a {")
	g.emit("\t\tt = t*7 + int(x)*(i+1)")
	g.emit("\t}")
	g.emit("\treturn t")
	g.emit("}")
	g.emit("")
	k := 1 + g.r.Intn(4)
	ak := g.r.Intn(8)
	dn := g.r.Intn(100)
	a, b := g.r.Intn(1<<20), g.r.Intn(1<<20)
	good, bad := g.r.Intn(k), k+g.r.Intn(3)
	reads := []string{fmt.Sprintf(`println("sd", elideDefers(%d), elideDefers(%d))`, a, b)}
	if *flLang {
		// Both calls change sdCount. Read it in a later statement.
		reads = append(reads,
			fmt.Sprintf("sdOK := sdTry(make([]int, %d), %d)", k, good),
			fmt.Sprintf("sdBad := sdTry(make([]int, %d), %d)", k, bad),
			`println("sd", sdOK, sdBad, sdCount)`,
		)
	} else {
		reads = append(reads, fmt.Sprintf(`println("sd", sdTry(make([]int, %d), %d), sdTry(make([]int, %d), %d), sdCount)`, k, good, k, bad))
	}
	return append(reads,
		fmt.Sprintf("println(\"am\", amGrow(%d, %d), amGrow(%d, %d))", ak, g.r.Intn(16-ak), ak, 16-ak+g.r.Intn(4)),
		"for i := range brA {", fmt.Sprintf("\tbrA[i] = i*%d + %d", 1+g.r.Intn(9), g.r.Intn(50)), "}",
		fmt.Sprintf("println(\"br\", brPlain(), brWrite(%d, %d), brPlain())", g.r.Intn(40), g.r.Intn(40)),
		fmt.Sprintf("println(\"dv\", dvOne(%d), dvTwo1(%d), dvJunk(%d), dvSum(), dvTwo2(%d), dvJunk(%d), dvSum())", dn, 2*dn+1, dn, 2*dn+2, dn+1),
		"for i := range rgT {", fmt.Sprintf("\trgT[i] = i*%d + 1", 1+g.r.Intn(7)), "}",
		fmt.Sprintf("println(\"rg\", rgIdx(&[16]int{%d, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}, %d), rgIdx(&[16]int{}, %d))", g.r.Intn(50), g.r.Intn(16), 16+g.r.Intn(16)),
		fmt.Sprintf("println(\"sc\", scString([]byte(%q)), scBytes(%q, %d), scMake(%d))", fmt.Sprintf("q%dxyz", g.r.Intn(1000)), fmt.Sprintf("Hello, %d", g.r.Intn(1000)), g.r.Intn(20), 1+g.r.Intn(4)),
		fmt.Sprintf("println(\"pc\", pcSum(pcMix(pcMix(pcS{}, %d), %d)))", g.r.Intn(100), g.r.Intn(100)),
		fmt.Sprintf("println(\"ct\", ctUse(%d, %d), ctUse(%d, %d), ctLoop(%d), ctChain(%d), ctTwo(%d), ctTwo(%d))", g.r.Intn(200)-20, g.r.Intn(200), g.r.Intn(200), g.r.Intn(200), 2+g.r.Intn(6), 2+g.r.Intn(6), g.r.Intn(50), 51+g.r.Intn(50)),
	)
}
