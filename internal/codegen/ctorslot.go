package codegen

import (
	"fmt"
	"go/types"

	"github.com/Gaurav-Gosain/marmot/internal/mlir"
	"golang.org/x/tools/go/ssa"
)

// Constructor results on the caller's stack (MARMOT_CTORSLOT, a lifetime
// switch).
//
// A slot constructor F returns, as its only result, either nil or one
// fresh object of type T that leaves F only through the return: a heap
// allocation of F, the box of a T in an interface, or the result of a call to another slot constructor
// (boxed in an interface or not). A function that returns a slice is one when
// a return gives a slice of an array it allocates, []T{a, b}: the slot is an
// array of the largest such length, and any other slice may be returned too
// (it is not in the slot). F$slot, emitted next to its callers like a
// region clone (region.go), takes a trailing pointer to a zeroed T and
// builds the object there instead. A caller whose escape analysis keeps the
// call's result in its frame (stackAllocs) allocates the slot in its frame
// and calls F$slot: crypto/sha256.Sum256 then keeps its Digest on the stack,
// as gc does after inlining.

// ctorSlot is what makes F a slot constructor: the type of the object and
// the instructions of F that produce it (heap Allocs and calls of slot
// constructors), at most one of which runs in a call of F.
type ctorSlot struct {
	elem  types.Type
	sites map[ssa.Value]bool
}

// ctorSlotOf returns fn's slot description, or nil when fn is not a slot
// constructor.
func (p *Program) ctorSlotOf(fn *ssa.Function) *ctorSlot {
	if !optCtorSlot || fn == nil {
		return nil
	}
	p.escMu.Lock()
	cs, ok := p.ctorSlots[fn]
	p.escMu.Unlock()
	if ok {
		return cs
	}
	cycle := false
	cs = p.ctorSlotIn(fn, map[*ssa.Function]bool{}, &cycle)
	if !cycle {
		p.escMu.Lock()
		if p.ctorSlots == nil {
			p.ctorSlots = map[*ssa.Function]*ctorSlot{}
		}
		p.ctorSlots[fn] = cs
		p.escMu.Unlock()
	}
	return cs
}

// ctorSlotIn computes fn's slot description. A cycle (fn reached again
// through its fresh calls) makes it not a slot constructor, and the answer
// is not cached (it depends on where the question started).
func (p *Program) ctorSlotIn(fn *ssa.Function, running map[*ssa.Function]bool, cycle *bool) *ctorSlot {
	if running[fn] {
		*cycle = true
		return nil
	}
	p.escMu.Lock()
	cs, ok := p.ctorSlots[fn]
	p.escMu.Unlock()
	if ok {
		return cs
	}
	if len(fn.Blocks) == 0 || len(fn.FreeVars) > 0 || fn.Recover != nil || !p.bodyLinks(fn) ||
		fn.Signature.Results().Len() != 1 || (fn.TypeParams().Len() > 0 && len(fn.TypeArgs()) == 0) {
		return nil
	}
	rt := fn.Signature.Results().At(0).Type()
	sliceType, isSlice := rt.Underlying().(*types.Slice)
	if !isSlice && !isPtrRepr(rt) && !types.IsInterface(rt) {
		return nil
	}
	running[fn] = true
	defer delete(running, fn)
	out := &ctorSlot{sites: map[ssa.Value]bool{}}
	for _, b := range fn.Blocks {
		ret, ok := b.Instrs[len(b.Instrs)-1].(*ssa.Return)
		if !ok {
			continue
		}
		if isSlice {
			if a := freshArray(fn, ret.Results[0]); a != nil && !out.sites[a] {
				n := a.Type().(*types.Pointer).Elem().Underlying().(*types.Array).Len()
				if out.elem != nil {
					n = max(n, out.elem.(*types.Array).Len())
				}
				out.elem = types.NewArray(sliceType.Elem(), n)
				out.sites[a] = true
			}
			continue
		}
		elem, site, nilOnly := p.freshValue(fn, ret.Results[0], running, cycle)
		if nilOnly {
			continue
		}
		if elem == nil || (out.elem != nil && !types.Identical(out.elem, elem)) {
			return nil
		}
		out.elem = elem
		out.sites[site] = true
	}
	if out.elem == nil || p.opts.Sizes.Sizeof(out.elem) > p.maxStackVar() {
		return nil
	}
	// Stacks are scanned conservatively, so a slot that still holds the
	// last object's pointers keeps what they reach alive (gc's stack maps
	// know the slot is dead). bench bintrees kept one extra tree alive and
	// grew its peak RSS by 10%. An object with pointers needs a zeroing
	// plan (ctorslotptr.go).
	if !optCtorSlotPtr && len(ptrWords(out.elem, p.opts.Sizes)) > 0 {
		return nil
	}
	for s := range out.sites {
		// One slot per call: no site runs in a loop, and no site can run
		// after another in the same call (reaches, appendstack.go: a block
		// reaches itself).
		if inLoop(s.(ssa.Instruction).Block()) {
			return nil
		}
		for t := range out.sites {
			if s != t && reaches(s.(ssa.Instruction).Block(), t.(ssa.Instruction).Block()) {
				return nil
			}
		}
		// The object leaves fn only through the return.
		if p.escapesF(newEscQuery(), s, map[ssa.Value]bool{}, false, retAny) {
			return nil
		}
	}
	return out
}

