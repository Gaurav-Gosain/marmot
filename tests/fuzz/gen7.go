package main

import "fmt"

// Seventh generator (with -ext2 and -ext3, which import runtime): recursion shapes whose output
// depends on every level keeping its frame, as gc's do (MARMOT_KEEP_RECURSION).
//
// rcSelf recurses in tail position with an accumulator argument, and rcAcc adds after the call
// (an accumulator in the result). LLVM's TailCallElim turns both into loops unless the function
// keeps its frames. At the bottom each counts the frames of its own name with runtime.Callers
// and reads the line of the call that made it with runtime.Caller: with a loop there is one
// frame, and the line is the call from main. rcPing and rcPong recurse through each other, in
// tail position: a sibling call would drop the frames there. Every function is noinline, so
// that an inlined level cannot change the count on one side only.

// recDecls emits the declarations and returns the statements of main that use them.
func (g *gen) recDecls() []string {
	g.emit("//go:noinline")
	g.emit("func rcFrames(name string) int {")
	g.emit("	pc := make([]uintptr, 128)")
	g.emit("	k := runtime.Callers(1, pc)")
	g.emit("	fr := runtime.CallersFrames(pc[:k])")
	g.emit("	d := 0")
	g.emit("	for {")
	g.emit("		f, more := fr.Next()")
	g.emit("		if f.Function == name {")
	g.emit("			d++")
	g.emit("		}")
	g.emit("		if !more {")
	g.emit("			break")
	g.emit("		}")
	g.emit("	}")
	g.emit("	return d")
	g.emit("}")
	g.emit("")
	g.emit("//go:noinline")
	g.emit("func rcLine() int {")
	g.emit("	_, _, l, _ := runtime.Caller(2)")
	g.emit("	return l")
	g.emit("}")
	g.emit("")
	g.emit("//go:noinline")
	g.emit("func rcSelf(n, acc int) int {")
	g.emit("	if n == 0 {")
	g.emit("		return acc*10000 + rcFrames(\"main.rcSelf\")*1000 + rcLine()")
	g.emit("	}")
	g.emit("	return rcSelf(n-1, acc+n)")
	g.emit("}")
	g.emit("")
	g.emit("//go:noinline")
	g.emit("func rcAcc(n int) int {")
	g.emit("	if n == 0 {")
	g.emit("		return rcFrames(\"main.rcAcc\")*1000 + rcLine()")
	g.emit("	}")
	g.emit("	return rcAcc(n-1) + n*100000")
	g.emit("}")
	g.emit("")
	g.emit("//go:noinline")
	g.emit("func rcPing(n int) int {")
	g.emit("	if n == 0 {")
	g.emit("		return rcFrames(\"main.rcPing\")*100 + rcFrames(\"main.rcPong\")")
	g.emit("	}")
	g.emit("	return rcPong(n - 1)")
	g.emit("}")
	g.emit("")
	g.emit("//go:noinline")
	g.emit("func rcPong(n int) int {")
	g.emit("	return rcPing(n)")
	g.emit("}")
	g.emit("")
	return []string{
		fmt.Sprintf("println(\"rc\", rcSelf(%d, %d), rcAcc(%d), rcPing(%d))", 1+g.r.Intn(12), g.r.Intn(50), 1+g.r.Intn(12), 1+g.r.Intn(12)),
	}
}
