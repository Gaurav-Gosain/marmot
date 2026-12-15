package codegen

import (
	"go/token"

	"golang.org/x/tools/go/ssa"
)

// In-place reads of big values (MARMOT_BIGREAD, on by default). The register
// form of a big array or struct value is a pointer to memory that nothing
// writes while the value is live (bigval.go), so a load from mutable memory
// copies the value (load): a heap copy when it is larger than a frame
// variable may be. go/ssa loads the whole array for "for i := range a" and
// "for i, x := range a", so a range over a global [65536]float64 copied
// 512 KiB on each call, where gc copies nothing or to the stack. The load
// needs no copy when nothing can write the memory while the value is live:
//
//   - nothing uses the value (an index-only range uses only its constant
//     length);
//   - every use reads an element or a field of it (directly or through
//     elements and fields that are themselves big), and no instruction on a
//     path from the load to a use can write memory: a store, a call other
//     than a builtin that only reads or a math or math/bits function that
//     codegen expands, a channel operation, a select, go, defer or a map
//     update.
//
// Such a load returns the source address, and a big element or field of it
// is the address of that part (the outer range of a nested range over a
// [16][1024]int64 copied each 8 KiB row). A write by another goroutine
// without synchronization is a data race, and the loop has no
// synchronization (no call, no channel operation). verify/ssacheck BigRead
// checks each such load (MARMOT_PASSCHECK=bigval).

// markInPlace records that big value v points into memory read in place. A
// big element or field of v is then read in place too: readInPlace checked
// its uses with v's.
func (f *funcGen) markInPlace(v ssa.Value) {
	if f.inPlace == nil {
		f.inPlace = map[ssa.Value]bool{}
	}
	f.inPlace[v] = true
}

// readInPlace reports whether the big value that v loads may be read where
// it is.
func (f *funcGen) readInPlace(v *ssa.UnOp) bool {
	if !optBigRead || v.Op != token.MUL || f.volatile[v.X] || f.m.p.localPun[v.X] || f.fvValue[v.X] {
		return false
	}
	var uses []ssa.Instruction
	if !f.bigReadUses(v, &uses) {
		return false
	}
	return noWriteBetween(v, uses)
}

// bigReadUses appends to uses the instructions that read big value v, and
// reports whether every use of v only reads an element or a field of it. A
// big element or field stays a pointer into v, so its uses count too; a
// small one is loaded where it is read.
func (f *funcGen) bigReadUses(v ssa.Value, uses *[]ssa.Instruction) bool {
	refs := v.Referrers()
	if refs == nil {
		return false
	}
	for _, r := range *refs {
		switch x := r.(type) {
		case *ssa.DebugRef:
		case *ssa.Index:
			if x.X != v || f.tm.isBig(x.Type()) && !f.bigReadUses(x, uses) {
				return false
			}
			*uses = append(*uses, x)
		case *ssa.Field:
			if f.tm.isBig(x.Type()) && !f.bigReadUses(x, uses) {
				return false
			}
			*uses = append(*uses, x)
		default:
			return false
		}
	}
	return true
}

// noWriteBetween reports whether no instruction that may write memory runs
// after load v and before one of uses: none in the blocks that are on a
// path from v's block to a use's block. In v's own block only the
// instructions after v count, unless a path leads back to it.
func noWriteBetween(v *ssa.UnOp, uses []ssa.Instruction) bool {
	if len(uses) == 0 {
		return true
	}
	from := map[*ssa.BasicBlock]bool{}
	var fwd func(b *ssa.BasicBlock)
	fwd = func(b *ssa.BasicBlock) {
		for _, s := range b.Succs {
			if !from[s] {
				from[s] = true
				fwd(s)
			}
		}
	}
	vb := v.Block()
	fwd(vb)
	loop := from[vb]
	from[vb] = true
	to := map[*ssa.BasicBlock]bool{}
	var bwd func(b *ssa.BasicBlock)
	bwd = func(b *ssa.BasicBlock) {
		if to[b] {
			return
		}
		to[b] = true
		for _, p := range b.Preds {
			bwd(p)
		}
	}
	for _, u := range uses {
		bwd(u.Block())
	}
	for _, b := range v.Parent().Blocks {
		if !from[b] || !to[b] {
			continue
		}
		after := b != vb || loop
		for _, in := range b.Instrs {
			if !after {
				after = in == ssa.Instruction(v)
				continue
			}
			if mayWriteMemory(in) {
				return false
			}
		}
	}
	return true
}

// mayWriteMemory reports whether in may write memory that existed before
// it, or synchronize with a goroutine that does.
func mayWriteMemory(in ssa.Instruction) bool {
	switch x := in.(type) {
	case *ssa.Store, *ssa.MapUpdate, *ssa.Send, *ssa.Go, *ssa.Defer, *ssa.RunDefers, *ssa.Select:
		return true
	case *ssa.UnOp:
		return x.Op == token.ARROW
	case *ssa.Call:
		return !readOnlyCall(&x.Call)
	}
	return false
}

// readOnlyCall reports whether call c only computes from its arguments: a
// builtin that reads, or a function of math/bits or a math function that
// codegen expands (intrinsics.go).
func readOnlyCall(c *ssa.CallCommon) bool {
	if c.IsInvoke() {
		return false
	}
	switch fn := c.Value.(type) {
	case *ssa.Builtin:
		switch fn.Name() {
		case "len", "cap", "min", "max", "real", "imag", "complex":
			return true
		}
	case *ssa.Function:
		if fn.Pkg == nil || fn.Signature.Recv() != nil {
			return false
		}
		switch fn.Pkg.Pkg.Path() {
		case "math/bits":
			return true
		case "math":
			_, intr := mathIntrinsics[fn.Name()]
			_, cast := mathBitCasts[fn.Name()]
			return intr || cast
		}
	}
	return false
}