// freshArray returns the array that fn allocates and v, a slice fn returns,
// is a slice of ([]T{a, b}, or make([]T, 2)), else nil.
func freshArray(fn *ssa.Function, v ssa.Value) *ssa.Alloc {
	for {
		ct, ok := v.(*ssa.ChangeType)
		if !ok {
			break
		}
		v = ct.X
	}
	s, ok := v.(*ssa.Slice)
	if !ok {
		return nil
	}
	a, ok := s.X.(*ssa.Alloc)
	if !ok || !a.Heap || a.Parent() != fn {
		return nil
	}
	if at, ok := a.Type().(*types.Pointer).Elem().Underlying().(*types.Array); !ok || at.Len() == 0 {
		return nil
	}
	return a
}

// freshValue returns, for value v returned by fn, the type of the fresh
// object it is and the instruction that produces it; nilOnly when v is
// only ever nil.
func (p *Program) freshValue(fn *ssa.Function, v ssa.Value, running map[*ssa.Function]bool, cycle *bool) (elem types.Type, site ssa.Value, nilOnly bool) {
	switch x := v.(type) {
	case *ssa.Const:
		if x.Value == nil {
			return nil, nil, true
		}
	case *ssa.Alloc:
		if x.Heap && x.Parent() == fn {
			return x.Type().(*types.Pointer).Elem(), x, false
		}
	case *ssa.MakeInterface:
		if isDirectIface(x.X.Type()) {
			if isPtrRepr(x.X.Type()) {
				return p.freshValue(fn, x.X, running, cycle)
			}
			return nil, nil, false
		}
		// The box of a value is a fresh object too: ansi's color functions
		// return color.RGBA values as color.Color.
		if _, isConst := x.X.(*ssa.Const); optCtorSlotPtr && !isConst && p.opts.Sizes.Sizeof(x.X.Type()) > 0 {
			return x.X.Type(), x, false
		}
	case *ssa.ChangeInterface:
		return p.freshValue(fn, x.X, running, cycle)
	case *ssa.Call:
		g := x.Call.StaticCallee()
		if g == nil || x.Call.IsInvoke() || !p.sameUnit(fn, g) || len(g.Blocks) == 0 || !p.bodyLinks(g) {
			return nil, nil, false
		}
		if !returns(g) {
			return nil, nil, true // only panics (boring.NewSHA256 without boringcrypto)
		}
		if cs := p.ctorSlotIn(g, running, cycle); cs != nil {
			return cs.elem, x, false
		}
	}
	return nil, nil, false
}

