package ssacheck

// Fused append of make (internal/codegen memory.go findAppendMake, MARMOT_APPENDMAKE):
// append(s, make([]T, n)...) extends s by n zero elements in place, without the temporary
// slice. A wrong fusion gives a program that differs from the one with the temporary: a
// panic for a negative n in another place, or a use of the temporary that finds no slice.
// This checker decides again, on its own rules, that every fusion is one where the temporary
// has no effect but its length:
//
//	accept    a fusion where every rule below holds
//	reject    anything else
//
// The rules, for a MakeSlice m and a Call c:
//
//	append    c calls the builtin append with two arguments, and the second is m
//	type      m's elements have the type of c's elements (the slice types may differ: in
//	          slices.Grow, c has the named type S and m the type []E)
//	length    m's length is its capacity: the same value, or no capacity of its own
//	place     m is in c's block, and the next instruction after m, DebugRefs aside, is c:
//	          nothing runs between the make's length check and the append
//	only      c and DebugRefs are the only uses of m: nothing else sees the temporary
//
// That the extension zeroes the new elements and checks the length is the job of the code
// generator, which tests/run/core/append_make_dirty.go covers.

import (
	"fmt"
	"go/types"

	"golang.org/x/tools/go/ssa"
)

// AppendMake is one fused append of make.
type AppendMake struct {
	Make *ssa.MakeSlice
	Call *ssa.Call
}

// AppendMakes checks fused, the fused appends of make of one function. It returns the number
// checked and the reasons for a reject.
func AppendMakes(fused []AppendMake) (int, []string) {
	var bad []string
	for _, a := range fused {
		if why := appendMake(a); why != "" {
			bad = append(bad, fmt.Sprintf("a fused append %s, but %s", describe(a.Call), why))
		}
	}
	return len(fused), bad
}

func appendMake(a AppendMake) string {
	m, c := a.Make, a.Call
	if b, ok := c.Call.Value.(*ssa.Builtin); !ok || b.Name() != "append" || len(c.Call.Args) != 2 || c.Call.Args[1] != ssa.Value(m) {
		return "it is not append(s, make(...)...)"
	}
	ms, ok1 := m.Type().Underlying().(*types.Slice)
	cs, ok2 := c.Type().Underlying().(*types.Slice)
	if !ok1 || !ok2 || !types.Identical(ms.Elem(), cs.Elem()) {
		return "the make has another element type"
	}
	if m.Cap != nil && m.Cap != m.Len {
		return "the make has a capacity of its own"
	}
	if m.Block() != c.Block() {
		return "the make is in another block"
	}
	seen := false
	for _, in := range c.Block().Instrs {
		if _, dbg := in.(*ssa.DebugRef); dbg {
			continue
		}
		if seen {
			if in != ssa.Instruction(c) {
				return fmt.Sprintf("%s runs between the make and the append", describe(in))
			}
			break
		}
		if in == ssa.Instruction(m) {
			seen = true
		}
	}
	if !seen {
		return "the make is not in the block"
	}
	for _, r := range *m.Referrers() {
		if _, dbg := r.(*ssa.DebugRef); !dbg && r != ssa.Instruction(c) {
			return fmt.Sprintf("%s also uses the make", describe(r))
		}
	}
	return ""
}
