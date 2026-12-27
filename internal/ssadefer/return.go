// Package ssadefer locates the deferred calls at a function exit.
package ssadefer

import (
	"go/token"

	"golang.org/x/tools/go/ssa"
)

// Exit returns the index of RunDefers, or the index before which it
// belongs if go/ssa lift removed it. It returns -1 for other blocks.
//
// When only a range-over-func body pushes onto the stack, lift sees no
// Defer in the source function and drops RunDefers. It keeps Recover and
// leaves the result slots unlifted, including unnamed results. Both
// ordinary returns and exits from the body end with one load per result
// slot followed by Return. Match the slots that Recover reads so that a
// user load such as return *p stays before the deferred calls.
func Exit(b *ssa.BasicBlock) int {
	rec := b.Parent().Recover
	if rec == nil || b == rec {
		return -1 // the recovery block runs deferred calls on entry
	}
	end := len(b.Instrs) - 1
	r, ok := b.Instrs[end].(*ssa.Return)
	if !ok {
		return -1
	}
	for i, in := range b.Instrs {
		if _, ok := in.(*ssa.RunDefers); ok {
			return i
		}
	}
	saved := rec.Instrs[len(rec.Instrs)-1].(*ssa.Return)
	for i := len(r.Results) - 1; i >= 0; i-- {
		load, ok := r.Results[i].(*ssa.UnOp)
		slot, match := saved.Results[i].(*ssa.UnOp)
		if !ok || !match || load.Op != token.MUL || load.X != slot.X || end == 0 || b.Instrs[end-1] != load {
			break
		}
		end--
	}
	return end
}
