package codegen

import (
	"go/token"

	"golang.org/x/tools/go/ssa"
)

// Slots of objects with pointers (MARMOT_CTORSLOT_PTR).
//
// Stacks are scanned conservatively, so a slot (ctorslot.go) that still
// holds a dead object keeps what the object points to alive. A slot of a
// type with pointers therefore has a zeroing plan: the instructions before
// which the slot is zeroed. Those are, on each path from the call, the first
// instruction that can collect or block, or that returns, where nothing
// derived from the object is live. verify/ssacheck/slotdead.go checks the
// plan with its own rules.

// slotPlan returns the zero points of slot call x of fn. ok is false when a
// value derived from the object is out of reach of the plan (stored,
// captured, deferred, given to a goroutine, live where the call runs again),
// or when a value read from the object is live at a zero point: a load may
// be emitted later than its place in the SSA (evalorder.go) or read in place
// (MARMOT_BIGREAD), so the zeroing would be seen by it.
func (p *Program) slotPlan(fn *ssa.Function, x *ssa.Call) (plan []ssa.Instruction, ok bool) {
	derived := map[ssa.Value]bool{}
	if p.escapesF(newEscQuery(), x, derived, inLoop(x.Block()), retNone) {
		return nil, false
	}
	derived[x] = true
	read := map[ssa.Value]bool{}
	for v := range derived {
		in, isInstr := v.(ssa.Instruction)
		if !isInstr || in.Parent() != fn {
			return nil, false
		}
		for _, r := range *v.Referrers() {
			switch u := r.(type) {
			case *ssa.Defer, *ssa.Go, *ssa.MakeClosure:
				return nil, false
			case *ssa.Store:
				if u.Val == v {
					return nil, false
				}
			case *ssa.UnOp:
				if u.Op == token.MUL {
					addReads(u, read)
				}
			case *ssa.TypeAssert:
				addReads(u, read)
			}
		}
	}
	live, readLive := newLivePoints(fn), newLivePoints(fn)
	for v := range derived {
		live.add(v)
	}
	for v := range read {
		if !derived[v] {
			readLive.add(v)
		}
	}
	if live.before(x) {
		return nil, false
	}
	// full: the slot may hold the object at the entry of the block.
	full := map[*ssa.BasicBlock]bool{}
	if fn.Recover != nil {
		full[fn.Recover] = true
	}
	walk := func(b *ssa.BasicBlock, at func(ssa.Instruction)) bool {
		s := full[b]
		for i, in := range b.Instrs {
			if s && !live.at[b.Index][i] && slotZeroPoint(in) {
				s = false
				if at != nil {
					at(in)
				}
			}
			if in == ssa.Instruction(x) {
				s = true
			}
		}
		return s
	}
	for changed := true; changed; {
		changed = false
		for _, b := range fn.Blocks {
			if !walk(b, nil) {
				continue
			}
			for _, s := range b.Succs {
				if !full[s] {
					full[s], changed = true, true
				}
			}
		}
	}
	ok = true
	for _, b := range fn.Blocks {
		walk(b, func(in ssa.Instruction) {
			plan = append(plan, in)
			if readLive.before(in) || readsLate(derived, in) {
				ok = false
			}
		})
	}
	return plan, ok
}

// readsLate reports whether a load from the object that stands before zero
// point z in the SSA may be emitted after it. Evaluation order (evalorder.go)
// moves a load behind the calls of its statement, together with the loads and
// addresses that lead to it: in f(it.in.n, g()) the load of it.in runs after
// g too, although only it.in.n is used there.
func readsLate(derived map[ssa.Value]bool, z ssa.Instruction) bool {
	at := indexIn(z)
	for _, in := range z.Block().Instrs[:at] {
		u, ok := in.(*ssa.UnOp)
		if ok && u.Op == token.MUL && derived[u.X] && latestUse(u) > at {
			return true
		}
	}
	return false
}

