package ssacheck

// Map read-modify-write fusion (internal/codegen mapfuse.go): for
//
//	m[k] op= x, m[k]++              (every build: gc's order)
//	v := m[k]; ...; m[k] = w        (MARMOT_MAPFUSE)
//
// the lookup becomes one mapassign that inserts k with the zero value when it is missing and
// returns its slot, and the update stores w through that slot. The insertion then happens at
// the lookup, before the instructions between the two run. A wrong fusion differs from the
// program with both operations: an instruction between them that panics finds k in the map
// already, or a nil map panics with the update's message before that instruction's panic. This
// checker decides again, on its own rules, that nothing between the two can tell:
//
//	accept    a fusion where every rule below holds
//	reject    anything else
//
// The rules, for a Lookup l and a MapUpdate u:
//
//	form      l and u are the read and the write of one m[k] op= x or m[k]++ (go/ssa gives
//	          both the position of the index expression's '['), or the two-statement form
//	          is on (MARMOT_MAPFUSE). gc compiles m[k] op= x as one mapassign when op cannot
//	          panic, so a nil map panics with the assignment's message also for a key that
//	          does not hash; the default build fuses only that form
//	key       in the two-statement form, the key's type reaches no interface: there the
//	          lookup hashes the key first, and an unhashable dynamic type panics before the
//	          nil map check of the assignment
//	lookup    l reads a map, without comma-ok
//	update    u writes the map l reads, with l's key: the same value, or a constant of the
//	          same type and value
//	place     u is in l's block, after l
//	between   every instruction between l and u, DebugRefs aside, is pure and cannot panic:
//	          arithmetic other than integer division and remainder (gc reads, divides,
//	          then assigns) and shifts by a signed count (allowed in m[k] op= x: gc
//	          assigns, then the shift panics), comparisons of values whose comparison
//	          reaches no interface (an interface, or an array or struct that holds one,
//	          can hold an uncomparable dynamic type), negation and complement, conversions
//	          between basic types other than strings, ChangeType, Extract and Field
//
// A string + between the two allocates, so a collection can run while only the slot pointer
// holds the map's memory. The slot points into the middle of the map's slot array: the stack
// scan keeps the array live from it (runtime/core gc.c find_object takes interior pointers),
// and a precise frame record must keep it too. A concatenation that is too long throws in gc
// (runtime/string.go), so its order against the insertion cannot be seen.
//
// tests/run/core/map_fuse_panic.go and map_opassign_order.go hold gc's output for each case.

import (
	"fmt"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/ssa"
)

// MapFuse is one fused map read-modify-write.
type MapFuse struct {
	Lookup *ssa.Lookup
	Update *ssa.MapUpdate
}

// MapFuses checks fused, the fused read-modify-writes of one function; twoStatement: the
// two-statement form is on. It returns the number checked and the reasons for a reject.
func MapFuses(fused []MapFuse, twoStatement bool) (int, []string) {
	var bad []string
	for _, p := range fused {
		if why := mapFuse(p, twoStatement); why != "" {
			bad = append(bad, fmt.Sprintf("a fused map update %s, but %s", describe(p.Update), why))
		}
	}
	return len(fused), bad
}

func mapFuse(p MapFuse, twoStatement bool) string {
	l, u := p.Lookup, p.Update
	if l == nil || u == nil {
		return "the lookup or the update is missing"
	}
	mt, ok := l.X.Type().Underlying().(*types.Map)
	if !ok || l.CommaOk {
		return "the lookup is not a plain map read"
	}
	opAssign := l.Pos().IsValid() && l.Pos() == u.Pos()
	if !opAssign {
		if !twoStatement {
			return "it is not one m[k] op= x, and the two-statement form is off"
		}
		if compareReachesInterface(mt.Key(), 0) {
			return "the key can hold an interface: the lookup would hash it before the nil map check"
		}
	}
	if u.Map != l.X {
		return "the update writes another map"
	}
	if !sameMapKey(l.Index, u.Key) {
		return "the update has another key"
	}
	if l.Block() != u.Block() {
		return "the update is in another block"
	}
	seen := false
	for _, in := range l.Block().Instrs {
		if in == ssa.Instruction(u) {
			if !seen {
				return "the update comes before the lookup"
			}
			return ""
		}
		if in == ssa.Instruction(l) {
			seen = true
			continue
		}
		if seen {
			if why := fuseBetween(in, opAssign); why != "" {
				return fmt.Sprintf("%s runs between the lookup and the update: %s", describe(in), why)
			}
		}
	}
	return "the update is not in the block"
}

func sameMapKey(a, b ssa.Value) bool {
	if a == b {
		return true
	}
	ca, ok1 := a.(*ssa.Const)
	cb, ok2 := b.(*ssa.Const)
	return ok1 && ok2 && ca.Value != nil && cb.Value != nil && types.Identical(ca.Type(), cb.Type()) &&
		ca.Value.Kind() == cb.Value.Kind() && ca.Value.ExactString() == cb.Value.ExactString()
}

// fuseBetween returns why in may panic or have an effect, or "". opAssign: the pair is one
// m[k] op= x, where gc assigns before a shift by a negative count panics.
func fuseBetween(in ssa.Instruction, opAssign bool) string {
	switch x := in.(type) {
	case *ssa.DebugRef, *ssa.ChangeType, *ssa.Extract, *ssa.Field:
		return ""
	case *ssa.BinOp:
		switch x.Op {
		case token.QUO, token.REM:
			if b, ok := x.Type().Underlying().(*types.Basic); ok && b.Info()&(types.IsFloat|types.IsComplex) != 0 {
				return ""
			}
			return "an integer division can panic"
		case token.SHL, token.SHR:
			if b, ok := x.Y.Type().Underlying().(*types.Basic); ok && b.Info()&types.IsUnsigned != 0 || opAssign {
				return ""
			}
			return "a shift by a signed count can panic"
		case token.EQL, token.NEQ:
			if compareReachesInterface(x.X.Type(), 0) {
				return "the comparison can reach an interface of an uncomparable type"
			}
		}
		return ""
	case *ssa.UnOp:
		switch x.Op {
		case token.SUB, token.XOR, token.NOT:
			return ""
		}
		return "a load, a receive or a dereference"
	case *ssa.Convert:
		from, ok1 := x.X.Type().Underlying().(*types.Basic)
		to, ok2 := x.Type().Underlying().(*types.Basic)
		if ok1 && ok2 && from.Info()&types.IsString == 0 && to.Info()&types.IsString == 0 {
			return ""
		}
		return "the conversion is not between non-string basic types"
	}
	return "not a pure instruction that cannot panic"
}

// compareReachesInterface reports whether comparing two values of type t can compare
// interfaces: t is an interface or a type parameter, or an array or struct that holds one.
func compareReachesInterface(t types.Type, depth int) bool {
	if depth > 32 {
		return true
	}
	if _, ok := t.(*types.TypeParam); ok {
		return true
	}
	switch u := t.Underlying().(type) {
	case *types.Interface:
		return true
	case *types.Array:
		return compareReachesInterface(u.Elem(), depth+1)
	case *types.Struct:
		for i := 0; i < u.NumFields(); i++ {
			if compareReachesInterface(u.Field(i).Type(), depth+1) {
				return true
			}
		}
	}
	return false
}
