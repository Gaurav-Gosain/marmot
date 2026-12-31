package ssacheck

// Slots of types with pointers (MARMOT_CTORSLOT_PTR).
//
// A slot constructor builds its object in a slot of the caller's frame (escape_ctor.go).
// Stacks are scanned conservatively, so a slot that still holds a dead object's pointers
// keeps what they reach alive. Without MARMOT_CTORSLOT_PTR, a slot type must have no
// pointers. With it, codegen gives each slot call a zeroing plan: the instructions before
// which it zeroes the slot. slotDead checks the plan against its own liveness of the values
// derived from the call's result (D, the values the escape rules follow from the result):
//
//   - no D value is stored into memory, deferred, sent to a go statement or captured by a
//     closure, and every D value is code of the caller (rules of the first version);
//   - no D value is live where the call runs: the next object would be built under it;
//   - (a) no D value is live at a zero point: a use after it would read the zeroed object;
//   - (a') no load from the object that stands before a zero point can run after it: gc's
//     evaluation order lets a load, and the loads its address comes from, run after the
//     calls of its statement (internal/codegen/evalorder.go);
//   - (b) the slot holds no object at a return (the recovery return included), and it holds
//     no dead object at an instruction that can collect or block (a call, an allocation, a
//     channel operation): there a scan would keep the dead object's pointers alive.
//
// The call itself zeroes its slot first (codegen zeroes it before every call), so the call
// counts as a zero point for the object of an earlier run.

import (
	"fmt"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/ssa"
)

// slotPointers returns "" when slot call x of fn needs no plan (its type has no pointers, or
// it is a closure constructor) or its plan holds, else why not.
func (c *esc) slotPointers(fn *ssa.Function, x *ssa.Call) string {
	callee := x.Call.StaticCallee()
	if callee == nil {
		return ""
	}
	if c.closureMaker(x) != nil {
		return "" // a closure constructor: its slots are checked by ctorCaptures
	}
	elem := slotPtrElem(callee, map[*ssa.Function]bool{})
	if elem == nil {
		return ""
	}
	if !c.env.CtorSlotPtr {
		return fmt.Sprintf("a slot of %s, which holds pointers, but MARMOT_CTORSLOT_PTR is off", elem)
	}
	var plan []ssa.Instruction
	ok := false
	if c.env.SlotPlan != nil {
		plan, ok = c.env.SlotPlan(x)
	}
	if !ok {
		return fmt.Sprintf("a slot of %s, which holds pointers, without a zeroing plan", elem)
	}
	return c.slotDead(fn, x, plan)
}

// slotPtrElem returns the type of an object slot constructor fn can return that holds
// pointers, or nil when none does.
func slotPtrElem(fn *ssa.Function, visiting map[*ssa.Function]bool) types.Type {
	if visiting[fn] {
		return nil
	}
	visiting[fn] = true
	defer delete(visiting, fn)
	seen := map[ssa.Value]bool{}
	var walk func(v ssa.Value) types.Type
	walk = func(v ssa.Value) types.Type {
		if seen[v] {
			return nil
		}
		seen[v] = true
		switch x := v.(type) {
		case *ssa.ChangeType:
			return walk(x.X)
		case *ssa.Slice:
			if a := returnedArray(x); a != nil {
				return walk(a)
			}
		case *ssa.Phi:
			for _, e := range x.Edges {
				if t := walk(e); t != nil {
					return t
				}
			}
		case *ssa.MakeInterface:
			if t := x.X.Type(); !isDirectIface(t) {
				if noPtr(t) {
					return nil
				}
				return t
			}
			return walk(x.X)
		case *ssa.ChangeInterface:
			return walk(x.X)
		case *ssa.Alloc:
			if t := x.Type().(*types.Pointer).Elem(); !noPtr(t) {
				return t
			}
		case *ssa.Call:
			if g := x.Call.StaticCallee(); g != nil {
				return slotPtrElem(g, visiting)
			}
		}
		return nil
	}
	for _, b := range fn.Blocks {
		if r, ok := b.Instrs[len(b.Instrs)-1].(*ssa.Return); ok && len(r.Results) == 1 {
			if t := walk(r.Results[0]); t != nil {
				return t
			}
		}
	}
	return nil
}

