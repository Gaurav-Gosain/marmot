package codegen

import (
	"strings"

	"github.com/Gaurav-Gosain/marmot/internal/mlir"
	"golang.org/x/tools/go/ssa"
)

// Big results in the caller's frame (MARMOT_RESULTSLOT, a lifetime switch).
//
// The register form of a big value (bigval.go) is a pointer to a copy, so a
// function returned a big result in a heap object: the copy must outlive
// its frame. A static call of a function whose body the caller may look
// into calls the slot clone F$slot in its place. The clone takes a trailing
// pointer for each big result and copies the result there. The caller gives
// slots of its own frame and uses them as the values of the results.
//
// A slot is written each time the call runs, so in a loop the results must
// not live into the next iteration (iterationLocal). verify/ssacheck has
// its own rule for that (ResultSlots).

// bigResults returns the indexes of fn's results that are big values.
func (m *moduleGen) bigResults(fn *ssa.Function) (idx []int) {
	rs := fn.Signature.Results()
	for i := range rs.Len() {
		if m.tm.isBig(rs.At(i).Type()) {
			idx = append(idx, i)
		}
	}
	return idx
}

// resultSlots returns a frame slot for each big result of call, a static
// call of fn, or nil when the call returns them as usual.
func (f *funcGen) resultSlots(call *ssa.Call, fn *ssa.Function) []string {
	if !optResultSlot || f.safe(famResultSlot) || f.region != "" || f.gpuKernel != nil || f.deferThunk || f.wrapClaim != "" || f.noinlineCalls || f.callTag != "" {
		return nil
	}
	big := f.m.bigResults(fn)
	p := f.m.p
	if len(big) == 0 || p.calleeFor(f.fn, &call.Call) != fn || len(fn.Blocks) == 0 || len(fn.FreeVars) > 0 || !p.bodyLinks(fn) ||
		fn.TypeParams().Len() > 0 && len(fn.TypeArgs()) == 0 || callsRecover(fn) || p.isRecoverWrapper(fn) || isCSymbol(p.symbol(fn)) || runtimeSymbol(p.symbol(fn)) {
		return nil
	}
	if inLoop(call.Block()) && !f.iterationLocal(call, map[ssa.Value]bool{}) {
		return nil
	}
	var total int64
	for _, i := range big {
		size := p.opts.Sizes.Sizeof(fn.Signature.Results().At(i).Type())
		if size > p.maxStackVar() {
			return nil
		}
		total += frameSlot(size)
	}
	if f.frameFull(total) != "" {
		return nil
	}
	slots := make([]string, len(big))
	for k, i := range big {
		t := fn.Signature.Results().At(i).Type()
		slots[k] = f.alloca(f.tm.memType(t), p.opts.Sizes.Alignof(t), p.opts.Sizes.Sizeof(t))
	}
	if p.passcheck.On("bigval") {
		f.bigSlots = append(f.bigSlots, slots...)
		f.slotCalls = append(f.slotCalls, call)
	}
	return slots
}

// callIntoSlots calls the slot clone of fn and returns the call's value,
// with the slots as its big results.
func (f *funcGen) callIntoSlots(c *ssa.CallCommon, fn *ssa.Function, slots []string) string {
	r := f.callSlotClone(c, fn, slots...)
	if fn.Signature.Results().Len() == 1 {
		return slots[0]
	}
	rt := f.tm.valType(fn.Signature.Results())
	for k, i := range f.m.bigResults(fn) {
		r = f.op("llvm.insertvalue %s, %s[%d] : %s", f.gcv(slots[k]), r, i, rt)
	}
	return r
}

// returnBig makes result i of a return, the big value v, safe to return: a
// copy in the caller's slot in a slot clone, else on the heap (escapeBig).
func (f *funcGen) returnBig(v string, i int) string {
	t := f.fn.Signature.Results().At(i).Type()
	if len(f.resSlots) == 0 || !f.tm.isBig(t) {
		return f.escapeBig(v, t)
	}
	slot := f.resSlots[0]
	for k, j := range f.m.bigResults(f.fn) {
		if j == i {
			slot = f.resSlots[k]
		}
	}
	f.memmove(slot, v, f.m.p.opts.Sizes.Sizeof(t), t)
	return slot
}

// slotParams returns the types of the trailing slot parameters of the clone
// f generates.
func (f *funcGen) slotParams() []string {
	n := len(f.resSlots)
	if f.region != "" || f.ctorSlot != "" {
		n = 1
	}
	out := make([]string, n)
	for i := range out {
		out[i] = mlir.Ptr
	}
	return out
}

// runtimeSymbol: a function of the runtime. The bigval checker takes its
// calls for writes unless they are listed (ssacheck readOnlyRuntime).
func runtimeSymbol(sym string) bool {
	return strings.HasPrefix(sym, "runtime.") || strings.HasPrefix(sym, "internal/runtime/")
}