// latestUse returns the last position in its block to which the evaluation of
// v, a load or an address, can move. A value stored in an element of a
// composite literal moves behind the calls of the later elements, so at most
// to the first use of the whole literal.
func latestUse(v ssa.Value) int {
	b := v.(ssa.Instruction).Block()
	last := -1
	for _, r := range *v.Referrers() {
		if _, isDebug := r.(*ssa.DebugRef); isDebug || r.Block() != b {
			continue
		}
		last = max(last, indexIn(r))
		switch u := r.(type) {
		case *ssa.FieldAddr, *ssa.IndexAddr:
			last = max(last, latestUse(u.(ssa.Value)))
		case *ssa.UnOp:
			if u.Op == token.MUL {
				last = max(last, latestUse(u))
			}
		case *ssa.Store:
			if u.Val == v {
				last = max(last, literalEnd(u.Addr, b))
			}
		}
	}
	return last
}

// literalEnd returns the position in b of the first use of the composite
// literal that has an element at addr (the end of b when b does not use it),
// or -1 when addr is not an element of one.
func literalEnd(addr ssa.Value, b *ssa.BasicBlock) int {
	for {
		switch a := addr.(type) {
		case *ssa.FieldAddr:
			addr = a.X
			continue
		case *ssa.IndexAddr:
			addr = a.X
			continue
		case *ssa.Alloc:
			if a.Comment != "complit" {
				return -1
			}
			end := len(b.Instrs)
			for _, r := range *a.Referrers() {
				switch r.(type) {
				case *ssa.FieldAddr, *ssa.IndexAddr, *ssa.DebugRef:
					continue
				}
				if r.Block() == b {
					end = min(end, indexIn(r))
				}
			}
			return end
		}
		return -1
	}
}

// addReads adds v, a value loaded from the object, and the values that are
// parts of it to read.
func addReads(v ssa.Value, read map[ssa.Value]bool) {
	if read[v] {
		return
	}
	read[v] = true
	for _, r := range *v.Referrers() {
		switch u := r.(type) {
		case *ssa.Field, *ssa.Index, *ssa.Extract, *ssa.ChangeType, *ssa.Convert, *ssa.MakeInterface, *ssa.ChangeInterface, *ssa.Phi:
			addReads(u.(ssa.Value), read)
		}
	}
}

// slotZeroPoint reports whether a dead object must be gone from its slot
// before in runs: in can run the collector, block, or leave the function.
func slotZeroPoint(in ssa.Instruction) bool {
	switch x := in.(type) {
	case *ssa.Return, *ssa.Call, *ssa.Go, *ssa.Defer, *ssa.RunDefers, *ssa.Select, *ssa.Send, *ssa.Panic,
		*ssa.MakeMap, *ssa.MakeSlice, *ssa.MakeChan, *ssa.MakeClosure, *ssa.MakeInterface, *ssa.MapUpdate,
		*ssa.Convert:
		return true
	case *ssa.Alloc:
		return x.Heap
	case *ssa.UnOp:
		return x.Op == token.ARROW
	case *ssa.BinOp:
		return x.Op == token.ADD && isString(x.Type())
	}
	return false
}

// livePoints holds the instructions of a function before which one of a set
// of values is live, by block and position.
type livePoints struct{ at [][]bool }

func newLivePoints(fn *ssa.Function) *livePoints {
	l := &livePoints{at: make([][]bool, len(fn.Blocks))}
	for _, b := range fn.Blocks {
		l.at[b.Index] = make([]bool, len(b.Instrs))
	}
	return l
}

