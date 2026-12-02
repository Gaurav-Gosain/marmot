package ssacheck

// Defer records in the frame (internal/codegen defer.go deferStmt, opendefer.go): a defer
// statement's record goes in the deferring function's frame instead of the heap. The record
// stays on the goroutine's defer chain until the deferred call runs, so the frame must
// outlive it and no second execution of the statement may reuse it:
//
//	accept    a defer outside any cycle of the CFG whose defer stack is the function's
//	          own (none, or the ssa:deferstack of this function)
//	reject    a defer in a loop (two live records in one slot), a defer to another
//	          function's defer stack (a range-over-func body: the record must outlive
//	          this frame)

import (
	"fmt"

	"golang.org/x/tools/go/ssa"
)

// DeferRecords checks the defers of fn whose record the compiler put in fn's frame. It
// returns the number checked and a reason for each rejected one.
func DeferRecords(fn *ssa.Function, frame []*ssa.Defer) (int, []string) {
	var bad []string
	for _, d := range frame {
		switch {
		case d.Parent() != fn:
			bad = append(bad, fmt.Sprintf("%s: a frame defer record for a defer of %s", fn, d.Parent()))
		case onCycle(d.Block()):
			bad = append(bad, fmt.Sprintf("%s: defer at block %d has its record in the frame, but it is in a loop", fn, d.Block().Index))
		case d.DeferStack != nil && !ownDeferStack(fn, d.DeferStack):
			bad = append(bad, fmt.Sprintf("%s: defer at block %d has its record in the frame, but it defers to another function's defer stack", fn, d.Block().Index))
		}
	}
	return len(frame), bad
}

// ownDeferStack: ds is fn's own ssa:deferstack, directly or through a variable that holds it.
func ownDeferStack(fn *ssa.Function, ds ssa.Value) bool {
	for range 8 {
		switch x := ds.(type) {
		case *ssa.UnOp:
			ds = x.X
			continue
		case *ssa.Alloc:
			if x.Parent() != fn {
				return false
			}
			var src ssa.Value
			for _, r := range *x.Referrers() {
				if st, ok := r.(*ssa.Store); ok && st.Addr == x {
					if src != nil {
						return false
					}
					src = st.Val
				}
			}
			if src == nil {
				return false
			}
			ds = src
			continue
		case *ssa.Call:
			b, ok := x.Call.Value.(*ssa.Builtin)
			return ok && b.Name() == "ssa:deferstack" && x.Parent() == fn
		}
		return false
	}
	return false
}
