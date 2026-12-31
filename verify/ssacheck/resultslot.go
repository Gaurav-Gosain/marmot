package ssacheck

// Big results in frame slots (internal/codegen resultslot.go, MARMOT_RESULTSLOT): a call
// writes its big results into slots of the caller's frame, one per call site. A call that
// runs again writes the same slots, so no value that points into them may be used after the
// next run of the call. The SSA form gives that for every use that the call dominates in the
// same iteration. What can carry a value past the next run is
//
//	a phi        the value of an earlier iteration
//	go, defer    the call runs later
//
// so in a cycle no big value taken from the results may reach one. BigVal checks that nothing
// writes the slots but the call.

import (
	"fmt"

	"go/types"

	"golang.org/x/tools/go/ssa"
)

// ResultSlots checks the calls whose big results are in the frame. It returns a reason for
// each rejected one.
func ResultSlots(calls []*ssa.Call, isBig func(types.Type) bool) (bad []string) {
	for _, call := range calls {
		if !onCycle(call.Block()) {
			continue
		}
		into := []ssa.Value{call}
		seen := map[ssa.Value]bool{call: true}
		for i := 0; i < len(into); i++ {
			for _, r := range *into[i].Referrers() {
				switch r.(type) {
				case *ssa.Phi, *ssa.Go, *ssa.Defer:
					bad = append(bad, fmt.Sprintf("%s: %s runs in a loop, and its big result reaches %q", call.Parent(), call, r))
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
