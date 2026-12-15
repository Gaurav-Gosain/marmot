package ssacheck

// Big values read in place (internal/codegen bigread.go): a load of a big array or struct
// value (*p) that the compiler does not copy, so the value's uses read *p itself. That is
// right only if *p does not change while the value is live. The root is the load. Its uses
// may be element and field reads (Index and Field, and the uses of a read element or field
// that is itself big, which stays a pointer into *p), and no instruction
// that may write memory may run after the load and before a use: such an instruction W
// is rejected when W is reachable from the load and a use is reachable from W. It runs with
// the bigval checker (MARMOT_PASSCHECK=bigval). This file shares no code with bigread.go.

import (
	"fmt"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/ssa"
)

// BigRead checks the loads of fn that the compiler reads in place. big reports whether a
// value of a type is kept in memory (its register form is a pointer). It returns the number
// checked and a reason for each rejected one.
func BigRead(fn *ssa.Function, loads []*ssa.UnOp, big func(types.Type) bool) (int, []string) {
	var bad []string
	for _, v := range loads {
		if v.Parent() != fn || v.Op != token.MUL {
			bad = append(bad, fmt.Sprintf("%s: %s (%s) is read in place, but it is not a load of the function", fn, v.Name(), v))
			continue
		}
		var reads []ssa.Instruction
		if why := brReads(v, &reads, big); why != "" {
			bad = append(bad, fmt.Sprintf("%s: %s (%s) is read in place, but %s", fn, v.Name(), v, why))
			continue
		}
		if w := brWriteBetween(v, reads); w != nil {
			bad = append(bad, fmt.Sprintf("%s: %s (%s) is read in place, but %s can write memory between the load and a use", fn, v.Name(), v, w))
		}
	}
	return len(loads), bad
}

// brReads collects the instructions that read value x; "" when each use of x reads an
// element or field of it and nothing else. A big element or field is followed in turn.
func brReads(x ssa.Value, reads *[]ssa.Instruction, big func(types.Type) bool) string {
	refs := x.Referrers()
	if refs == nil {
		return "its uses are unknown"
	}
	for _, r := range *refs {
		switch u := r.(type) {
		case *ssa.DebugRef:
			continue
		case *ssa.Index:
			if u.X != x {
				return fmt.Sprintf("it is an index (%s)", u)
			}
		case *ssa.Field:
		default:
			return fmt.Sprintf("it is used by %T (%s)", r, r)
		}
		*reads = append(*reads, r)
		if e := r.(ssa.Value); big(e.Type()) {
			if why := brReads(e, reads, big); why != "" {
				return why
			}
		}
	}
	return ""
}

// brWriteBetween returns an instruction that may write memory, runs after load v and can
// be followed by one of reads, or nil.
func brWriteBetween(v *ssa.UnOp, reads []ssa.Instruction) ssa.Instruction {
	if len(reads) == 0 {
		return nil
	}
	for _, b := range v.Parent().Blocks {
		for i, w := range b.Instrs {
			if !brWrites(w) || !brAfter(v, w, i) {
				continue
			}
			for _, r := range reads {
				if brAfter(w, r, brPos(r)) {
					return w
				}
			}
		}
	}
	return nil
}

// brPos is the index of instruction x in its block.
func brPos(x ssa.Instruction) int {
	for i, y := range x.Block().Instrs {
		if y == x {
			return i
		}
	}
	return -1
}

// brAfter reports whether instruction y (at index j of its block) can run after
// instruction x: later in the same block, or in a block reached from x's block by one or
// more edges.
func brAfter(x, y ssa.Instruction, j int) bool {
	xb, yb := x.Block(), y.Block()
	if xb == yb && j > brPos(x) {
		return true
	}
	seen := map[*ssa.BasicBlock]bool{}
	work := append([]*ssa.BasicBlock(nil), xb.Succs...)
	for len(work) > 0 {
		b := work[len(work)-1]
		work = work[:len(work)-1]
		if b == yb {
			return true
		}
		if !seen[b] {
			seen[b] = true
			work = append(work, b.Succs...)
		}
	}
	return false
}

// brWrites reports whether x may write memory or synchronize with another goroutine.
func brWrites(x ssa.Instruction) bool {
	switch y := x.(type) {
	case *ssa.Store, *ssa.MapUpdate, *ssa.Send, *ssa.Go, *ssa.Defer, *ssa.RunDefers, *ssa.Select:
		return true
	case *ssa.UnOp:
		return y.Op == token.ARROW
	case *ssa.Call:
		return !brPureCall(&y.Call)
	}
	return false
}

// brPureMath are the functions of package math that compute only from their arguments
// and that the compiler may treat so (codegen expands them inline).
var brPureMath = map[string]bool{
	"Sqrt": true, "sqrt": true, "Abs": true, "Copysign": true, "Floor": true, "Ceil": true, "Trunc": true,
	"RoundToEven": true, "Float32bits": true, "Float32frombits": true, "Float64bits": true, "Float64frombits": true,
}

// brPureCall reports whether call c writes no memory: a builtin that only reads, or a
// function of math/bits or brPureMath.
func brPureCall(c *ssa.CallCommon) bool {
	if c.IsInvoke() {
		return false
	}
	switch f := c.Value.(type) {
	case *ssa.Builtin:
		switch f.Name() {
		case "len", "cap", "min", "max", "real", "imag", "complex":
			return true
		}
	case *ssa.Function:
		if f.Pkg == nil || f.Signature.Recv() != nil {
			return false
		}
		switch f.Pkg.Pkg.Path() {
		case "math/bits":
			return true
		case "math":
			return brPureMath[f.Name()]
		}
	}
	return false
}