// add marks the points where v is live: from each use back to v's definition.
func (l *livePoints) add(v ssa.Value) {
	def := v.(ssa.Instruction)
	whole := map[*ssa.BasicBlock]bool{}
	var work []*ssa.BasicBlock
	back := func(b *ssa.BasicBlock, from int) {
		for i := from; i >= 0; i-- {
			if b.Instrs[i] == def {
				return
			}
			l.at[b.Index][i] = true
		}
		work = append(work, b.Preds...)
	}
	for _, r := range *v.Referrers() {
		if _, isDebug := r.(*ssa.DebugRef); isDebug {
			continue
		}
		if phi, isPhi := r.(*ssa.Phi); isPhi {
			for k, e := range phi.Edges {
				if e == v {
					work = append(work, phi.Block().Preds[k])
				}
			}
			continue
		}
		back(r.Block(), indexIn(r))
	}
	for len(work) > 0 {
		b := work[len(work)-1]
		work = work[:len(work)-1]
		if !whole[b] {
			whole[b] = true
			back(b, len(b.Instrs)-1)
		}
	}
}

// before reports whether a value of the set is live just before in.
func (l *livePoints) before(in ssa.Instruction) bool {
	return l.at[in.Block().Index][indexIn(in)]
}

// indexIn returns the position of in in its block.
func indexIn(in ssa.Instruction) int {
	for i, x := range in.Block().Instrs {
		if x == in {
			return i
		}
	}
	return -1
}

// ctorSlotAt returns the slot of call c in this frame, made on first use, or
// "" when the frame has no room for it.
func (f *funcGen) ctorSlotAt(c *ssa.Call, cs *ctorSlot) string {
	if s, ok := f.ctorSlotOf[c]; ok {
		return s
	}
	size := f.m.p.opts.Sizes.Sizeof(cs.elem)
	slot := ""
	if f.frameFull(size) == "" {
		slot = f.alloca(f.tm.memType(cs.elem), f.m.p.opts.Sizes.Alignof(cs.elem), size)
	}
	if f.ctorSlotOf == nil {
		f.ctorSlotOf = map[*ssa.Call]string{}
	}
	f.ctorSlotOf[c] = slot
	return slot
}

// findSlotZeros collects the zero points of the frame's slots.
func (f *funcGen) findSlotZeros() {
	if !optCtorSlotPtr || f.region != "" {
		return
	}
	for _, b := range f.fn.Blocks {
		for _, in := range b.Instrs {
			c, ok := in.(*ssa.Call)
			if !ok || !f.stackOK[c] || f.m.p.ctorCall(c) != nil {
				continue
			}
			plan, _ := f.m.p.slotPlanOf(c)
			for _, z := range plan {
				if f.slotZeros == nil {
					f.slotZeros = map[ssa.Instruction][]*ssa.Call{}
				}
				f.slotZeros[z] = append(f.slotZeros[z], c)
			}
		}
	}
}

// zeroSlots zeroes the slots whose object is dead before instr.
func (f *funcGen) zeroSlots(instr ssa.Instruction) {
	for _, c := range f.slotZeros[instr] {
		cs := f.m.p.ctorSlotCall(f.fn, c)
		if slot := f.ctorSlotAt(c, cs); slot != "" {
			f.zeroObjAt(slot, cs.elem)
		}
	}
}

// slotPlanOf returns the plan stackAllocs made for slot call c.
func (p *Program) slotPlanOf(c *ssa.Call) ([]ssa.Instruction, bool) {
	p.escMu.Lock()
	defer p.escMu.Unlock()
	plan, ok := p.slotPlans[c]
	return plan, ok
}

// keepSlotPlan makes the plan of slot call x of fn when its object holds
// pointers, and reports whether the call may use a slot.
func (p *Program) keepSlotPlan(fn *ssa.Function, x *ssa.Call, cs *ctorSlot) bool {
	if len(ptrWords(cs.elem, p.opts.Sizes)) == 0 {
		return true
	}
	if _, ok := p.slotPlanOf(x); ok {
		return true
	}
	plan, ok := p.slotPlan(fn, x)
	if !ok {
		return false
	}
	p.escMu.Lock()
	if p.slotPlans == nil {
		p.slotPlans = map[*ssa.Call][]ssa.Instruction{}
	}
	p.slotPlans[x] = plan
	p.escMu.Unlock()
	return true
}