// slotDead checks the zeroing plan of slot call x of fn: "" when it holds, else why not.
func (c *esc) slotDead(fn *ssa.Function, x *ssa.Call, plan []ssa.Instruction) string {
	seen := map[ssa.Value]bool{}
	if why := c.leaksFrom(x, seen, onCycle(x.Block()), noResult); why != "" {
		return "the object escapes: " + why
	}
	pos := map[ssa.Instruction]int{}
	for _, b := range fn.Blocks {
		for i, in := range b.Instrs {
			pos[in] = i
		}
	}
	var derived []ssa.Value
	for v := range seen {
		in, ok := v.(ssa.Instruction)
		if !ok || in.Parent() != fn {
			return fmt.Sprintf("%s, derived from the object, is not code of %s", v.Name(), fn)
		}
		for _, r := range *v.Referrers() {
			switch u := r.(type) {
			case *ssa.Defer:
				return fmt.Sprintf("%s, derived from the object, reaches a deferred call", v.Name())
			case *ssa.Go:
				return fmt.Sprintf("%s, derived from the object, reaches a go statement", v.Name())
			case *ssa.MakeClosure:
				return fmt.Sprintf("%s, derived from the object, is captured by a closure", v.Name())
			case *ssa.Store:
				if u.Val == v {
					return fmt.Sprintf("%s, derived from the object, is stored into memory", v.Name())
				}
			}
		}
		derived = append(derived, v)
	}
	lv := make([]*liveness, len(derived))
	for i, v := range derived {
		lv[i] = newLiveness(v, pos)
	}
	liveAt := func(b *ssa.BasicBlock, i int) ssa.Value {
		for k, l := range lv {
			if l.at(b, i) {
				return derived[k]
			}
		}
		return nil
	}
	if v := liveAt(x.Block(), pos[x]); v != nil {
		return fmt.Sprintf("%s, derived from the object of an earlier run, is live where the call runs again", v.Name())
	}
	zero := map[ssa.Instruction]bool{}
	for _, z := range plan {
		if z.Parent() != fn {
			return fmt.Sprintf("the plan names %q, which is not code of %s", z, fn)
		}
		if v := liveAt(z.Block(), pos[z]); v != nil {
			return fmt.Sprintf("the slot is zeroed before %q, but %s, derived from the object, is still used", z, v.Name())
		}
		if l := lateLoad(z, pos, seen); l != nil {
			return fmt.Sprintf("the slot is zeroed before %q, but the load %s of the object can run after it", z, l.Name())
		}
		zero[z] = true
	}
	// The slot's state at block entries: true when it may hold the object.
	full := map[*ssa.BasicBlock]bool{}
	if fn.Recover != nil {
		full[fn.Recover] = true // entered after a panic, from wherever it was raised
	}
	step := func(b *ssa.BasicBlock, check bool) (bool, string) {
		s := full[b]
		for i, in := range b.Instrs {
			if zero[in] || in == ssa.Instruction(x) {
				s = false
			}
			if check && s {
				if _, ok := in.(*ssa.Return); ok {
					return s, fmt.Sprintf("the slot may still hold the object at %q in %s", in, b)
				}
				if mayCollect(in) && liveAt(b, i) == nil {
					return s, fmt.Sprintf("the slot may hold the dead object at %q in %s", in, b)
				}
			}
			if in == ssa.Instruction(x) {
				s = true
			}
		}
		return s, ""
	}
	for changed := true; changed; {
		changed = false
		for _, b := range fn.Blocks {
			out, _ := step(b, false)
			if !out {
				continue
			}
			for _, s := range b.Succs {
				if !full[s] {
					full[s] = true
					changed = true
				}
			}
		}
	}
	for _, b := range fn.Blocks {
		if _, why := step(b, true); why != "" {
			return why
		}
	}
	return ""
}

// lateLoad returns a load before z in z's block that reads the object (its address chain
// starts at a value of from) and that evaluation order can run after z, or nil. A load can
// move to its first use in the block, or, when that use stores it in a composite literal, to
// the point where the literal is complete. The chain moves with the load.
func lateLoad(z ssa.Instruction, pos map[ssa.Instruction]int, from map[ssa.Value]bool) ssa.Value {
	b := z.Block()
	for i, in := range b.Instrs[:pos[z]] {
		l, ok := in.(*ssa.UnOp)
		if !ok || l.Op != token.MUL || !usedPast(l, i, z, pos) {
			continue
		}
		for x := l.X; ; {
			if from[x] {
				return l
			}
			xi, ok := x.(ssa.Instruction)
			if !ok || xi.Block() != b {
				break
			}
			switch y := xi.(type) {
			case *ssa.FieldAddr:
				x = y.X
				continue
			case *ssa.IndexAddr:
				x = y.X
				continue
			case *ssa.UnOp:
				if y.Op == token.MUL {
					x = y.X
					continue
				}
			}
			break
		}
	}
	return nil
}

