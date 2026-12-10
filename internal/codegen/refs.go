package codegen

import "golang.org/x/tools/go/ssa"

// The loader builds SSA in debug mode: a value can have DebugRef referrers,
// which are not uses. Checks that count or pick referrers use these.

// nonDebugRefs counts the referrers that are not DebugRefs.
func nonDebugRefs(refs []ssa.Instruction) int {
	n := 0
	for _, r := range refs {
		if _, ok := r.(*ssa.DebugRef); !ok {
			n++
		}
	}
	return n
}

// onlyUse returns the one referrer that is not a DebugRef, or false when
// there are none or several.
func onlyUse(refs []ssa.Instruction) (ssa.Instruction, bool) {
	var use ssa.Instruction
	for _, r := range refs {
		if _, ok := r.(*ssa.DebugRef); ok {
			continue
		}
		if use != nil {
			return nil, false
		}
		use = r
	}
	return use, use != nil
}
