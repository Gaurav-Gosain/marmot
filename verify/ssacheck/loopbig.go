package ssacheck

// Big values of a loop in the frame (internal/codegen bigval.go MARMOT_LOOPTEMP, resultslot.go
// MARMOT_RESULTSLOT): a load copies a big value into a frame slot, and a call writes its big
// results into slots, one slot for each load and each result. An instruction that runs again
// writes the same slot, so no value that points into it may be used after the next run. The
// SSA form gives that for every use that the instruction dominates in the same iteration.
// What can carry a value past the next run is
//
//	a phi        the value of an earlier iteration
//	go, defer    the call runs later
//
// so in a cycle no big value taken from the slot may reach one. BigVal checks the rest: nothing
// else writes the slot, and its address is not stored or returned.

import (
	"fmt"

	"go/types"

	"golang.org/x/tools/go/ssa"
)

// LoopBig checks vals, the values with big parts in slots of the frame. It returns a reason
// for each rejected one.
func LoopBig(vals []ssa.Value, isBig func(types.Type) bool) (bad []string) {
	for _, val := range vals {
		in, ok := val.(ssa.Instruction)
		if !ok {
			bad = append(bad, fmt.Sprintf("%s is not made by an instruction", val))
			continue
		}
		if !onCycle(in.Block()) {
			continue
		}
		into := []ssa.Value{val}
		seen := map[ssa.Value]bool{val: true}
		for i := 0; i < len(into); i++ {
			for _, r := range *into[i].Referrers() {
				switch r.(type) {
				case *ssa.Phi, *ssa.Go, *ssa.Defer:
					bad = append(bad, fmt.Sprintf("%s: %s runs in a loop, and its big value reaches %q", in.Parent(), val, r))
				case *ssa.Extract, *ssa.Field, *ssa.Index, *ssa.ChangeType:
					if v := r.(ssa.Value); isBig(v.Type()) && !seen[v] {
						seen[v] = true
						into = append(into, v)
					}
				}
			}
		}
	}
	return bad
}