// returns reports whether fn has a return.
func returns(fn *ssa.Function) bool {
	for _, b := range fn.Blocks {
		if _, ok := b.Instrs[len(b.Instrs)-1].(*ssa.Return); ok {
			return true
		}
	}
	return false
}

// ctorSlotCall returns the slot description of the callee of call c in
// from, when c may use the callee's slot variant: a static call (not go or
// defer) of a slot constructor that analyses of from may look into.
func (p *Program) ctorSlotCall(from *ssa.Function, c *ssa.Call) *ctorSlot {
	if !optCtorSlot || c.Call.IsInvoke() {
		return nil
	}
	fn := p.calleeFor(from, &c.Call)
	if fn == nil || len(fn.FreeVars) > 0 {
		return nil
	}
	return p.ctorSlotOf(fn)
}

// zeroObjAt zeroes the object of type t at p.
func (f *funcGen) zeroObjAt(p string, t types.Type) {
	if f.tm.isBig(t) {
		f.memset(p, f.m.p.opts.Sizes.Sizeof(t))
		return
	}
	mt := f.tm.memType(t)
	f.emit("llvm.store %s, %s {alignment = %d : i64} : %s, %s", f.zero(mt), p, f.m.p.opts.Sizes.Alignof(t), mt, f.pty(p))
}

// callSlotClone calls the slot clone of fn with the object's slot, or the
// slots of its big results (resultslot.go).
func (f *funcGen) callSlotClone(c *ssa.CallCommon, fn *ssa.Function, slots ...string) string {
	sym := f.m.slotClone(fn)
	params, ret := f.m.signature(fn)
	for range slots {
		params = append(params, tP)
	}
	args := make([]string, 0, len(c.Args)+len(slots))
	for _, a := range c.Args {
		args = append(args, f.value(a))
	}
	args = f.refArgs(sigParamTypes(fn.Signature), args, 0)
	args = append(args, slots...)
	args = f.gcArgs(args)
	f.fresh = nil
	if ret == "" {
		f.emit("llvm.call %s(%s) : (%s) -> ()", mlir.Symbol(sym), joinArgs(args), joinArgs(params))
		return ""
	}
	return f.op("llvm.call %s(%s) : (%s) -> %s", mlir.Symbol(sym), joinArgs(args), joinArgs(params), ret)
}

// slotClone emits (once per module) the slot clone of fn: shared linkage,
// so every module that calls it may hold a copy, as for region clones.
func (m *moduleGen) slotClone(fn *ssa.Function) string {
	sym := m.p.symbol(fn) + "$slot"
	if m.defined[sym] {
		return sym
	}
	m.defined[sym] = true
	m.slotQueue = append(m.slotQueue, fn)
	return sym
}

// drainSlots emits queued slot clones.
func (m *moduleGen) drainSlots() {
	for len(m.slotQueue) > 0 {
		fn := m.slotQueue[0]
		m.slotQueue = m.slotQueue[1:]
		f := &funcGen{
			m: m, fn: fn, tm: m.tm, vals: map[ssa.Value]string{},
			blkName: map[*ssa.BasicBlock]string{},
		}
		if big := m.bigResults(fn); len(big) > 0 {
			f.resSlots = make([]string, len(big))
		} else if cs := m.p.ctorSlotOf(fn); cs != nil {
			f.ctorSlot, f.ctorSites = "%slot", cs.sites
		} else {
			panic(fmt.Sprintf("%s: slot clone of a function that is not a slot constructor", fn))
		}
		m.initBufs(f)
		func() {
			defer func() {
				if r := recover(); r != nil {
					if m.recovered(r) {
						return
					}
					panic(fmt.Sprintf("%s (slot clone): %v", fn, r))
				}
			}()
			f.gen(m.p.symbol(fn)+"$slot", true)
		}()
	}
}