// usedPast: load l can be placed after z in their block.
func usedPast(l *ssa.UnOp, at int, z ssa.Instruction, pos map[ssa.Instruction]int) bool {
	b := z.Block()
	for j := at + 1; j < len(b.Instrs); j++ {
		in := b.Instrs[j]
		if _, ok := in.(*ssa.DebugRef); ok {
			continue
		}
		var buf [8]*ssa.Value
		for _, op := range in.Operands(buf[:0]) {
			if *op != ssa.Value(l) {
				continue
			}
			if j > pos[z] {
				return true
			}
			st, ok := in.(*ssa.Store)
			if !ok {
				continue
			}
			root := st.Addr
			for {
				if f, ok := root.(*ssa.FieldAddr); ok {
					root = f.X
				} else if x, ok := root.(*ssa.IndexAddr); ok {
					root = x.X
				} else {
					break
				}
			}
			lit, ok := root.(*ssa.Alloc)
			if !ok || lit.Comment != "complit" {
				continue
			}
			done := false // the literal is used as a whole before z
			for _, r := range *lit.Referrers() {
				switch r.(type) {
				case *ssa.FieldAddr, *ssa.IndexAddr, *ssa.DebugRef:
				default:
					done = done || r.Block() == b && pos[r] <= pos[z]
				}
			}
			if !done {
				return true
			}
		}
	}
	return false
}

// mayCollect: in can run the collector or block the goroutine (so a scan can see the frame).
func mayCollect(in ssa.Instruction) bool {
	switch x := in.(type) {
	case *ssa.Call, *ssa.Go, *ssa.Defer, *ssa.Select, *ssa.Send, *ssa.Panic,
		*ssa.MakeMap, *ssa.MakeSlice, *ssa.MakeChan, *ssa.MakeClosure, *ssa.MakeInterface, *ssa.MapUpdate:
		return true
	case *ssa.Alloc:
		return x.Heap
	case *ssa.UnOp:
		return x.Op == token.ARROW
	case *ssa.Convert:
		return true // string and slice conversions allocate
	}
	return false
}

// liveness of one SSA value v of a function, at instruction positions.
type liveness struct {
	def    *ssa.BasicBlock
	defIdx int
	uses   map[*ssa.BasicBlock]int  // the last non-phi use in each block
	endUse map[*ssa.BasicBlock]bool // a phi of a successor reads v on the edge out of the block
	in     map[*ssa.BasicBlock]bool // live at block entry
}

func newLiveness(v ssa.Value, pos map[ssa.Instruction]int) *liveness {
	d := v.(ssa.Instruction)
	l := &liveness{def: d.Block(), defIdx: pos[d], uses: map[*ssa.BasicBlock]int{},
		endUse: map[*ssa.BasicBlock]bool{}, in: map[*ssa.BasicBlock]bool{}}
	var work []*ssa.BasicBlock
	reach := func(b *ssa.BasicBlock) { // v is live at the end of b: live into b unless b defines it
		if b != l.def && !l.in[b] {
			l.in[b] = true
			work = append(work, b)
		}
	}
	for _, r := range *v.Referrers() {
		if _, ok := r.(*ssa.DebugRef); ok {
			continue
		}
		if phi, ok := r.(*ssa.Phi); ok {
			for k, e := range phi.Edges {
				if e == v {
					p := phi.Block().Preds[k]
					l.endUse[p] = true
					reach(p)
				}
			}
			continue
		}
		b := r.Block()
		if i, ok := l.uses[b]; !ok || pos[r] > i {
			l.uses[b] = pos[r]
		}
		if b != l.def || pos[r] <= l.defIdx {
			reach(b)
		}
	}
	for len(work) > 0 {
		b := work[len(work)-1]
		work = work[:len(work)-1]
		for _, p := range b.Preds {
			reach(p)
		}
	}
	return l
}

// at reports whether v is live just before instruction i of block b.
func (l *liveness) at(b *ssa.BasicBlock, i int) bool {
	if b == l.def && i <= l.defIdx {
		return false
	}
	if u, ok := l.uses[b]; ok && u >= i {
		return true
	}
	if l.endUse[b] {
		return true
	}
	for _, s := range b.Succs {
		if l.in[s] {
			return true
		}
	}
	return false
}
