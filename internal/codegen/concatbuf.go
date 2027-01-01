package codegen

import (
	"fmt"
	"go/constant"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/ssa"
)

// Frame buffers for string concatenation, as gc's tmpBuf: a chain of two to
// five strings joined with + whose result does not escape is built in a
// 32 byte frame buffer when it fits, else on the heap
// (lib/src/runtime/concatbuf.go). The inner sums of the chain are not
// computed on their own. The common case is a map lookup with a joined key,
// m[a+"/"+b]. MARMOT_CONCATBUF=0 turns it off.

const maxConcatLeaves = 5

// concatInner returns v as a sum that its only use, the sum outer, can take
// in, else nil. Strings do not change, so the sum can be made later. (No
// operand of + aliases a byte slice: tempString.)
func concatInner(v ssa.Value, outer *ssa.BinOp) *ssa.BinOp {
	x, ok := v.(*ssa.BinOp)
	if !ok || x.Op != token.ADD || !isString(x.Type()) || !isString(outer.Type()) || x.Block() != outer.Block() || len(*x.Referrers()) != 1 {
		return nil
	}
	return x
}

func concatLeaves(v *ssa.BinOp) []ssa.Value {
	var out []ssa.Value
	for _, o := range []ssa.Value{v.X, v.Y} {
		if x := concatInner(o, v); x != nil {
			out = append(out, concatLeaves(x)...)
		} else {
			out = append(out, o)
		}
	}
	return out
}

// concatBuffered reports whether the sum v, which no other sum takes in, is
// built in a frame buffer.
func (f *funcGen) concatBuffered(v *ssa.BinOp) bool {
	if r, ok := f.concatBufs[v]; ok {
		return r != ""
	}
	use := optConcatBuf && f.frameBufOff() == "" && f.gpuKernel == nil && len(concatLeaves(v)) <= maxConcatLeaves &&
		f.frameFull(tmpBufSize) == "" &&
		!f.m.p.escapes(v, map[ssa.Value]bool{}, inLoop(v.Block()))
	if f.concatBufs == nil {
		f.concatBufs = map[*ssa.BinOp]string{}
	}
	// Reserve the slot now. An inner sum can commit us to the buffer
	// before other instructions take the rest of the frame.
	r := ""
	if use {
		r = f.alloca(fmt.Sprintf("!llvm.array<%d x i8>", tmpBufSize), 1, tmpBufSize)
	}
	f.concatBufs[v] = r
	return r != ""
}

// stackConcat builds the string sum v in a frame buffer when it can. The
// inner sums of such a chain get no value: only the outer sum used them.
func (f *funcGen) stackConcat(v *ssa.BinOp) bool {
	if v.Op != token.ADD || !isString(v.Type()) {
		return false
	}
	root := v
	for len(*root.Referrers()) == 1 {
		outer, ok := (*root.Referrers())[0].(*ssa.BinOp)
		if !ok || concatInner(root, outer) == nil {
			break
		}
		root = outer
	}
	if !f.concatBuffered(root) {
		return false
	}
	if root != v {
		return true
	}
	args := []string{f.concatBufs[v]}
	leaves := concatLeaves(v)
	for _, l := range leaves {
		args = append(args, f.value(l))
	}
	name := fmt.Sprintf("concatbuf%d", len(leaves))
	if len(leaves) == 4 {
		name = "concatbuf5"
		args = append(args, f.value(ssa.NewConst(constant.MakeString(""), types.Typ[types.String])))
	}
	f.vals[v] = f.rtcall(name, args...)
	f.frameBufs = append(f.frameBufs, v)
	return true
}
