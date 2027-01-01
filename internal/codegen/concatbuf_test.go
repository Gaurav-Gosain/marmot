package codegen

import (
	"testing"

	"golang.org/x/tools/go/ssa"
)

// The first sum takes the last buffer. Its outer sum must find that same
// slot even when the next independent sum no longer fits.
func TestConcatFrameLimit(t *testing.T) {
	old, conv := optConcatBuf, optStackConv
	optConcatBuf, optStackConv = true, true
	defer func() { optConcatBuf, optStackConv = old, conv }()
	_, pkgs, _, _ := buildTestProg(t, []testSrc{{"p", `package p
func size(a, b string) int { return len(a+b) + len(b+a) }`}})
	fn := pkgs[0].Func("size")
	var sums []*ssa.BinOp
	for _, in := range fn.Blocks[0].Instrs {
		if b, ok := in.(*ssa.BinOp); ok && isString(b.Type()) {
			sums = append(sums, b)
		}
	}
	if len(sums) != 2 {
		t.Fatalf("got %d sums, want 2", len(sums))
	}
	p := &Program{opts: Options{GOARCH: "wasm"}}
	limit := stackLimitsFor("wasm").frameTotal
	f := &funcGen{m: &moduleGen{p: p}, fn: fn, frameUsed: limit - tmpBufSize}
	if !f.concatBuffered(sums[0]) || f.concatBuffered(sums[1]) || !f.concatBuffered(sums[0]) || f.frameUsed != limit {
		t.Fatalf("expected one buffer at the frame limit of %d bytes", limit)
	}
}
